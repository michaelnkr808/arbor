package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func trueWordRows(k programs.Kind) []machines.Row {
	row := func(id, name, state string, edit func(*machines.Row)) machines.Row {
		r := machines.Row{ID: k.RowKey(id), Project: "far", Runtime: k.Runtime, Name: name, State: state}
		if edit != nil {
			edit(&r)
		}
		return r
	}
	return []machines.Row{
		{ID: "head:p1", Project: "far", Heading: true, Header: true, Name: "far", ShortName: "far", Fold: "▼"},
		row("q", "hushed", "quiet 23m", func(r *machines.Row) { r.Warn = true }),
		row("a", "curious", "asked?", func(r *machines.Row) { r.Asked = true }),
		row("w", "busy", "working", nil),
		row("d", "complete", "done", nil),
		row("e", "cut-off", "ended without finishing", nil),
	}
}

func trueWordLines(m *Model) map[string]ui.OneRow {
	got := map[string]ui.OneRow{}
	for _, l := range m.oneLines() {
		if l.row.Kind == ui.OneAgent {
			got[l.row.Name] = l.row
		}
	}
	return got
}

func frameLineWith(m *Model, name string) string {
	for _, line := range strings.Split(m.View(), "\n") {
		if plain := ansi.Strip(line); strings.Contains(plain, name) {
			if parts := strings.Split(plain, "│"); len(parts) > 2 {
				return parts[1]
			}
			return plain
		}
	}
	return ""
}

func TestTheListSaysTheTrueStateForEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			sc := newKeyScene(t)
			m := sc.m
			goView(m, common.ViewAgents)
			m.agents.Inner().OtherOpen = true
			withStatuses(m, connectedTo("studio", trueWordRows(k)...))
			m.Update(windowSize(160, 60))
			got := trueWordLines(m)
			for name, want := range map[string]string{"hushed": "quiet 23m", "curious": "asked?", "busy": "work", "complete": "done", "cut-off": "ended"} {
				if got[name].State != want {
					t.Errorf("%s says %q, want %q", name, got[name].State, want)
				}
				if got[name].Class == ui.OneNeedsYou {
					t.Errorf("%s is drawn as needing you", name)
				}
				if line := frameLineWith(m, name); !strings.Contains(line, want) {
					t.Errorf("the drawn line of %s lacks %q: %q", name, want, line)
				}
			}
			for _, l := range m.oneLines() {
				if l.pinned && strings.HasPrefix(l.key, "remote:") {
					t.Errorf("something is pinned as needing you: %+v", l.row)
				}
			}
		})
	}
}

func TestALocalQuietRowSaysHowLongInTheWarningColour(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	goView(d.m, common.ViewAgents)
	d.m.Update(windowSize(120, 40))
	warn, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(ui.ThemeNeeds).Render("x"), "m")
	warn = strings.TrimPrefix(warn, "\x1b[")
	for _, line := range strings.Split(d.m.View(), "\n") {
		if before, _, found := strings.Cut(line, "quiet 20m"); found {
			if at := strings.LastIndex(before, "\x1b["); at < 0 || !strings.Contains(before[at:], warn) {
				t.Errorf("the word is not in the warning colour: %q", line)
			}
			return
		}
	}
	t.Fatalf("no row says quiet 20m:\n%s", ansi.Strip(d.m.View()))
}

func TestALocalAskedRowSaysAsked(t *testing.T) {
	d := newQuietDesk(t)
	d.working("idle", "working")
	d.pollAndSend(t)
	in := d.m.agents.Inner()
	if in.Tokens == nil {
		in.Tokens = map[string]tokens.Figure{}
	}
	for _, r := range d.m.agents.AgentRows() {
		if r.Name == "arbor-live-one" {
			in.Tokens[r.Key] = tokens.Figure{Tokens: 1000, Asked: true}
		}
	}
	goView(d.m, common.ViewAgents)
	d.m.Update(windowSize(120, 40))
	got := trueWordLines(d.m)["arbor-live-one"]
	if got.State != "asked?" || got.Class == ui.OneNeedsYou {
		t.Errorf("the asking row: %q, class %d", got.State, got.Class)
	}
}

func TestTheLongerWordMovesNothingAndIsNeverDropped(t *testing.T) {
	const name = "a-name-much-too-long-for-the-list-to-hold-at-any-narrow-width"
	for _, width := range []int{60, 80, 120} {
		sc := newKeyScene(t)
		m := sc.m
		goView(m, common.ViewAgents)
		m.agents.Inner().OtherOpen = true
		draw := func(short, state string) string {
			withStatuses(m, connectedTo("studio", machines.Row{ID: "codex:x", Project: "far", Runtime: "codex", Name: short, State: state, Warn: state != "working"}))
			m.Update(windowSize(width, 40))
			return frameLineWith(m, short[:2])
		}
		work, quiet := draw("tiny", "working"), draw("tiny", "quiet 1h05m")
		if !strings.Contains(quiet, "quiet 1h05m") {
			t.Fatalf("width %d: %q", width, quiet)
		}
		head := func(line string) string { return line[:strings.Index(line, "tiny")+len("tiny")] }
		if head(work) != head(quiet) || ansi.StringWidth(work) != ansi.StringWidth(quiet) {
			t.Errorf("width %d: the row moved:\n%q\n%q", width, work, quiet)
		}
		if long := draw(name, "quiet 1h05m"); !strings.Contains(long, "quiet") || !strings.Contains(long, "…") {
			t.Errorf("width %d: the name is not what gave way: %q", width, long)
		}
	}
}

func TestADeadHelperSaysEndedAndAFinishedOneSaysDone(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	goView(m, common.ViewAgents)
	m.agents.Inner().Crews = map[string]crew.Lead{"ag000001": {Workers: []crew.Worker{
		{ID: "w1", Description: "cut off", AgentType: "general-purpose", Finished: true, Unfinished: true, SpawnDepth: 1},
		{ID: "w2", Description: "complete", AgentType: "general-purpose", Finished: true, SpawnDepth: 1},
	}}}
	m.Update(windowSize(160, 50))
	for _, key := range []string{"workers:claude:ag000001", "finished:claude:ag000001"} {
		if m.agents.PointAgentsAt(key); cursorKeyOf(m) == key {
			press(m, "enter")
		}
	}
	got := trueWordLines(m)
	for name, want := range map[string]string{"cut off": "ended", "complete": "done"} {
		row, found := got[name]
		if !found {
			t.Fatalf("no row for %q:\n%s", name, ansi.Strip(m.View()))
		}
		if row.State != want || row.Class == ui.OneNeedsYou {
			t.Errorf("%s: %q, class %d, want %q", name, row.State, row.Class, want)
		}
	}
	for _, l := range m.oneLines() {
		if l.row.Kind == ui.OneNote && l.row.Name == "2 ended · none need you" {
			t.Errorf("the line over the helpers that are over reads %q", l.row.Name)
		}
	}
}

func cursorKeyOf(m *Model) string {
	row, _ := m.agents.CursorRow()
	return row.Key
}
