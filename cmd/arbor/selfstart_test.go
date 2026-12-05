package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func found(string) (string, error)   { return "/opt/bin/tmux", nil }
func missing(string) (string, error) { return "", errors.New("not found") }

const testExe = "/Users/me/bin/arbor"

// fakeSession is one tmux session the fake knows.
type fakeSession struct {
	mark  bool   // carries @arbor-desk
	panes string // what list-panes prints (dead, program in front, start command)
	root  string // @arbor-desk-root ("" when not set)
	path  string // #{session_path}
	// leftover is what list-panes prints for the leftover check's format
	// (tmuxdesk.LeftoverFormat); "" when the test doesn't need it.
	leftover string
}

// livePanes is a session where Arbor runs in its first pane, with a shell
// window next to it.
var livePanes = "0\tarbor\t/usr/bin/env -u ANTHROPIC_API_KEY " + testExe + "\n0\tzsh\t\n"

// fakeTmux answers has-session, show-options, list-panes and display-message
// from a table of sessions.
func fakeTmuxSessions(sessions map[string]fakeSession) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		// Skip a leading "-L socket".
		if len(args) > 2 && args[0] == "-L" {
			args = args[2:]
		}
		name := ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-t" {
				name = strings.TrimPrefix(args[i+1], "=")
			}
		}
		// Like real tmux, the commands that take a pane target don't find a
		// session by a bare "=name"; they need "=name:".
		switch args[0] {
		case "show-options", "set-option", "display-message":
			var ok bool
			if name, ok = strings.CutSuffix(name, ":"); !ok {
				return "", errors.New("no such session")
			}
		}
		ses, exists := sessions[name]
		if !exists {
			return "", errors.New("can't find session")
		}
		switch args[0] {
		case "has-session":
			return "", nil
		case "show-options":
			switch args[len(args)-1] {
			case "@arbor-desk":
				if ses.mark {
					return "1\n", nil
				}
				return "", nil
			case "@arbor-desk-root":
				if ses.root == "" {
					return "", nil
				}
				return ses.root + "\n", nil
			}
		case "list-panes":
			if args[len(args)-1] == tmuxdesk.LeftoverFormat {
				return ses.leftover, nil
			}
			return ses.panes, nil
		case "display-message":
			return ses.path + "\n", nil
		}
		return "", errors.New("unexpected " + args[0])
	}
}

// fakeTmux is the short form: sessions maps a name to whether it is a
// running Arbor (marked, with a live Arbor pane) or something else.
func fakeTmux(sessions map[string]bool) func(args ...string) (string, error) {
	table := map[string]fakeSession{}
	for name, isArbor := range sessions {
		if isArbor {
			table[name] = fakeSession{mark: true, panes: livePanes}
		} else {
			table[name] = fakeSession{panes: "0\tzsh\t\n"}
		}
	}
	return fakeTmuxSessions(table)
}

func newStart(args []string, sessions map[string]bool) selfStart {
	return selfStart{Args: args, Exe: testExe, Environ: []string{"HOME=/h", "LANG=en_US.UTF-8"}, LookPath: found, Tmux: fakeTmux(sessions)}
}

// startIn is a plain start from folder cwd with the given sessions.
func startIn(cwd string, args []string, sessions map[string]fakeSession) selfStart {
	s := newStart(args, nil)
	s.Cwd = cwd
	s.Tmux = fakeTmuxSessions(sessions)
	return s
}

// create is the exact new-session argv: env and its arguments, never one string.
func create(name string, exe string, args ...string) []string {
	want := []string{"new-session", "-d", "-s", name, "--", "/usr/bin/env"}
	for _, k := range keys.StrippedEnv() {
		want = append(want, "-u", k)
	}
	want = append(want, exe)
	return append(want, args...)
}

