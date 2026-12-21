package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func marksRow(key, name, state, runtime, model string) agentsview.Row {
	r := agentsview.Row{Key: key, TmuxName: name, ShownModel: model}
	r.AgentRow = ui.AgentRow{Name: name, State: state, Runtime: runtime}
	return r
}

func TestEachProgramsRowGetsItsMarkAndNickname(t *testing.T) {
	claude := marksRow(programs.ClaudeKey("s1"), "planner", "idle", "claude", "claude-opus-5-5")
	claude.Session = &claudecode.Session{ID: "s1"}
	recordOC := agentsview.Row{Key: "node:p:n1", NodeID: "n1", RecordRuntime: "opencode"}
	recordOC.AgentRow = ui.AgentRow{Name: "solo", State: "paused", Mark: "opencode"}
	recordZZ := agentsview.Row{Key: "node:p:n2", NodeID: "n2", RecordRuntime: "zzz"}
	recordZZ.AgentRow = ui.AgentRow{Name: "odd", State: "paused", Mark: "zzz · unknown program"}
	recordClaude := agentsview.Row{Key: "node:p:n3", NodeID: "n3"}
	recordClaude.AgentRow = ui.AgentRow{Name: "rested", State: "paused"}
	worker := marksRow("worker:w1", "helper", "working", "", "claude-opus-5-5")
	worker.Worker = true
	remote := marksRow("remote:far:codex:x", "far", "idle", "codex", "")
	remote.Remote = &agentsview.RemoteRef{Machine: "far", ID: programs.CodexKey("x")}
	for _, c := range []struct {
		name       string
		row        agentsview.Row
		id, nick   string
		recordWord string
	}{
		{"claude", claude, programs.IDClaudeCode, "opus", ""},
		{"codex", marksRow(programs.CodexKey("rev"), "rev", "idle", "codex", "gpt-5.1-codex-max"), programs.IDCodex, "gpt-5.…", ""},
		{"antigravity", marksRow(programs.ByID(programs.IDAntigravity).RowKey("ag"), "ag", "idle", "agy", "Gemini 3 Pro (High)"), programs.IDAntigravity, "pro", ""},
		{"grok", marksRow(programs.ByID(programs.IDGrok).RowKey("gb"), "gb", agentsview.OpenCodeRunning, "grok", ""), programs.IDGrok, "", ""},
		{"opencode", marksRow(programs.ByID(programs.IDOpenCode).RowKey("oc"), "oc", agentsview.OpenCodeRunning, "opencode", "anthropic/claude-sonnet-4-5"), programs.IDOpenCode, "sonnet", ""},
		{"opencode record", recordOC, programs.IDOpenCode, "", ""},
		{"claude record", recordClaude, programs.IDClaudeCode, "", ""},
		{"unknown record", recordZZ, "", "", "zzz · unknown program"},
		{"worker", worker, "", "", ""},
		{"another machine's codex", remote, programs.IDCodex, "", ""},
		{"a worktree row", marksRow("worktree:/x", "worker worktree: b", "1 changed file", "", ""), "", "", ""},
	} {
		b := oneProgramOf(c.row)
		if b.ID != c.id || b.Nick != c.nick {
			t.Errorf("%s: badge %+v, want id %q nick %q", c.name, b, c.id, c.nick)
		}
		if c.id != "" && (b.Mark != programs.ByID(c.id).Mark || b.Letter != programs.ByID(c.id).Letter) {
			t.Errorf("%s: badge %+v does not carry the program's mark and letter", c.name, b)
		}
		if got := recordMarkOf(c.row); got != c.recordWord {
			t.Errorf("%s: faint word %q, want %q", c.name, got, c.recordWord)
		}
	}
}

func TestThreeRowsAsTheyAreDrawn(t *testing.T) {
	ui.SetProgramLetters(false)
	claude := marksRow(programs.ClaudeKey("s1"), "lab-a-planning", "idle", "claude", "claude-opus-5-5")
	claude.Session = &claudecode.Session{ID: "s1"}
	codex := marksRow(programs.CodexKey("reviewer"), "reviewer", "working", "codex", "gpt-6-luna")
	agy := marksRow(programs.ByID(programs.IDAntigravity).RowKey("scout"), "scout", "idle", "agy", "Gemini 4 Hydrogen")
	var rows []ui.OneRow
	for i, r := range []agentsview.Row{claude, codex, agy} {
		word, class := oneStateOf(r)
		rows = append(rows, ui.OneRow{Kind: ui.OneAgent, Letter: string(rune('A' + i)), Name: r.Name, State: word, Class: class, Program: oneProgramOf(r)})
	}
	lines := ui.RenderOneList(ui.OneList{Rows: rows, Width: 44, Height: 3})
	want := []string{
		" A ○ lab-a-planning ✻ opus             idle",
		" B ● reviewer ⬡ luna                   work",
		" C ○ scout ✦ hydrogen                  idle",
	}
	for i, l := range lines {
		if got := strings.TrimRight(ansi.Strip(l), " "); got != want[i] {
			t.Errorf("row %d:\n got %q\nwant %q", i, got, want[i])
		}
	}
}

func TestTheProgramMarksSettingSwitchesToLetters(t *testing.T) {
	sc := oneScene(t, 160, 45)
	t.Cleanup(func() { ui.SetProgramLetters(false) })
	b := ui.ProgramBadge{Mark: "✻", Letter: "C"}
	sc.m.keys.Settings.ProgramMarks = keys.ProgramMarksLetters
	sc.m.themeSync()
	if b.Sign() != "C" {
		t.Errorf("letters: %q", b.Sign())
	}
	sc.m.keys.Settings.ProgramMarks = ""
	sc.m.themeSync()
	if b.Sign() != "✻" {
		t.Errorf("symbols: %q", b.Sign())
	}
}

func TestTheOneScreensHelpHasTheLegend(t *testing.T) {
	sc := oneScene(t, 160, 45)
	ui.SetProgramLetters(false)
	got := ansi.Strip(sc.m.helpFor().Legend)
	for _, k := range programs.All() {
		if !strings.Contains(got, k.Mark+" "+k.Name) {
			t.Errorf("the legend %q has no %s", got, k.Name)
		}
	}
}
