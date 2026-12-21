package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func badgeOf(id, nick string) ProgramBadge {
	k := programs.ByID(id)
	return ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter, Name: k.Name, Nick: nick}
}

func markedRow(name, state string, b ProgramBadge) OneRow {
	return OneRow{Kind: OneAgent, Letter: "a", Name: name, State: state, Class: OneIdle, Program: b}
}

func plainRow(r OneRow, width int) string {
	return strings.TrimRight(ansi.Strip(renderOneRow(r, width)), " ")
}

func TestARowShowsItsProgramMarkAndModelNickname(t *testing.T) {
	SetProgramLetters(false)
	for _, c := range []struct {
		row  OneRow
		want string
	}{
		{markedRow("planner", "idle", badgeOf(programs.IDClaudeCode, "opus")), " a ○ planner ✻ opus                  idle"},
		{markedRow("reviewer", "idle", badgeOf(programs.IDCodex, "codex")), " a ○ reviewer ⬡ codex                idle"},
		{markedRow("scout", "idle", badgeOf(programs.IDAntigravity, "pro")), " a ○ scout ✦ pro                     idle"},
		{markedRow("builder", "idle", badgeOf(programs.IDGrok, "")), " a ○ builder ✕                       idle"},
		{markedRow("oc", "idle", badgeOf(programs.IDOpenCode, "")), " a ○ oc ▢                            idle"},
		{markedRow("nobody", "idle", ProgramBadge{}), " a ○ nobody                          idle"},
	} {
		if got := plainRow(c.row, 42); got != c.want {
			t.Errorf("\n got %q\nwant %q", got, c.want)
		}
	}
}

func TestANarrowRowDropsTheNicknameFirstThenCutsTheNameThenDropsTheMark(t *testing.T) {
	SetProgramLetters(false)
	r := markedRow("encoder-sweep", "idle", badgeOf(programs.IDClaudeCode, "sonnet"))
	for _, c := range []struct {
		width int
		want  string
	}{
		{40, " a ○ encoder-sweep ✻ sonnet        idle"},
		{34, " a ○ encoder-sweep ✻ sonnet  idle"},
		{32, " a ○ encoder-sweep ✻       idle"},
		{26, " a ○ encoder-sweep ✻ idle"},
		{21, " a ○ enco…eep ✻ idle"},
		{18, " a ○ enc…eep idle"},
	} {
		got := plainRow(r, c.width)
		if got != c.want {
			t.Errorf("width %d:\n got %q\nwant %q", c.width, got, c.want)
		}
		if w := ansi.StringWidth(ansi.Strip(renderOneRow(r, c.width))); w != c.width {
			t.Errorf("width %d: the row is %d wide", c.width, w)
		}
	}
}

func TestTheLettersSettingDrawsOneLetterPerProgram(t *testing.T) {
	SetProgramLetters(true)
	t.Cleanup(func() { SetProgramLetters(false) })
	want := map[string]string{programs.IDClaudeCode: "C", programs.IDCodex: "X", programs.IDAntigravity: "A", programs.IDGrok: "G", programs.IDOpenCode: "O"}
	for id, letter := range want {
		got := plainRow(markedRow("agent", "idle", badgeOf(id, "opus")), 42)
		if !strings.Contains(got, "agent "+letter+" opus ") {
			t.Errorf("%s: %q has no %q", id, got, letter)
		}
	}
	if got := plainRow(markedRow("agent", "idle", ProgramBadge{}), 42); strings.Contains(got, "agent C") {
		t.Errorf("a row with no program shows a letter: %q", got)
	}
}

func TestTheMarkSitsAfterTheLeadAndHeldMarks(t *testing.T) {
	SetProgramLetters(false)
	r := markedRow("boss", "idle", badgeOf(programs.IDClaudeCode, "opus"))
	r.Lead, r.Held = true, true
	if got := plainRow(r, 42); !strings.Contains(got, "boss ◆ ✎ ✻ opus") {
		t.Errorf("%q", got)
	}
}

