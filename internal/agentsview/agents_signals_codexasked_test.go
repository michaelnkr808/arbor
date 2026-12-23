package agentsview

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAnIdleCodexAgentThatAskedSaysSoUntilSomethingIsSaid(t *testing.T) {
	question := `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Shall I go on?"}]}}`
	reply := `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"yes"}]}}`
	for name, c := range map[string]struct {
		lines string
		asked bool
	}{"a question": {question, true}, "a question already answered": {question + "\n" + reply, false}} {
		home, dir := t.TempDir(), t.TempDir()
		t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
		start := time.Now().Add(-time.Hour)
		meta := `{"type":"session_meta","payload":{"id":"own","cwd":"` + dir + `","originator":"codex-tui","source":"cli","timestamp":"` + start.Add(time.Minute).UTC().Format(time.RFC3339Nano) + `"}}`
		day := start.UTC().Format("2006/01/02")
		putFile(t, filepath.Join(home, ".codex", "sessions", filepath.FromSlash(day), "rollout-"+start.UTC().Format("2006-01-02T15-04-05")+"-own.jsonl"), meta+"\n"+c.lines+"\n")
		m, _, _, _ := newState(t)
		panes := []CodexPane{{Name: "cx", State: CodexIdle, Path: dir, PaneID: "%1", Created: start}}
		m.agents.CodexPanes = panes
		m.agents.Tokens, _ = readFiles(&tokens.Cache{}, tokenTargets(home, codexHome(home), nil, nil, panes))
		row := m.codexRow(panes[0])
		if row.Asked != c.asked || (row.State == "asked?") != c.asked {
			t.Errorf("%s: row %q asked %v", name, row.State, row.Asked)
		}
		if got := len(m.nextUpRows()) == 1; got != c.asked {
			t.Errorf("%s: W stops there %v", name, got)
		}
	}
}