func TestPlainArborStartsASessionWithEnvAndNoShell(t *testing.T) {
	run, note, refuse := newStart(nil, nil).plan()
	if run == nil || note != "" || refuse != "" {
		t.Fatalf("run %+v note %q refuse %q", run, note, refuse)
	}
	if run.Bin != "/opt/bin/tmux" {
		t.Errorf("program = %q", run.Bin)
	}
	want := [][]string{
		create("arbor", testExe),
		{"set-option", "-t", "=arbor:", "@arbor-desk", "1"},
		{"set-option", "-t", "=arbor:", "@arbor-desk-root", ""},
		{"attach-session", "-t", "=arbor"},
	}
	if !reflect.DeepEqual(run.Steps, want) {
		t.Errorf("steps:\n got %q\nwant %q", run.Steps, want)
	}
}

func TestAPathWithASpaceStaysOneArgument(t *testing.T) {
	exe := "/Users/me/my tools/arbor"
	run, _, _ := selfStart{Args: []string{"--session", "/a b/c.json"}, Exe: exe, Environ: []string{"LC_ALL=en_US.UTF-8"}, LookPath: found, Tmux: fakeTmux(nil)}.plan()
	if run == nil {
		t.Fatal("no run")
	}
	want := create("arbor", exe, "--session", "/a b/c.json")
	if !reflect.DeepEqual(run.Steps[0], want) {
		t.Errorf("argv:\n got %q\nwant %q", run.Steps[0], want)
	}
}

func TestEveryFlagPassesThroughAfterTheExe(t *testing.T) {
	args := []string{"--session", "/s/one.json", "--config-dir", "/c"}
	run, _, _ := newStart(args, nil).plan()
	if run == nil || !reflect.DeepEqual(run.Steps[0], create("arbor", testExe, args...)) {
		t.Fatalf("run = %+v", run)
	}
}

func TestInsideTmuxArborNeverNests(t *testing.T) {
	for _, env := range [][]string{{"TMUX=/tmp/tmux-1/default,1,0"}, {"TMUX_PANE=%3"}} {
		s := newStart([]string{"--config-dir", "/c"}, nil)
		s.Environ = env
		run, note, refuse := s.plan()
		if run != nil || note != "" || refuse != "" {
			t.Errorf("env %v: run %+v note %q refuse %q: nested tmux inside tmux", env, run, note, refuse)
		}
	}
}

func TestNoTmuxFlagTurnsTheSelfStartOff(t *testing.T) {
	s := newStart([]string{"--no-tmux"}, nil)
	s.NoTmux = true
	if run, note, refuse := s.plan(); run != nil || note != "" || refuse != "" {
		t.Errorf("run %+v note %q refuse %q with --no-tmux", run, note, refuse)
	}
}

func TestWithoutTmuxArborStartsAsBeforeWithAOneLineNotice(t *testing.T) {
	s := newStart(nil, nil)
	s.LookPath = missing
	run, note, _ := s.plan()
	if run != nil || !strings.Contains(note, "tmux isn't installed") || strings.Contains(note, "\n") {
		t.Errorf("run %+v notice %q", run, note)
	}
}

func TestAnExistingArborSessionIsReattachedWhenNoFlagsAreGiven(t *testing.T) {
	run, _, refuse := newStart(nil, map[string]bool{"arbor": true}).plan()
	want := [][]string{{"attach-session", "-t", "=arbor"}}
	if run == nil || refuse != "" || !reflect.DeepEqual(run.Steps, want) {
		t.Errorf("run %+v refuse %q, want %q", run, refuse, want)
	}
}

func TestAnExistingArborSessionRefusesFlagsInsteadOfDroppingThem(t *testing.T) {
	for _, args := range [][]string{{"--session", "/s.json"}, {"--config-dir", "/c"}} {
		run, _, refuse := newStart(args, map[string]bool{"arbor": true}).plan()
		want := "Arbor is already running in tmux session arbor; quit it first, or use --no-tmux"
		if run != nil || refuse != want {
			t.Errorf("args %v: run %+v refuse %q", args, run, refuse)
		}
	}
}