func TestProgramColoursWorkInBothLooks(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(ArborPalette) })
	ApplyTheme(ArborPalette)
	claude, agy := ProgramColour(programs.IDClaudeCode), ProgramColour(programs.IDAntigravity)
	if claude != "#d97757" || agy != "#6c9ef8" {
		t.Errorf("Arbor's look: %q %q", claude, agy)
	}
	if c := ProgramColour(programs.IDCodex); c != "#c4c9d4" || c == ThemeText {
		t.Errorf("Codex's grey-white: %q", c)
	}
	if ProgramColour(programs.IDGrok) != ThemeText || ProgramColour(programs.IDOpenCode) != ThemeText || ProgramColour("") != ThemeText {
		t.Error("a program drawn plain is not in the text colour")
	}
	ApplyTheme(NoBackgroundPalette)
	if c := ProgramColour(programs.IDClaudeCode); c != "166" {
		t.Errorf("the terminal's look without a background: %q", c)
	}
	if c := ProgramColour(programs.IDAntigravity); c != "4" {
		t.Errorf("the terminal's look without a background: %q", c)
	}
	if c := ProgramColour(programs.IDCodex); c != "250" {
		t.Errorf("the terminal's look without a background: %q", c)
	}
	for _, conf := range []map[string]string{
		{"background": "#fbf1c7", "foreground": "#3c3836"},
		{"background": "#101010", "foreground": "#e8e8e8"},
	} {
		ApplyTheme(KittyPalette(conf))
		bg, _ := parseHex(string(ThemeBG))
		sel, _ := parseHex(string(ThemeSelected))
		for _, id := range []string{programs.IDClaudeCode, programs.IDAntigravity, programs.IDCodex} {
			c, ok := parseHex(string(ProgramColour(id)))
			if !ok {
				t.Fatalf("%s on %s: %q is not a colour", id, conf["background"], ProgramColour(id))
			}
			if contrast(c, bg) < minDimContrast || contrast(c, sel) < minDimContrast {
				t.Errorf("%s on %s: %q is too faint to read", id, conf["background"], ProgramColour(id))
			}
		}
	}
}

func TestAFaintRowDrawsItsMarkDim(t *testing.T) {
	SetProgramLetters(false)
	ApplyTheme(ArborPalette)
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	claudeFG := "38;2;217;119;87"
	r := markedRow("far", "idle", badgeOf(programs.IDClaudeCode, ""))
	if got := renderOneRow(r, 42); !strings.Contains(got, claudeFG) {
		t.Errorf("a row's mark is not in Claude's colour: %q", got)
	}
	r.Faint = true
	if got := renderOneRow(r, 42); strings.Contains(got, claudeFG) || !strings.Contains(ansi.Strip(got), "far ✻") {
		t.Errorf("a faint row's mark is not dim: %q", got)
	}
}

func TestTheLegendNamesEveryProgram(t *testing.T) {
	SetProgramLetters(false)
	var badges []ProgramBadge
	for _, k := range programs.All() {
		badges = append(badges, badgeOf(k.ID, ""))
	}
	got := ansi.Strip(ProgramLegend(badges))
	if got != "✻ Claude Code  ⬡ Codex  ▢ OpenCode  ✕ Grok Build  ✦ Antigravity  ❖ Muse Code" {
		t.Errorf("%q", got)
	}
	SetProgramLetters(true)
	t.Cleanup(func() { SetProgramLetters(false) })
	if got := ansi.Strip(ProgramLegend(badges)); got != "C Claude Code  X Codex  O OpenCode  G Grok Build  A Antigravity  M Muse Code" {
		t.Errorf("%q", got)
	}
}

func TestTheHelpPageShowsTheLegendLine(t *testing.T) {
	SetProgramLetters(false)
	v := HelpView{Title: "the one screen", Keys: []HelpKey{{Keys: "c", Does: "start"}}, Legend: ProgramLegend([]ProgramBadge{badgeOf(programs.IDClaudeCode, "")})}
	out := ansi.Strip(RenderHelp(v, 80, 24))
	if !strings.Contains(out, "✻ Claude Code") {
		t.Errorf("no legend:\n%s", out)
	}
	v.Legend = ""
	if strings.Contains(ansi.Strip(RenderHelp(v, 80, 24)), "✻") {
		t.Error("a help page with no legend shows one")
	}
}

func TestTheDetailShowsTheFullModel(t *testing.T) {
	out := ansi.Strip(strings.Join(RenderOneDetail(OneDetail{Name: "planner", Model: "claude-opus-5-5"}, 60, 10), "\n"))
	if !strings.Contains(out, "Model: claude-opus-5-5") {
		t.Errorf("%s", out)
	}
}
