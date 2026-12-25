package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const clearedConversation = "33333333-4444-4555-8666-777777777777"

func TestAModelPickedBeforeAClearIsWhatItStartsAgainOn(t *testing.T) {
	k := programs.ByID(programs.IDClaudeCode)
	sc := startedOnDefault(t, k, "opus")
	n := agentNamed(sc.m.tree, "helper")
	window := sc.m.agents.Inner().Started["helper"]
	window.Role, window.ModelFrom, window.Pane, window.PID, window.Start = "Anyone", tree.ModelDefault, "%73", 7300, "Sat Nov 28 09:00:00 2026"
	const start = "Sat Nov 28 09:00:00 2026"
	sc.m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == 7300 || pid == os.Getpid() {
			return start, nil
		}
		return "", os.ErrNotExist
	}, nil)
	real, err := filepath.EvalSymlinks(sc.a.Path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(sc.m.userHome, ".claude", "projects", crew.Slug(real))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	at := time.Now().Add(time.Second)
	says := func(conv, line string) {
		t.Helper()
		sc.m.agents.Inner().Started["helper"] = window
		at = at.Add(time.Second)
		files[conv] += fmt.Sprintf(line, at.UTC().Format(time.RFC3339Nano)) + "\n"
		if err := os.WriteFile(filepath.Join(dir, conv+".jsonl"), []byte(files[conv]), 0o600); err != nil {
			t.Fatal(err)
		}
		sc.setSessions("helper")
		sc.setPanes("7300\thelper\t%73\t" + sc.a.Path + "\t" + sc.a.ID)
		sc.listing(fakeSession{ID: conv[:8], Name: "helper", Cwd: sc.a.Path, State: "idle", Status: "idle", PID: 7300, SessionID: conv})
		sc.poll(t)
		sc.poll(t)
	}
	answer := func(model string) string {
		return `{"type":"assistant","timestamp":"%s","message":{"model":"` + model + `","content":[]}}`
	}
	says(helperConversation, answer("claude-opus-4-5"))
	says(helperConversation, `{"type":"user","timestamp":"%s","message":{"role":"user","content":"<local-command-stdout>Set model to Sonnet 4.5</local-command-stdout>"}}`)
	says(helperConversation, answer("claude-sonnet-4-5"))
	if n.AgentModel != "claude-sonnet-4-5" || n.ModelFrom != tree.ModelPicked {
		t.Fatalf("the person's /model: recorded %q from %q", n.AgentModel, n.ModelFrom)
	}
	says(clearedConversation, answer("claude-sonnet-4-5"))
	if n.ResumeID != clearedConversation {
		t.Fatalf("the record did not follow the /clear: %q", n.ResumeID)
	}
	if n.AgentModel != "claude-sonnet-4-5" || n.ModelFrom != tree.ModelPicked {
		t.Errorf("after /clear: recorded %q from %q", n.AgentModel, n.ModelFrom)
	}
	sc.setSessions()
	sc.setPanes()
	before := len(sc.tmuxCallsNamed(t, "new-session"))
	if _, err := sc.m.agents.ResumeAgent(context.Background(), k.Runtime, clearedConversation, sc.a.Path, "helper", false); err != nil {
		t.Fatal(err)
	}
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != before+1 || !strings.Contains(strings.Join(calls[before], " "), "--model claude-sonnet-4-5") {
		t.Errorf("started again with %v", calls[before:])
	}
}
