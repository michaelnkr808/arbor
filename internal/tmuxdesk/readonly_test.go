package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadingCommand(t *testing.T) {
	reads := [][]string{
		{"list-panes", "-a"}, {"list-sessions"}, {"list-keys"}, {"capture-pane", "-p", "-t", "%1"},
		{"has-session", "-t", "=x"}, {"show-options", "-gv", "prefix"}, {"display-message", "-p", "#{pid}"},
		{"display-message", "-p", "-t", "%1", `#{pane_id}\;`}, // an escaped ";" is plain text
	}
	for _, args := range reads {
		if !ReadingCommand(args) {
			t.Errorf("%q refused", args)
		}
	}
	writes := [][]string{
		nil, {}, {"display-message", "hello"}, {"send-keys", "-t", "%1", "x"}, {"set-option", "-g", "x", "y"},
		{"select-pane", "-t", "%1"}, {"kill-server"}, {"new-session"}, {"swap-pane"}, {"show"}, {"if-shell", "true", "kill-server"},
		// a second command after ";" or after an argument ending in ";"
		{"list-panes", ";", "kill-server"}, {"list-panes", "-a;", "kill-server"}, {"has-session", "-t", "=x;", "kill-server"},
		{"display-message", "-p", "#{pid};", "kill-server"}, {"show-options", ";"},
		// capture-pane without -p writes a paste buffer
		{"capture-pane", "-t", "%1"}, {"capture-pane", "-J", "-t", "%1", "-S", "-50"},
	}
	for _, args := range writes {
		if ReadingCommand(args) {
			t.Errorf("%q accepted", args)
		}
	}
}

// TestReadOnlyDeskRunsNoWrite gives a read-only Desk a tmux that records
// every call: a write is refused before tmux runs, a read goes through.
func TestReadOnlyDeskRunsNoWrite(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" >> '"+log+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := New()
	d.TmuxBin = bin
	d.ReadOnly = true
	if _, err := d.tmux(context.Background(), d.Timeout, "send-keys", "-t", "%1", "x"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("send-keys: got %v, want ErrReadOnly", err)
	}
	if _, err := d.tmux(context.Background(), d.Timeout, "list-sessions"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	if got := strings.TrimSpace(string(data)); got != "-u list-sessions" {
		t.Fatalf("tmux ran %q, want only list-sessions, with -u", got)
	}
}