func TestASessionCalledArborThatIsNotArborGetsArborDesk(t *testing.T) {
	run, note, refuse := newStart([]string{"--config-dir", "/c"}, map[string]bool{"arbor": false}).plan()
	if run == nil || refuse != "" || !strings.Contains(note+run.Note, "arbor-desk") {
		t.Fatalf("run %+v note %q refuse %q", run, note, refuse)
	}
	if !reflect.DeepEqual(run.Steps[0], create("arbor-desk", testExe, "--config-dir", "/c")) || run.Steps[3][2] != "=arbor-desk" {
		t.Errorf("steps = %q", run.Steps)
	}
	// An Arbor already in arbor-desk is reattached (no flags) or refused (flags).
	both := map[string]bool{"arbor": false, "arbor-desk": true}
	run, _, _ = newStart(nil, both).plan()
	if run == nil || !reflect.DeepEqual(run.Steps, [][]string{{"attach-session", "-t", "=arbor-desk"}}) {
		t.Errorf("reattach: %+v", run)
	}
	if run, _, refuse = newStart([]string{"--config-dir", "/c"}, both).plan(); run != nil || !strings.Contains(refuse, "session arbor-desk") {
		t.Errorf("flags: run %+v refuse %q", run, refuse)
	}
	// Both taken by something else: stop.
	if run, _, refuse = newStart(nil, map[string]bool{"arbor": false, "arbor-desk": false}).plan(); run != nil || refuse == "" {
		t.Errorf("both taken: run %+v refuse %q", run, refuse)
	}
}

// The session records the folder Arbor was started for.
func TestANewSessionRecordsTheStartFolder(t *testing.T) {
	run, _, _ := startIn("/work/repoA", nil, nil).plan()
	if want := []string{"set-option", "-t", "=arbor:", "@arbor-desk-root", "/work/repoA"}; run == nil || !reflect.DeepEqual(run.Steps[2], want) {
		t.Errorf("steps %q, want %q", run.Steps, want)
	}
}

// A marked session where Arbor no longer runs (it crashed; only a
// shell window, an attach split or a dead pane is left) gets a fresh Arbor in
// a new window, so its startup puts back a stranded agent pane.
func TestAMarkedSessionWithoutArborStartsArborAgainThere(t *testing.T) {
	leftovers := map[string]string{
		"a shell window":      "0\tzsh\t\n",
		"an attach split":     "0\tclaude\tclaude --resume abc\n",
		"a dead arbor pane":   "1\tarbor\t/usr/bin/env -u ANTHROPIC_API_KEY " + testExe + "\n0\tzsh\t\n",
		"an agent shown here": "0\tnode\tclaude\n",
	}
	for what, panes := range leftovers {
		for _, args := range [][]string{nil, {"--session", "/s.json"}} {
			sessions := map[string]fakeSession{"arbor": {mark: true, panes: panes, root: "/work/repoA"}}
			run, note, refuse := startIn("/work/repoB", args, sessions).plan()
			if run == nil || note != "" || refuse != "" {
				t.Fatalf("%s %v: run %+v note %q refuse %q", what, args, run, note, refuse)
			}
			window := []string{"new-window", "-t", "=arbor:", "-c", "/work/repoB", "--"}
			window = append(window, create("arbor", testExe, args...)[5:]...)
			want := [][]string{
				window,
				{"set-option", "-t", "=arbor:", "@arbor-desk-root", "/work/repoB"},
				{"attach-session", "-t", "=arbor"},
			}
			if !reflect.DeepEqual(run.Steps, want) {
				t.Errorf("%s %v: steps\n got %q\nwant %q", what, args, run.Steps, want)
			}
			if !strings.Contains(run.Note, "starts again") {
				t.Errorf("%s: note %q", what, run.Note)
			}
		}
	}
}

// An Arbor from another copy of the binary still counts as running (its
// program name is arbor), so no second Arbor starts beside it.
func TestArborFromAnotherBinaryStillCountsAsRunning(t *testing.T) {
	sessions := map[string]fakeSession{"arbor": {mark: true, panes: "0\tarbor\t/usr/bin/env /old/build/arbor\n", root: "/work/repoA"}}
	run, _, refuse := startIn("/work/repoA", nil, sessions).plan()
	if run == nil || refuse != "" || !reflect.DeepEqual(run.Steps, [][]string{{"attach-session", "-t", "=arbor"}}) {
		t.Errorf("run %+v refuse %q", run, refuse)
	}
}

