package claudecode

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"
)

const realWrapper = `/bin/sh -c exec 3<&0; "$@" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper sh `

const realGitWords = ` -c protocol.ext.allow=never -c core.alternateRefsCommand=f() { git --git-dir="$1" for-each-ref --format='%(objectname)'; }; f -c submodule.recurse=false --literal-pathspecs -c core.hooksPath=/dev/null -c core.fsmonitor= -c core.askPass= -c core.quotePath=false -c core.safecrlf=false fsmonitor--daemon run`

// watcherRows is Claude Code's own git watcher under Claude (pid 100, group
// 100) as ps prints it: the wrapper (a group leader), the git process and the
// stopper subshell, a second copy of the wrapper, in the wrapper's group.
func watcherRows(wrapperPid, gitPid, stopperPid int, git string) string {
	return strconv.Itoa(wrapperPid) + " 100 " + strconv.Itoa(wrapperPid) + " " + realWrapper + git + realGitWords + "\n" +
		strconv.Itoa(gitPid) + " " + strconv.Itoa(wrapperPid) + " " + strconv.Itoa(wrapperPid) + " " + git + realGitWords + "\n" +
		strconv.Itoa(stopperPid) + " " + strconv.Itoa(wrapperPid) + " " + strconv.Itoa(wrapperPid) + " " + realWrapper + git + realGitWords + "\n"
}

const claudeRows = "  100    50   100 claude --resume abc\n  101   100   100 node /opt/mcp-server.js\n    1     0     1 /sbin/launchd\n"

const snapshotRows = "  700   100   700 02:13:05 /bin/zsh -c source /Users/someone/.claude/shell-snapshots/snapshot-zsh-1765600000000-abcd12.sh 2>/dev/null || true && setopt NO_EXTENDED_GLOB 2>/dev/null || true && eval 'npm run dev' < /dev/null && pwd -P >| /tmp/claude-1a2b-cwd\n" +
	"  701   700   700 02:13:05 node /usr/local/bin/npm run dev\n"

const youngSnapshotRows = "  700   100   700 00:01 /bin/zsh -c source /Users/someone/.claude/shell-snapshots/snapshot-zsh-1.sh 2>/dev/null || true && eval 'npm run dev' < /dev/null\n" +
	"  701   700   700 00:01 node /usr/local/bin/npm run dev\n"

const ghRows = "  800   100   800 00:01 gh pr view main --json url\n"

func stubTables(t *testing.T, readings ...func() (string, error)) *int {
	t.Helper()
	calls := 0
	restore := SetProcessTable(func() (string, error) {
		i := calls
		calls++
		if i >= len(readings) {
			i = len(readings) - 1
		}
		return readings[i]()
	})
	wasDelay := secondLookAfter
	secondLookAfter = 0
	t.Cleanup(func() { restore(); secondLookAfter = wasDelay })
	return &calls
}

func table(text string) func() (string, error) {
	return func() (string, error) { return text, nil }
}

func TestOwnGitWatcherAloneIsNoBackgroundCommand(t *testing.T) {
	for _, git := range []string{"/usr/bin/git", "/opt/homebrew/bin/git"} {
		calls := stubTables(t, table(claudeRows+watcherRows(1200, 1201, 1202, git)+watcherRows(1300, 1301, 1302, git)))
		got, err := BackgroundCommands(100)
		if err != nil || len(got) != 0 {
			t.Errorf("%s: got %v %v", git, got, err)
		}
		if *calls != 1 {
			t.Errorf("%s: an empty first reading read %d times", git, *calls)
		}
	}
}

func TestOwnGitWatcherWithARealCommandGivesThatCommand(t *testing.T) {
	text := claudeRows + watcherRows(1200, 1201, 1202, "/opt/homebrew/bin/git") + snapshotRows
	calls := stubTables(t, table(text))
	got, err := BackgroundCommands(100)
	if err != nil || !reflect.DeepEqual(got, []string{"node"}) {
		t.Errorf("got %v %v", got, err)
	}
	if *calls != 1 {
		t.Errorf("an old command read %d times, want 1", *calls)
	}
}

func TestWrapperAroundSomethingElseCounts(t *testing.T) {
	cases := map[string]string{
		"not git":           "1200 100 1200 " + realWrapper + "/usr/bin/svn" + realGitWords + "\n",
		"git, other ending": "1200 100 1200 " + realWrapper + "/usr/bin/git -c core.fsmonitor= fsmonitor--daemon start\n",
		"git, run alone":    "1200 100 1200 " + realWrapper + "/usr/bin/git -c core.fsmonitor= run\n",
		"git-like name":     "1200 100 1200 " + realWrapper + "/usr/bin/gitx" + realGitWords + "\n",
		"a dev server":      "1200 100 1200 " + realWrapper + "npm run dev\n",
	}
	for name, rows := range cases {
		stubTables(t, table(claudeRows+rows))
		got, err := BackgroundCommands(100)
		if err != nil || len(got) != 1 {
			t.Errorf("%s: got %v %v", name, got, err)
		}
	}
}

