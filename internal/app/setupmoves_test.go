package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/setupscan"
)

// A dropped move's notice says what the person can do next, once: a failed
// start already gives the command.
func TestSetupMoveNextStep(t *testing.T) {
	o := setupscan.MoveOutcome{Kind: setupscan.MoveDropped, Why: "Claude process 7 is running that conversation now: it was resumed somewhere else",
		Move: setupscan.Move{SessionID: "abc-123", Cwd: "/home/me/my shop"}}
	got := nextStep(o)
	if !strings.Contains(got, "Next: run \"arbor setup\" to see the command that continues it by hand (it lists dropped moves for 7 days)") {
		t.Errorf("next step = %q", got)
	}
	// The log hides conversation ids, so the log line points to setup
	// instead of holding the command (setupscan tests that setup shows it).
	if strings.Contains(got, "--resume") {
		t.Errorf("the log line holds a command the log would mask: %q", got)
	}
	if got := nextStep(setupscan.MoveOutcome{Kind: setupscan.MoveDropped, Why: "x"}); got != "" {
		t.Errorf("a move with no conversation got a next step: %q", got)
	}
}

// startMove refuses before anything else when the restore start would not
// find the conversation: a move never starts a new one.
func TestStartMoveNeverStartsANewConversation(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "code", "shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Model{userHome: home} // no desk, no agents: the check comes first
	_, err := m.startMove(context.Background(), setupscan.MoveLaunch{Move: setupscan.Move{SessionID: "abc-123", Cwd: dir}, Name: "shop"})
	if err == nil || !strings.Contains(err.Error(), "a move never starts a new conversation") {
		t.Errorf("startMove without a saved conversation: %v", err)
	}
}

// The move's start checks that the restore start will find the
// conversation (else it would start a new one): in the folder's
// conversations under ~/.claude.
func TestRestoreFindsTheConversation(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "code", "shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if restoreFinds(home, dir, "abc-123") {
		t.Fatal("found a conversation that is not there")
	}
	real, _ := filepath.EvalSymlinks(dir)
	path := filepath.Join(home, ".claude", "projects", crew.Slug(real), "abc-123.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !restoreFinds(home, dir, "abc-123") || restoreFinds(home, dir, "../abc-123") {
		t.Error("restoreFinds is wrong about the saved conversation")
	}
}