// When tmux can't list the panes, reattach as before rather than risk a
// second Arbor.
func TestWhenPanesCantBeListedArborReattaches(t *testing.T) {
	s := startIn("/work/repoA", nil, nil)
	inner := fakeTmuxSessions(map[string]fakeSession{"arbor": {mark: true, root: "/work/repoA"}})
	s.Tmux = func(args ...string) (string, error) {
		if args[0] == "list-panes" {
			return "", errors.New("tmux said no")
		}
		return inner(args...)
	}
	run, _, refuse := s.plan()
	if run == nil || refuse != "" || len(run.Steps) != 1 || run.Steps[0][0] != "attach-session" {
		t.Errorf("run %+v refuse %q", run, refuse)
	}
}

// Plain arbor in another folder is refused instead of opening the
// other project; the same folder still attaches.
func TestARunningArborForAnotherFolderIsRefused(t *testing.T) {
	sessions := map[string]fakeSession{"arbor": {mark: true, panes: livePanes, root: "/h/repoA"}}
	run, _, refuse := startIn("/h/repoB", nil, sessions).plan()
	want := "Arbor is open for ~/repoA. Quit it there, or run arbor --no-tmux here."
	if run != nil || refuse != want {
		t.Errorf("run %+v refuse %q, want %q", run, refuse, want)
	}
	run, _, refuse = startIn("/h/repoA/", nil, sessions).plan()
	if run == nil || refuse != "" || !reflect.DeepEqual(run.Steps, [][]string{{"attach-session", "-t", "=arbor"}}) {
		t.Errorf("same folder: run %+v refuse %q", run, refuse)
	}
}

// Folders are compared after following links (/tmp is /private/tmp on macOS).
func TestTheSameFolderThroughALinkStillAttaches(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	sessions := map[string]fakeSession{"arbor": {mark: true, panes: livePanes, root: real}}
	if run, _, refuse := startIn(link, nil, sessions).plan(); run == nil || refuse != "" {
		t.Errorf("run %+v refuse %q", run, refuse)
	}
}

// A session from an older Arbor has no @arbor-desk-root: the session's own
// start folder stands in for it; with neither, it attaches as before.
func TestAnOlderSessionFallsBackToTheSessionFolder(t *testing.T) {
	old := map[string]fakeSession{"arbor": {mark: true, panes: livePanes, path: "/h/repoA"}}
	if run, _, refuse := startIn("/h/repoB", nil, old).plan(); run != nil || !strings.Contains(refuse, "open for ~/repoA") {
		t.Errorf("other folder: run %+v refuse %q", run, refuse)
	}
	if run, _, refuse := startIn("/h/repoA", nil, old).plan(); run == nil || refuse != "" {
		t.Errorf("same folder: run %+v refuse %q", run, refuse)
	}
	unknown := map[string]fakeSession{"arbor": {mark: true, panes: livePanes}}
	if run, _, refuse := startIn("/h/repoB", nil, unknown).plan(); run == nil || refuse != "" {
		t.Errorf("nothing recorded: run %+v refuse %q", run, refuse)
	}
}

// An older build failed to set the mark, so a session called arbor may run
// Arbor without it. It is adopted (marked, same rules as a marked session),
// never answered with a second Arbor in arbor-desk.
func TestAnUnmarkedSessionRunningArborIsAdopted(t *testing.T) {
	old := map[string]fakeSession{"arbor": {panes: livePanes, path: "/h/repoA"}}
	run, _, refuse := startIn("/h/repoA", nil, old).plan()
	want := [][]string{
		{"set-option", "-t", "=arbor:", "@arbor-desk", "1"},
		{"attach-session", "-t", "=arbor"},
	}
	if run == nil || refuse != "" || !reflect.DeepEqual(run.Steps, want) {
		t.Errorf("same folder: run %+v refuse %q, want %q", run, refuse, want)
	}
	run, _, refuse = startIn("/h/repoB", nil, old).plan()
	if want := "Arbor is open for ~/repoA. Quit it there, or run arbor --no-tmux here."; run != nil || refuse != want {
		t.Errorf("other folder: run %+v refuse %q, want %q", run, refuse, want)
	}
	if run, _, refuse = startIn("/h/repoA", []string{"--config-dir", "/c"}, old).plan(); run != nil || !strings.Contains(refuse, "already running") {
		t.Errorf("flags: run %+v refuse %q", run, refuse)
	}
}

