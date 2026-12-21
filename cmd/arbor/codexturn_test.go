package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	turnThread  = "0199a2b3-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
	turnMarker  = "PAYLOAD-MARKER-7f3c"
	childTurnOn = "ARBOR_TEST_CODEX_TURN_ARGS"
)

func turnPayload(thread string) string {
	b, _ := json.Marshal(map[string]any{
		"type": "agent-turn-complete", "thread-id": thread, "turn-id": "1", "cwd": "/w", "client": "codex-tui",
		"input-messages": []string{"please " + turnMarker}, "last-assistant-message": "done " + turnMarker,
	})
	return string(b)
}

func turnArgs(home, name, key, payload string) []string {
	return []string{"--config-dir", home, "--agent", name, "--key", key, payload}
}

func reportFor(t *testing.T) (home, name, key string) {
	t.Helper()
	home = t.TempDir()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Open(home).OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	return home, name, key
}

func noMarkerUnder(t *testing.T, root string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), turnMarker) || strings.Contains(string(b), "please") {
			t.Errorf("%s holds the turn's messages", path)
		}
		return nil
	})
}

func TestCodexTurnKeepsOnlyTheConversationForTheRightSecret(t *testing.T) {
	home, name, key := reportFor(t)
	other, otherKey, _ := workspace.NewTurnReport()
	for what, args := range map[string][]string{
		"the wrong secret":   turnArgs(home, name, otherKey, turnPayload(turnThread)),
		"an unknown agent":   turnArgs(home, other, otherKey, turnPayload(turnThread)),
		"malformed JSON":     turnArgs(home, name, key, "{"+turnMarker),
		"huge JSON":          turnArgs(home, name, key, turnPayload(turnThread)+strings.Repeat(" ", codexcli.MaxTurnPayload)),
		"an id not Codex's":  turnArgs(home, name, key, turnPayload("../"+turnMarker)),
		"a relative home":    turnArgs("rel", name, key, turnPayload(turnThread)),
		"a missing argument": turnArgs(home, name, key, turnPayload(turnThread))[1:],
		"an extra argument":  append(turnArgs(home, name, key, turnPayload(turnThread)), "x"),
	} {
		if code := runCodexTurn(args, time.Now()); code != 0 {
			t.Errorf("%s: exit %d", what, code)
		}
		if id, _, ok := workspace.Open(home).TurnReportOf(name); ok {
			t.Errorf("%s: kept %q", what, id)
		}
	}
	if code := runCodexTurn(turnArgs(home, name, key, turnPayload(turnThread)), time.Now()); code != 0 {
		t.Errorf("exit %d", code)
	}
	if id, _, ok := workspace.Open(home).TurnReportOf(name); !ok || id != turnThread {
		t.Errorf("kept %q %v", id, ok)
	}
	if _, err := os.Stat(filepath.Join(home, workspace.TurnReportDir, other+".json")); !os.IsNotExist(err) {
		t.Errorf("an unknown agent's report made a file: %v", err)
	}
	noMarkerUnder(t, home)
}

func TestCodexTurnAsAProcess(t *testing.T) {
	if raw := os.Getenv(childTurnOn); raw != "" {
		var args []string
		if json.Unmarshal([]byte(raw), &args) != nil {
			os.Exit(3)
		}
		exitIfCodexTurn(args)
		os.Exit(4)
	}
	home, name, key := reportFor(t)
	_, otherKey, _ := workspace.NewTurnReport()
	for _, c := range []struct {
		what string
		args []string
		kept bool
	}{
		{"the wrong secret", turnArgs(home, name, otherKey, turnPayload(turnThread)), false},
		{"malformed JSON", turnArgs(home, name, key, "{"), false},
		{"no arguments", nil, false},
		{"the right secret", turnArgs(home, name, key, turnPayload(turnThread)), true},
	} {
		raw, _ := json.Marshal(append([]string{tmuxdesk.ReportWord}, c.args...))
		cmd := exec.Command(os.Args[0], "-test.run=^TestCodexTurnAsAProcess$")
		cmd.Env = append(os.Environ(), childTurnOn+"="+string(raw))
		began := time.Now()
		out, err := cmd.CombinedOutput()
		if err != nil || len(out) != 0 {
			t.Errorf("%s: %v, printed %q", c.what, err, out)
		}
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s: took %v", c.what, took)
		}
		if _, _, ok := workspace.Open(home).TurnReportOf(name); ok != c.kept {
			t.Errorf("%s: kept %v", c.what, ok)
		}
	}
	noMarkerUnder(t, home)
}
