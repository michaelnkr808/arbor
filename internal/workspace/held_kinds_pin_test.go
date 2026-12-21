package workspace

import (
	"testing"
	"time"
)

// Pin for the programs-table step: a held message names its program, and only
// Claude Code ("claude") and Codex ("codex", with its pane's process) are
// messages Arbor writes; any other word is left out as malformed. The reply
// step (when other programs can be typed into) has to change this rule.
func TestPinHeldProgramWords(t *testing.T) {
	now := time.Now().UTC()
	for word, want := range map[string]bool{"claude": true, "codex": true, "": false, "opencode": true, "zzz": false} {
		m := heldOne("p1", "ag", "x", now)
		m.Program = word
		if word == "codex" || word == "opencode" {
			m.Process = "123:456"
		}
		if got := heldWellFormed(HeldKey("p1", "ag"), m); got != want {
			t.Errorf("program %q: well formed %v, want %v", word, got, want)
		}
	}
	m := heldOne("p1", "ag", "x", now)
	m.Program = "codex" // a Codex message with no process is not one Arbor writes
	if heldWellFormed(HeldKey("p1", "ag"), m) {
		t.Error("a Codex message with no process was taken")
	}
}
