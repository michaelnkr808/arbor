package main

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const childThreadsOn = "ARBOR_TEST_CODEX_TURN_THREADS"

const (
	mainOne  = "019b1a2c-0000-7000-8000-00000000000a"
	titleOne = "019b1a2c-0001-7000-8000-00000000000b"
	subOne   = "019b1a2c-0002-7000-8000-00000000000c"
	mainTwo  = "019b1a2c-0003-7000-8000-00000000000d"
	titleTwo = "019b1a2c-0004-7000-8000-00000000000e"
)

// standInCodex is a stand-in codex that plays the turns of an events file
// the way the real one ran its notify on 2026-12-13: for each line "main
// ID" it writes the session file of a terminal conversation of its own
// folder (once) and runs the notify for it; "helper ID" runs the notify for
// a thread Codex keeps no file for (the title it writes after the first
// turn); "sub ID PARENT" writes a sub-agent's file and runs its notify. The
// notify is its arguments, with Codex's note last, one turn after another.
const standInCodex = `#!/bin/sh
events=$1
shift
dir=$(pwd -P)
day="$CODEX_HOME/sessions/2026/12/13"
mkdir -p "$day"
while read -r kind id parent; do
  file="$day/rollout-2026-12-13T16-49-31-$id.jsonl"
  case "$kind" in
    main)
      [ -f "$file" ] || printf '{"timestamp":"2026-12-13T16:49:31Z","type":"session_meta","payload":{"session_id":"%s","id":"%s","timestamp":"2026-12-13T16:49:31Z","cwd":"%s","originator":"codex-tui","cli_version":"0.166.0","source":"cli","thread_source":"user"}}\n' "$id" "$id" "$dir" > "$file" ;;
    sub)
      printf '{"timestamp":"2026-12-13T16:49:40Z","type":"session_meta","payload":{"session_id":"%s","id":"%s","parent_thread_id":"%s","timestamp":"2026-12-13T16:49:40Z","cwd":"%s","originator":"codex-tui","cli_version":"0.166.0","source":{"subagent":{"thread_spawn":{"parent_thread_id":"%s","depth":1}}},"thread_source":"subagent"}}\n' "$parent" "$id" "$parent" "$dir" "$parent" > "$file" ;;
    helper) ;;
    *) exit 9 ;;
  esac
  "$@" "$(printf '{"type":"agent-turn-complete","thread-id":"%s","turn-id":"1","cwd":"%s","client":"codex-tui","input-messages":["please PAYLOAD-MARKER-7f3c"],"last-assistant-message":"done PAYLOAD-MARKER-7f3c"}' "$id" "$dir")"
done < "$events"
`

// playTurns runs the stand-in codex in dir with Codex's folder codexHome
// and the notify Arbor's start gives it, for the events lines.
func playTurns(t *testing.T, codex, codexHome, dir string, notify []string, events ...string) {
	t.Helper()
	ev := filepath.Join(t.TempDir(), "events")
	if err := os.WriteFile(ev, []byte(strings.Join(events, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(codex, append([]string{ev}, notify...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CODEX_HOME="+codexHome)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stand-in codex: %v %s", err, out)
	}
}

func TestTheReportKeepsTheAgentsConversationWhenCodexReportsItsOwnThreads(t *testing.T) {
	if os.Getenv(childThreadsOn) != "" {
		exitIfCodexTurn(flag.Args())
		os.Exit(4)
	}
	home, name, key := reportFor(t)
	codexHome := t.TempDir()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	arbor := filepath.Join(bin, "arbor")
	wrapper := "#!/bin/sh\nexec env " + childThreadsOn + "=1 '" + os.Args[0] + "' -test.run='^TestTheReportKeepsTheAgentsConversationWhenCodexReportsItsOwnThreads$' -- \"$@\"\n"
	codex := filepath.Join(bin, "codex")
	for path, body := range map[string]string{arbor: wrapper, codex: standInCodex} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	notify := []string{arbor, "codex-turn", "--config-dir", home, "--agent", name, "--key", key}
	ws := workspace.Open(home)
	agents := func() (string, []string) {
		var ids []string
		var reported []codexcli.Reported
		for _, r := range ws.TurnReportsOf(name) {
			ids = append(ids, r.Thread)
			reported = append(reported, codexcli.Reported{ID: r.Thread, At: r.At})
		}
		return codexcli.AgentConversation(codexHome, dir, reported), ids
	}

	playTurns(t, codex, codexHome, dir, notify, "main "+mainOne, "helper "+titleOne, "sub "+subOne+" "+mainOne)
	got, ids := agents()
	if !slices.Equal(ids, []string{subOne, titleOne, mainOne}) {
		t.Fatalf("the report holds %v", ids)
	}
	if got != mainOne {
		t.Errorf("after the title and a sub-agent reported, the agent's conversation is %q, want %q", got, mainOne)
	}

	playTurns(t, codex, codexHome, dir, notify, "main "+mainTwo, "helper "+titleTwo)
	if got, ids := agents(); got != mainTwo {
		t.Errorf("after /new: %q (report holds %v), want %q", got, ids, mainTwo)
	}
	playTurns(t, codex, codexHome, dir, notify, "sub "+subOne+" "+mainTwo)
	if got, _ := agents(); got != mainTwo {
		t.Errorf("a sub-agent's later turn moved it to %q", got)
	}
	noMarkerUnder(t, home)
}