func TestLookAlikeWrapperCounts(t *testing.T) {
	git := "/opt/homebrew/bin/git"
	cases := map[string]string{
		"another shell":  "/bin/bash -c exec 3<&0; \"$@\" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper sh ",
		"another script": "/bin/sh -c exec 3<&0; \"$@\" & watcher=$!; wait $watcher sh ",
		"no sh word":     "/bin/sh -c exec 3<&0; \"$@\" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper ",
		"a zsh snapshot": "/bin/zsh -c source /Users/someone/.claude/shell-snapshots/snapshot-zsh-1.sh 2>/dev/null || true && eval 'git fsmonitor--daemon run' ",
		"words before":   "nohup " + realWrapper,
		"bare git":       "",
	}
	for name, prefix := range cases {
		stubTables(t, table(claudeRows+"1200 100 1200 "+prefix+git+realGitWords+"\n"))
		got, err := BackgroundCommands(100)
		if err != nil || len(got) != 1 {
			t.Errorf("%s: got %v %v", name, got, err)
		}
	}
}

func TestShortLookUpGoneOnTheSecondReadingIsNotCounted(t *testing.T) {
	watcher := watcherRows(1200, 1201, 1202, "/usr/bin/git")
	calls := stubTables(t, table(claudeRows+watcher+ghRows+"  801   100   801 00:00 gh pr view main --json url\n"), table(claudeRows+watcher))
	got, err := BackgroundCommands(100)
	if err != nil || len(got) != 0 {
		t.Errorf("gone: got %v %v", got, err)
	}
	if *calls != 2 {
		t.Errorf("read %d times, want 2", *calls)
	}

	stubTables(t, table(claudeRows+watcher+ghRows))
	got, err = BackgroundCommands(100)
	if err != nil || !reflect.DeepEqual(got, []string{"gh"}) {
		t.Errorf("still there: got %v %v", got, err)
	}

	stubTables(t, table(claudeRows+ghRows), table(claudeRows+"  900   100   900 00:02 gh pr view main --json url\n"))
	got, err = BackgroundCommands(100)
	if err != nil || len(got) != 0 {
		t.Errorf("another pid in the second reading: got %v %v", got, err)
	}
}

func TestFailedSecondReadingCantTell(t *testing.T) {
	stubTables(t, table(claudeRows+youngSnapshotRows), func() (string, error) { return "", errors.New("boom") })
	if got, err := BackgroundCommands(100); err == nil {
		t.Errorf("a failed second reading was believed: %v", got)
	}
	stubTables(t, table(claudeRows+youngSnapshotRows), table("    1     0     1 /sbin/launchd\n"))
	if got, err := BackgroundCommands(100); err == nil {
		t.Errorf("a second reading without the pid was believed: %v", got)
	}
	stubTables(t, func() (string, error) { return "", errors.New("boom") })
	if got, err := BackgroundCommands(100); err == nil {
		t.Errorf("a failed first reading was believed: %v", got)
	}
}

// An old command beside a young look-up answers at once with the old one
// only: one name is enough to refuse, and no second reading is made.
func TestOldCommandBesideAYoungOneAnswersAtOnce(t *testing.T) {
	calls := stubTables(t, table(claudeRows+watcherRows(1200, 1201, 1202, "/usr/bin/git")+snapshotRows+ghRows))
	got, err := BackgroundCommands(100)
	if err != nil || !reflect.DeepEqual(got, []string{"node"}) || *calls != 1 {
		t.Errorf("got %v %v after %d readings", got, err, *calls)
	}
}

// Ages that don't read as ps's etime count as old: the answer comes at once.
func TestAnAgeThatDoesNotParseCountsAsOld(t *testing.T) {
	for _, age := range []string{"00:75", "1:2:3:4", "1-00:05", "-00:01", "00-", "123:00", "1-25:00:00"} {
		calls := stubTables(t, table(claudeRows+"  800   100   800 "+age+" gh pr view main --json url\n"))
		got, err := BackgroundCommands(100)
		if err != nil || !reflect.DeepEqual(got, []string{"gh"}) || *calls != 1 {
			t.Errorf("%q: got %v %v after %d readings", age, got, err, *calls)
		}
	}
}

func TestParseElapsed(t *testing.T) {
	for s, want := range map[string]time.Duration{
		"00:00":      0,
		"00:04":      4 * time.Second,
		"0:05":       5 * time.Second,
		"12:34":      12*time.Minute + 34*time.Second,
		"01:02:03":   time.Hour + 2*time.Minute + 3*time.Second,
		"2-03:04:05": 51*time.Hour + 4*time.Minute + 5*time.Second,
		"00:60":      -1,
		"1:2:3:4":    -1,
		"1-00:05":    -1,
		"-00:01":     -1,
		"":           -1,
		"00:0a":      -1,
		"1-24:00:00": -1,
		"123:00":     -1,
	} {
		if got := parseElapsed(s); got != want {
			t.Errorf("parseElapsed(%q) = %v, want %v", s, got, want)
		}
	}
}

// A young child that is not one of Claude Code's (an npm just started) and is
// still there a moment later counts.
func TestYoungCommandStillThereCounts(t *testing.T) {
	calls := stubTables(t, table(claudeRows+youngSnapshotRows))
	got, err := BackgroundCommands(100)
	if err != nil || !reflect.DeepEqual(got, []string{"node"}) || *calls != 2 {
		t.Errorf("got %v %v after %d readings", got, err, *calls)
	}
}
