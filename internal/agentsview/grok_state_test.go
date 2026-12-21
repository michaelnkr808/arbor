package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
)

func grokRealScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "grok", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRealGrokScreensGiveTheirRowsState(t *testing.T) {
	for name, want := range map[string]CodexState{
		"idle-empty":            CodexIdle,
		"idle-empty-80x24":      CodexIdle,
		"idle-draft":            CodexIdle,
		"pasted-fourteen-lines": CodexIdle,
		"slash-menu":            CodexIdle,
		"box-not-focused":       CodexIdle,
		"trust-question":        CodexNeedsYou,
		"working-shell-command": CodexWorking,
		"turn-waiting":          CodexWorking,
		"turn-thinking":         CodexWorking,
		"turn-finished":         CodexIdle,
		"turn-wrapup-answer":    CodexIdle,
	} {
		state, model := GrokScreen(grokRealScreen(t, name))
		if state != want {
			t.Errorf("%s: %q, want %q", name, state, want)
		}
		if want == CodexIdle && model != "Grok 4.7" {
			t.Errorf("%s: model %q", name, model)
		}
	}
	if state, _ := GrokScreen(""); state != CodexStarting {
		t.Errorf("an empty screen reads %q", state)
	}
	if asks := GrokAsks(grokRealScreen(t, "trust-question")); asks != "Do you trust the contents of this directory?" {
		t.Errorf("asks %q", asks)
	}
}

func TestAGrokTurnReadsWorkingOnItsRow(t *testing.T) {
	idle := grokRealScreen(t, "idle-empty")
	at := strings.LastIndex(idle, "  ╭")
	working := idle[:at] + "  ⸬ Reading files · 12s                                         [stop]\n" + idle[at:]
	if state, _ := GrokScreen(working); state != CodexWorking {
		t.Fatalf("working screen reads %q", state)
	}
}

func TestAGrokRowShowsWhatItsScreenShowsAndCounts(t *testing.T) {
	m, _, _, _ := newState(t)
	if screenReaderOf("grok") == nil || !ReadsScreenStates("grok") {
		t.Fatal("Grok Build's screen is not read")
	}
	gk := CodexPane{Name: "gk", Runtime: "grok", PaneID: "%7", Created: time.Now()}
	for state, want := range map[CodexState]string{CodexIdle: string(CodexIdle), CodexWorking: string(CodexWorking), CodexNeedsYou: string(CodexNeedsYou), CodexStarting: OpenCodeRunning} {
		gk.State = state
		if row := m.basicRow(gk); row.State != want {
			t.Errorf("%q: row %q, want %q", state, row.State, want)
		}
	}
	gk.State = CodexNeedsYou
	if row := m.basicRow(gk); !row.Warn || row.Rank != RankNeedsYou {
		t.Errorf("asking row: warn %v rank %v", row.Warn, row.Rank)
	}
	gk.State = CodexWorking
	m.agents.BasicPanes = []CodexPane{gk}
	if snap := m.codexSeen(); len(snap) != 1 {
		t.Errorf("the Grok Build pane is not in the events: %v", snap)
	}
}

func TestAMessageForAWorkingGrokAgentIsHeldAndKeepsItsLines(t *testing.T) {
	if !heldByProcess("grok") || !keepsLines("grok") {
		t.Fatal("a Grok Build message is not tied to its run or loses its lines")
	}
	m, _, _, _ := newState(t)
	m.agents.BasicPanes = []CodexPane{{Name: "gk", Runtime: "grok", PaneID: "%7", State: CodexWorking, Created: time.Now()}}
	row := Row{TmuxName: "gk"}
	row.Runtime = "grok"
	if !m.heldWorking(row) {
		t.Error("a working Grok Build agent is not seen working for its held message")
	}
}

func TestAGoneGrokPaneSaysFinishedAndNamesGrokBuildInTheHookInput(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.BasicPanes = []CodexPane{{Name: "gk", Runtime: "grok", PaneID: "%8", State: CodexWorking, Created: time.Now()}}
	m.queueAgentEvents(common.AgentSet{}, false)
	m.agents.BasicPanes = nil
	evs := m.queueAgentEvents(common.AgentSet{}, true)
	if len(evs) != 1 || evs[0].Kind != common.EventEnded || evs[0].Text != "gk finished" || evs[0].Key != "grok:gk" {
		t.Fatalf("events %+v", evs)
	}
	if a, _ := m.hookAgents()(evs[0]); a.Program != "grok" || a.Name != "gk" || a.State != ListFinished {
		t.Errorf("hook agent %+v", a)
	}
}