// An unmarked session called arbor with no Arbor in it is someone else's:
// Arbor starts in arbor-desk with a note, as before. When tmux can't list its
// panes it is not adopted either.
func TestAnUnmarkedSessionWithoutArborIsLeftAlone(t *testing.T) {
	for what, panes := range map[string]string{
		"a shell":               "0\tzsh\t\n",
		"a dead arbor pane":     "1\tarbor\t/usr/bin/env " + testExe + "\n",
		"an editor on a folder": "0\tvim\tvim /h/code/arbor\n",
		"env running something": "0\tnode\t/usr/bin/env -u X FOO=1 node /h/arbor\n",
	} {
		sessions := map[string]fakeSession{"arbor": {panes: panes, path: "/h/repoA"}}
		run, _, refuse := startIn("/h/repoA", nil, sessions).plan()
		if run == nil || refuse != "" || !strings.Contains(run.Note, "arbor-desk") || run.Steps[0][3] != "arbor-desk" {
			t.Errorf("%s: run %+v refuse %q", what, run, refuse)
		}
	}
	s := startIn("/h/repoA", nil, nil)
	inner := fakeTmuxSessions(map[string]fakeSession{"arbor": {path: "/h/repoA"}})
	s.Tmux = func(args ...string) (string, error) {
		if args[0] == "list-panes" {
			return "", errors.New("tmux said no")
		}
		return inner(args...)
	}
	if run, _, refuse := s.plan(); run == nil || refuse != "" || run.Steps[0][3] != "arbor-desk" {
		t.Errorf("can't list: run %+v refuse %q", run, refuse)
	}
}

// While Arbor has handed the terminal to the editor or claude attach, the
// program in front is not Arbor; an Arbor from another copy of the binary is
// still found by its start command.
func TestArborBehindTheEditorFromAnotherBinaryStillCounts(t *testing.T) {
	for _, panes := range []string{
		"0\tnvim\t/usr/bin/env -u ANTHROPIC_API_KEY /old/build/arbor --config-dir /c\n",
		"0\tclaude\t/usr/bin/env \"/old/my build/arbor\"\n",
	} {
		sessions := map[string]fakeSession{"arbor": {mark: true, panes: panes, root: "/h/repoA"}}
		run, _, refuse := startIn("/h/repoA", nil, sessions).plan()
		if run == nil || refuse != "" || !reflect.DeepEqual(run.Steps, [][]string{{"attach-session", "-t", "=arbor"}}) {
			t.Errorf("panes %q: run %+v refuse %q", panes, run, refuse)
		}
	}
}

// tmux reads new-window -c as a format: every # is doubled so a folder named
// with #{...} is taken as written.
func TestTheRestartFolderIsNotReadAsAFormat(t *testing.T) {
	sessions := map[string]fakeSession{"arbor": {mark: true, panes: "0\tzsh\t\n"}}
	run, _, _ := startIn("/h/a#{session_path}#b", nil, sessions).plan()
	if run == nil || run.Steps[0][0] != "new-window" || run.Steps[0][4] != "/h/a##{session_path}##b" {
		t.Fatalf("steps %q", run.Steps)
	}
	if run.Steps[1][4] != "/h/a#{session_path}#b" {
		t.Errorf("the recorded folder is not the real one: %q", run.Steps[1])
	}
}

func TestTestSocketGoesInFrontOfEveryTmuxCommand(t *testing.T) {
	s := newStart([]string{"--config-dir", "/c"}, nil)
	s.Socket = "arbor-live-x"
	run, _, _ := s.plan()
	if run == nil {
		t.Fatal("no run")
	}
	for _, step := range run.Steps {
		if step[0] != "-L" || step[1] != "arbor-live-x" {
			t.Errorf("step lacks the socket: %q", step)
		}
	}
}

