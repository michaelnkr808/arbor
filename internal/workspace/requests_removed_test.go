package workspace_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const rootNode = `"root":{"id":"root","type":"root","title":"root","status":"idle"}`

func saveSession(t *testing.T, w *workspace.Workspace, id, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.SessionPath(id)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.SessionPath(id), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func removedProject(t *testing.T, w *workspace.Workspace, text string) string {
	t.Helper()
	p, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saveSession(t, w, p.ID, text)
	if err := w.RemoveProject(p.ID); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestPickApproveAndStartAgreeAboutARemovedProjectsRecords(t *testing.T) {
	home := t.TempDir()
	w := workspace.Open(home)
	removedProject(t, w, `{"root_id":"root","active_node_id":"root","nodes":{`+rootNode+`,`+
		`"na":{"id":"na","parent_id":"root","type":"agent_link","title":"x","status":"idle","paused":true,"tmux_session":"lit"},`+
		`"nb":{"id":"nb","parent_id":"root","type":"agent_link","title":"x","status":"idle","tmux_session":"lit-2"},`+
		`"nc":{"id":"nc","parent_id":"root","type":"agent_link","title":"x","status":"idle","ended_by_you":true,"tmux_session":"lit-3"},`+
		`"nd":{"id":"nd","parent_id":"root","type":"agent_link","title":"lit-5","status":"idle","paused":true},`+
		`"ne":{"id":"ne","parent_id":"root","type":"agent_link","title":"x","status":"idle","paused":true,"tmux_session":"lit-6"}}}`)
	removedProject(t, w, `{"root_id":"root","active_node_id":"root","nodes":{`+rootNode+`,`+
		`"na":{"id":"na","parent_id":"root","type":"agent_link","title":"x","status":"idle","paused":true,"tmux_session":"lit-6"}}}`)
	removedProject(t, w, `{"nodes":{"na":{"type":"agent_link","status":"idle","paused":true,"tmux_session":"lit-7","title":7}}}`)
	book, sure := tracking.SavedNames(home)
	if !sure {
		t.Fatal("the start could not read the session files")
	}
	none := func(string) (bool, error) { return false, nil }
	for name, want := range map[string]bool{"lit": true, "lit-2": true, "lit-3": false, "lit-4": false, "lit-5": false, "lit-6": true, "lit-7": true} {
		taken, err := w.NameTaken(name, time.Now(), "", none)
		if err != nil {
			t.Fatal(err)
		}
		start := !book.Free(name, tracking.NameHolder{})
		if taken != start || taken != want {
			t.Errorf("%s: the pick and y say taken %v, the start says taken %v; want %v", name, taken, start, want)
		}
	}
}

func TestARemovedProjectsUnreadableSessionIsSkippedAndLogged(t *testing.T) {
	home := t.TempDir()
	w := workspace.Open(home)
	removedProject(t, w, `{"root_id":"root","active_node_id":"root","nodes":{`+rootNode+`,`+
		`"na":{"id":"na","parent_id":"root","type":"agent_link","title":"x","status":"idle","paused":true,"tmux_session":"lit"}}}`)
	broken := removedProject(t, w, "{broken")
	none := func(string) (bool, error) { return false, nil }
	for name, want := range map[string]bool{"lit": true, "lit-2": false} {
		for range 2 {
			taken, err := w.NameTaken(name, time.Now(), "", none)
			if err != nil || taken != want {
				t.Errorf("NameTaken(%s) = %v, %v; want %v, nil", name, taken, err, want)
			}
		}
	}
	logs, _ := filepath.Glob(filepath.Join(home, "log", "*.md"))
	var text string
	for _, l := range logs {
		data, err := os.ReadFile(l)
		if err != nil {
			t.Fatal(err)
		}
		text += string(data)
	}
	if n := strings.Count(text, w.SessionPath(broken)); n != 1 {
		t.Errorf("the daily log names the skipped file %d times, want once:\n%s", n, text)
	}
}

func TestAListedProjectsUnreadableSessionStillStopsThePick(t *testing.T) {
	w := workspace.Open(t.TempDir())
	p, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saveSession(t, w, p.ID, "{broken")
	_, err = w.NameTaken("lit", time.Now(), "", func(string) (bool, error) { return false, nil })
	var unreadable *workspace.TreeUnreadableError
	if !errors.As(err, &unreadable) {
		t.Errorf("a listed project's unreadable session: err = %v, want a TreeUnreadableError", err)
	}
}
