package agentsview

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// The case "busy agent not recognised" of docs/reference/agent-tracking.md: an agent Arbor started, with both
// of its marks, that runs a background task got no record from recognition by
// marks. Recognition refused a card that was busy at every poll (it waited for
// one idle poll first), and it counted a background claude of the same
// conversation as a second process. Identity never depends on what the agent
// is doing: both are Arbor's own.
func TestAnAgentWithABackgroundTaskIsRecognisedByItsMarks(t *testing.T) {
	t.Run("busy at every poll", func(t *testing.T) {
		r := newPollRig(t)
		r.specialist(t, func(a *pollAgent) { a.status = "busy" })
		for i := 0; i < 3; i++ {
			r.poll(t)
		}
		if row := r.rowOf(t, "term-r"); row.Outside != nil {
			t.Fatalf("an agent busy at every poll stays outside: %+v", row.Outside)
		}
	})
	t.Run("a background claude in its conversation", func(t *testing.T) {
		r := newPollRig(t)
		a := r.specialist(t, nil)
		// The background claude -p of the task: a live card of another kind in
		// the same conversation, never listed as an agent of its own.
		const bg = 4250
		start := "Fri Nov 13 04:22:00 2026"
		r.procs.starts[bg] = start
		text := `{"pid":` + strconv.Itoa(bg) + `,"sessionId":"` + a.sid + `","cwd":"` + a.cwd + `","procStart":"` + start + `","kind":"bg","status":"busy"}`
		if err := os.WriteFile(filepath.Join(r.cards, strconv.Itoa(bg)+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			r.poll(t)
		}
		if row := r.rowOf(t, "term-r"); row.Outside != nil {
			t.Fatalf("a background claude in its conversation keeps it outside: %+v", row.Outside)
		}
	})
}