func TestTheNoTmuxNoticeReachesTheStatusLine(t *testing.T) {
	m := startOnHome(t, startOptions{root: folder(t), startNote: noTmuxNotice})
	if view := m.View(); !strings.Contains(view, "tmux isn't installed") {
		t.Errorf("the notice is not shown:\n%s", view)
	}
	m = startOnHome(t, startOptions{root: folder(t), startNote: noTmuxNotice})
	if view := m.View(); !strings.Contains(view, "tmux isn't installed") {
		t.Errorf("the notice is not shown in a project:\n%s", view)
	}
}

// runTmux runs the steps in order with the real terminal, gives the tmux
// client the user's environment unchanged (the keys are removed by env inside
// the session, not here), and returns the last step's exit status.
func TestRunTmuxRunsTheStepsPassesTheEnvironmentAndReturnsTheLastStatus(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.txt")
	script := "#!/bin/sh\necho \"$@\" >> " + out + "\necho \"KEY=$ANTHROPIC_API_KEY\" >> " + out + "\ncase \"$1\" in attach-session) exit 7;; esac\n"
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "left-alone")
	run := &tmuxRun{Bin: bin, Steps: [][]string{{"new-session", "-d"}, {"attach-session", "-t", "=arbor"}}}
	if got := runTmux(run); got != 7 {
		t.Errorf("exit status = %d, want the last step's 7", got)
	}
	data, _ := os.ReadFile(out)
	want := "new-session -d\nKEY=left-alone\nattach-session -t =arbor\nKEY=left-alone\n"
	if string(data) != want {
		t.Errorf("the fake tmux saw %q, want %q", data, want)
	}
}

// Only the program a pane's start command runs identifies Arbor. A command
// that merely mentions Arbor's path (an editor or a tail on a file next to
// it) leaves an unmarked session alone, while each case arborRunsIn promises
// still counts: the pane Arbor created, an Arbor from another copy after env,
// and Arbor as the program in front.
func TestOnlyTheProgramAStartCommandRunsCountsAsArbor(t *testing.T) {
	for what, panes := range map[string]string{
		"a tail on Arbor's path":        "0\ttail\ttail -f " + testExe + "\n",
		"a log next to Arbor":           "0\tless\tless " + testExe + ".log\n",
		"a folder under Arbor's path":   "0\tzsh\tzsh -c 'cd " + testExe + "-src'\n",
		"env setting Arbor's path":      "0\tvim\t/usr/bin/env EDITOR=" + testExe + " vim\n",
		"env running a sibling program": "0\tnode\t/usr/bin/env " + testExe + "-helper\n",
	} {
		s := startIn("/h/repoA", nil, map[string]fakeSession{"arbor": {panes: panes, path: "/h/repoA"}})
		if runs, known := s.arborRunsIn("arbor"); runs || !known {
			t.Errorf("%s: runs %v known %v, want not Arbor", what, runs, known)
		}
		run, _, refuse := s.plan()
		if run == nil || refuse != "" || run.Steps[0][3] != "arbor-desk" {
			t.Errorf("%s: run %+v refuse %q, want a new Arbor in arbor-desk", what, run, refuse)
		}
	}
	for what, panes := range map[string]string{
		"the pane Arbor created":           "0\tnvim\t/usr/bin/env -u ANTHROPIC_API_KEY -u OPENAI_API_KEY " + testExe + " --config-dir /c\n",
		"this Arbor started directly":      "0\tclaude\t" + testExe + "\n",
		"another copy after env":           "0\tnvim\t/usr/bin/env -u X /old/build/arbor\n",
		"another copy with a space":        "0\tclaude\t/usr/bin/env \"/old/my build/arbor\"\n",
		"arbor in front, no start command": "0\tarbor\t\n",
	} {
		s := startIn("/h/repoA", nil, map[string]fakeSession{"arbor": {panes: panes, path: "/h/repoA"}})
		if runs, known := s.arborRunsIn("arbor"); !runs || !known {
			t.Errorf("%s: runs %v known %v, want Arbor", what, runs, known)
		}
	}
}

