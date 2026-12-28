package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestOldEventFilesGoOnceTheAgentsAreKnown(t *testing.T) {
	m := newDeskEnv(t).m
	old := time.Now().Add(-2 * turnReportGrace)
	file := func(name string, at time.Time) string {
		t.Helper()
		path := m.ws.OwnEventsPath(name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	there := func(path string) bool {
		_, err := os.Lstat(path)
		return err == nil
	}
	idle, basic, gone, fresh := file("idle", old), file("basic", old), file("gone", old), file("fresh", time.Now())
	in := m.agents.Inner()
	in.OpenCodePanes = []agentsview.CodexPane{{Name: "idle"}}
	in.BasicPanes = []agentsview.CodexPane{{Name: "basic"}}

	in.Polled, in.PanesUnread = false, false
	m.pruneOwnEvents()
	in.Polled, in.PanesUnread = true, true
	m.pruneOwnEvents()
	if !there(gone) {
		t.Fatal("a file went before the running agents were known")
	}
	in.PanesUnread = false
	m.pruneOwnEvents()
	if there(gone) {
		t.Error("the file of an agent that is gone stays")
	}
	for name, path := range map[string]string{"a long idle agent": idle, "another program's agent": basic, "a start just now": fresh} {
		if !there(path) {
			t.Errorf("the file of %s is gone", name)
		}
	}
}
