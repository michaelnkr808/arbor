package inboxview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// An autopilot run is a flag once it has ended, with the reason; never while
// it runs.
func TestAutopilotFlagOnlyOnceItStopped(t *testing.T) {
	st := autopilot.State{Run: "r1", Phase: autopilot.PhaseOn, Project: "web", ProjectID: "p1", Target: autopilot.Target{Name: "lead", Session: "lead"}}
	if _, ok := AutopilotFlag(st); ok {
		t.Error("a running autopilot is a flag")
	}
	st.Phase, st.Ended, st.EndWhy, st.Pause = autopilot.PhaseEnded, t0, "the weekly usage hard stop", true
	f, ok := AutopilotFlag(st)
	if !ok || f.Title != "autopilot · lead" || f.Line != "paused: the weekly usage hard stop" || f.Session != "lead" || f.Key != "autopilot:r1:"+stamp(t0) {
		t.Errorf("flag %+v (ok %v)", f, ok)
	}
}

// ReadFlags reads the Codex answers and the autopilot file under the home, and
// only reads. A queue.json an older Arbor left in a project's folder is not
// read: its tasks are no flags and its damage is no note.
func TestReadFlagsReadsTheHomeAndIgnoresAnOldQueueFile(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(ws.Home(), "projects", p.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"next_id":2,"on":true,"tasks":[{"id":1,"title":"fix it","state":"failed","reason":"the check failed"}]}`
	for _, text := range []string{old, "{ this is not json"} {
		if err := os.WriteFile(filepath.Join(dir, "queue.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		items, note := ReadFlags(ws)
		if len(items) != 0 || note != "" {
			t.Errorf("an old queue file %q: %+v %q", text, items, note)
		}
		if got, err := os.ReadFile(filepath.Join(dir, "queue.json")); err != nil || string(got) != text {
			t.Errorf("the old queue file was changed: %q, %v", got, err)
		}
	}
}