// The tmux client Arbor launches keeps the full environment on purpose (it
// may start the owner's tmux server, whose later sessions should get their
// normal environment). What keeps the keys from Arbor is that every step that
// starts a program runs it through env with every key variable removed: a
// new session, a restart in a marked session and a reused leftover.
func TestEveryStepThatStartsArborRemovesTheKeys(t *testing.T) {
	plans := map[string]selfStart{
		"new session": startIn("/h/repoA", nil, nil),
		"restart":     startIn("/h/repoA", nil, map[string]fakeSession{"arbor": {mark: true, panes: "0\tzsh\t\n"}}),
	}
	steps := map[string][][]string{
		"reuse": startIn("/h/repoA", nil, nil).reuse(&tmuxRun{}, "arbor", "%1").Steps,
	}
	for what, s := range plans {
		run, _, refuse := s.plan()
		if run == nil || refuse != "" {
			t.Fatalf("%s: run %+v refuse %q", what, run, refuse)
		}
		steps[what] = run.Steps
	}
	runs := 0
	for what, list := range steps {
		for _, step := range list {
			switch step[0] {
			case "new-session", "new-window", "respawn-pane":
			default:
				continue
			}
			runs++
			_, program, ok := strings.Cut(strings.Join(step, "\x00"), "\x00--\x00")
			words := strings.Split(program, "\x00")
			if !ok || words[0] != "/usr/bin/env" {
				t.Errorf("%s: %q does not start through env", what, step)
				continue
			}
			for _, key := range keys.StrippedEnv() {
				if !strings.Contains(program, "-u\x00"+key+"\x00") {
					t.Errorf("%s: %q keeps %s", what, step, key)
				}
			}
		}
	}
	if runs == 0 {
		t.Error("no step started a program")
	}
}

// With no UTF-8 locale (a plain ssh session that sent no LANG), the new
// session and the attach run as "tmux -u ...", so Arbor's screen is drawn in
// UTF-8; the other steps are as always. Any one of LC_ALL, LC_CTYPE or LANG
// naming UTF-8 keeps every command as it is.
func TestSelfStartWithoutAUTF8Locale(t *testing.T) {
	for _, env := range [][]string{nil, {"LANG=C"}, {"LC_ALL=C", "LANG="}, {"LANG=POSIX", "LC_CTYPE=en_US.ISO8859-1"}} {
		s := newStart(nil, nil)
		s.Environ = append([]string{"HOME=/h"}, env...)
		run, _, refuse := s.plan()
		if run == nil || refuse != "" {
			t.Fatalf("%q: no plan (%q)", env, refuse)
		}
		for _, step := range run.Steps {
			switch {
			case slices.Contains(step, "new-session"), slices.Contains(step, "attach-session"):
				if step[0] != "-u" {
					t.Errorf("%q: %q has no -u", env, step)
				}
			case slices.Contains(step, "-u") && step[0] == "-u":
				t.Errorf("%q: %q got -u", env, step)
			}
		}
		// Reattaching to a running desk too.
		s.Tmux = fakeTmux(map[string]bool{"arbor": true})
		if run, _, _ := s.plan(); run == nil || !slices.Equal(run.Steps[len(run.Steps)-1], []string{"-u", "attach-session", "-t", "=arbor"}) {
			t.Errorf("%q: reattach %v", env, run)
		}
	}
	for _, env := range [][]string{{"LANG=en_US.UTF-8"}, {"LC_ALL=C.UTF-8"}, {"LC_CTYPE=UTF-8"}, {"LANG=C", "LC_CTYPE=de_DE.utf8"}} {
		s := newStart(nil, nil)
		s.Environ = env
		run, _, _ := s.plan()
		for _, step := range run.Steps {
			if step[0] == "-u" {
				t.Errorf("%q: %q got -u", env, step)
			}
		}
	}
	// The hint after a failed attach still names the session.
	if got := attachHint([]string{"-u", "attach-session", "-t", "=arbor"}); !strings.Contains(got, "tmux attach -t arbor") {
		t.Errorf("attachHint with -u = %q", got)
	}
}
