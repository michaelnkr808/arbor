package usagehook

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestStatusLineSavesTheModelTheMomentItChanges(t *testing.T) {
	home := t.TempDir()
	ws := workspace.Open(home)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	says := func(id, more string, after time.Duration) {
		t.Helper()
		run(t, home, `{"session_id":"sess-1","model":{"id":"`+id+`"}`+more+`}`, now.Add(after))
	}
	is := func(model string, since time.Duration) {
		t.Helper()
		if got, at := ws.ContextModel("sess-1"); got != model || !at.Equal(now.Add(since)) {
			t.Errorf("%q since %v, want %q since %v", got, at, model, now.Add(since))
		}
	}
	says("claude-fable-5-2", "", 0)
	is("claude-fable-5-2", 0)
	if got, _ := ws.ContextFigures(); len(got) != 0 {
		t.Errorf("a model alone reads as a context figure: %+v", got)
	}
	says("claude-fable-5-2", `,"context_window":{"used_percentage":40}`, time.Second)
	says("claude-opus-5-6", `,"context_window":{"used_percentage":41}`, 3*time.Second)
	is("claude-opus-5-6", 3*time.Second)
	says("claude-opus-5-6", `,"context_window":{"used_percentage":50}`, time.Minute)
	is("claude-opus-5-6", 3*time.Second)
	if got, _ := ws.ContextFigures(); got["sess-1"].Used != 0.5 {
		t.Errorf("figure %+v", got["sess-1"])
	}
	says("claude-opus-5-6[1m]", "", time.Minute+time.Second)
	is("claude-opus-5-6", 3*time.Second)
	says("claude-sonnet-5-6[1m]", "", time.Minute+2*time.Second)
	is("claude-sonnet-5-6", time.Minute+2*time.Second)
	says("claude-opus-5-6", "", time.Minute+3*time.Second)
	is("claude-opus-5-6", time.Minute+3*time.Second)
	says("two words", "", 2*time.Minute)
	is("claude-opus-5-6", time.Minute+3*time.Second)
	if got, _ := ws.ContextModel("sess-2"); got != "" {
		t.Errorf("another conversation has %q", got)
	}
}
