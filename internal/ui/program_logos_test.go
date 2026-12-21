package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func withTestLogos(t *testing.T, on bool) {
	t.Helper()
	logoMu.Lock()
	was := logoFiles
	logoFiles = map[string][]byte{}
	logoMu.Unlock()
	for _, id := range logoOrder {
		AddProgramLogo(id, bytes.Repeat([]byte(id), 900))
	}
	SetProgramLetters(false)
	SetProgramLogos(on)
	t.Cleanup(func() {
		SetProgramLogos(false)
		logoMu.Lock()
		logoFiles = was
		logoMu.Unlock()
	})
}

func hasGraphics(s string) bool {
	return strings.Contains(s, "\x1b_G") || strings.Contains(s, "\x1bPtmux") || strings.ContainsRune(s, logoPlaceholder) || strings.ContainsFunc(s, isLogoToken)
}

func placeholders(s string) int { return strings.Count(s, string(logoPlaceholder)) }

func stateColumn(line, state string) int {
	plain := strings.TrimRight(ansi.Strip(line), " ")
	if !strings.HasSuffix(plain, " "+state) {
		return -1
	}
	return ansi.StringWidth(plain)
}

func TestLogosAreOnlyDrawnWhenTurnedOn(t *testing.T) {
	withTestLogos(t, false)
	for _, id := range logoOrder {
		b := badgeOf(id, "opus")
		if b.Sign() != programs.ByID(id).Mark {
			t.Errorf("%s: with logos off the sign is %q", id, b.Sign())
		}
		if ProgramLogo(id) != "" {
			t.Errorf("%s: a logo while they are off", id)
		}
	}
	frame := renderOneRow(markedRow("planner", "idle", badgeOf(programs.IDClaudeCode, "opus")), 42) + "\n" + ProgramLegend([]ProgramBadge{badgeOf(programs.IDCodex, "")})
	if got := DrawLogos(frame); got != frame || hasGraphics(got) {
		t.Errorf("with logos off the frame changed or carries graphics: %q", got)
	}
	SetProgramLogos(true)
	if b := badgeOf(programs.IDClaudeCode, ""); b.Sign() == b.Mark {
		t.Error("logos on, but the sign is still the mark")
	}
	SetProgramLetters(true)
	t.Cleanup(func() { SetProgramLetters(false) })
	if b := badgeOf(programs.IDClaudeCode, ""); b.Sign() != "C" {
		t.Errorf("letters win over logos: %q", b.Sign())
	}
}

func TestNoLogoWithoutTheFiles(t *testing.T) {
	logoMu.Lock()
	was := logoFiles
	logoFiles = map[string][]byte{}
	logoMu.Unlock()
	t.Cleanup(func() {
		SetProgramLogos(false)
		logoMu.Lock()
		logoFiles = was
		logoMu.Unlock()
	})
	SetLogosReady(true)
	t.Cleanup(func() { SetLogosReady(false) })
	SetProgramLogos(true)
	if ProgramLogosOn() || LogosReady() || HasProgramLogos() {
		t.Error("a build without logo files turned logos on")
	}
	if b := badgeOf(programs.IDClaudeCode, ""); b.Sign() != "✻" {
		t.Errorf("%q", b.Sign())
	}
	if len(LogoTransmit(true)) != 0 {
		t.Error("something to send without logo files")
	}
}

func TestALogoRowKeepsItsWidthAndItsStateColumnAtEveryWidth(t *testing.T) {
	withTestLogos(t, false)
	ApplyTheme(ArborPalette)
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	for _, id := range logoOrder {
		for _, r := range []OneRow{
			markedRow("encoder-sweep", "idle", badgeOf(id, "sonnet")),
			markedRow("p", "idle", badgeOf(id, "")),
			func() OneRow {
				r := markedRow("boss-of-the-whole-project", "working", badgeOf(id, "opus"))
				r.Lead, r.Held = true, true
				return r
			}(),
		} {
			for width := 12; width <= 80; width++ {
				SetProgramLogos(false)
				marks := renderOneRow(r, width)
				SetProgramLogos(true)
				logos := renderOneRow(r, width)
				drawn := DrawLogos(logos)
				for name, line := range map[string]string{"laid out": logos, "drawn": drawn} {
					if w := ansi.StringWidth(line); w != width {
						t.Errorf("%s %q width %d: the %s row is %d wide", id, r.Name, width, name, w)
					}
				}
				if a, b := stateColumn(marks, r.State), stateColumn(drawn, r.State); a != b {
					t.Errorf("%s %q width %d: the state word ends at %d with marks, %d with logos", id, r.Name, width, a, b)
				}
				if n := placeholders(drawn); n != 0 && n != 2 {
					t.Errorf("%s %q width %d: %d logo cells", id, r.Name, width, n)
				}
				if strings.ContainsFunc(drawn, isLogoToken) {
					t.Errorf("%s width %d: a token left after drawing", id, width)
				}
				if strings.Contains(ansi.Strip(marks), programs.ByID(id).Mark) != (placeholders(drawn) == 2) {
					t.Errorf("%s %q width %d: the logo shows where the mark would not, or not where it would:\n%q\n%q", id, r.Name, width, ansi.Strip(marks), ansi.Strip(drawn))
				}
			}
		}
	}
}

func TestTheNameIsCutForTheLogosTwoCells(t *testing.T) {
	withTestLogos(t, true)
	r := markedRow("encoder-sweep", "idle", badgeOf(programs.IDClaudeCode, "sonnet"))
	for _, c := range []struct {
		width int
		want  string
	}{
		{40, " a ○ encoder-sweep @@ sonnet       idle"},
		{27, " a ○ encoder-sweep @@ idle"},
		{22, " a ○ enco…eep @@ idle"},
		{18, " a ○ enc…eep idle"},
	} {
		left := string(logoTokenBase + 2)
		right := string(logoTokenBase + 3)
		got := strings.TrimRight(strings.NewReplacer(left, "@", right, "@").Replace(ansi.Strip(renderOneRow(r, c.width))), " ")
		if got != c.want {
			t.Errorf("width %d:\n got %q\nwant %q", c.width, got, c.want)
		}
	}
}

func TestSearchResultLogosLineUp(t *testing.T) {
	withTestLogos(t, true)
	ApplyTheme(ArborPalette)
	rows := []SearchRow{
		{Project: "garden", Agent: "planner", When: "now", Who: "you", Text: "x", Program: badgeOf(programs.IDCodex, "")},
		{Project: "a-much-longer-project-name", Agent: "a-reviewer-with-a-long-name", When: "3 hours ago", Who: "agent", Text: "x", Program: badgeOf(programs.IDMuse, "")},
	}
	for _, w := range []int{80, 60, 44, 30, 12} {
		col := -1
		for _, r := range rows {
			line := DrawLogos(searchRowLines(r, w, false)[0])
			if ansi.StringWidth(line) != w {
				t.Errorf("width %d: line is %d wide", w, ansi.StringWidth(line))
			}
			plain := ansi.Strip(line)
			at := strings.IndexRune(plain, logoPlaceholder)
			if at < 0 {
				t.Errorf("width %d: no logo in %q", w, plain)
				continue
			}
			at = ansi.StringWidth(plain[:at])
			if col >= 0 && at != col {
				t.Errorf("width %d: the logo moves from column %d to %d", w, col, at)
			}
			col = at
		}
	}
}

func TestLegendPipelineDetailAndHelpDrawLogos(t *testing.T) {
	withTestLogos(t, true)
	var badges []ProgramBadge
	for _, k := range programs.All() {
		badges = append(badges, badgeOf(k.ID, ""))
	}
	legend := DrawLogos(ProgramLegend(badges))
	if n := placeholders(legend); n != 2*len(logoOrder) {
		t.Errorf("the legend has %d logo cells: %q", n, ansi.Strip(legend))
	}
	if !strings.Contains(ansi.Strip(legend), " Claude Code") || strings.Contains(ansi.Strip(legend), "✻") {
		t.Errorf("legend %q", ansi.Strip(legend))
	}
	name := pipeAgentName(pipeline.Agent{Name: "planner", Program: programs.IDClaudeCode, Model: "claude-opus-5-5"})
	if ansi.StringWidth(name) != len("planner xx opus") || placeholders(DrawLogos(name)) != 2 {
		t.Errorf("pipeline name %q", name)
	}
	detail := strings.Join(RenderOneDetail(OneDetail{Name: "planner", Model: "claude-opus-5-5", Program: programs.IDCodex}, 40, 6), "\n")
	drawn := DrawLogos(detail)
	if placeholders(drawn) != 2 || !strings.Contains(ansi.Strip(drawn), " planner") {
		t.Errorf("detail %q", ansi.Strip(drawn))
	}
	for _, l := range strings.Split(drawn, "\n") {
		if ansi.StringWidth(l) != 40 {
			t.Errorf("a detail line is %d wide: %q", ansi.StringWidth(l), ansi.Strip(l))
		}
	}
	SetProgramLogos(false)
	if hasGraphics(strings.Join(RenderOneDetail(OneDetail{Name: "planner", Program: programs.IDCodex}, 40, 6), "\n")) {
		t.Error("the detail draws a logo while logos are off")
	}
}

func TestDrawLogosPutsTheColoursBack(t *testing.T) {
	withTestLogos(t, true)
	tok := ProgramLogo(programs.IDAntigravity)
	in := "\x1b[1m\x1b[38;2;1;2;3ma" + tok + "b\x1b[0m"
	got := DrawLogos(in)
	want := "\x1b[1m\x1b[38;2;1;2;3ma" + logoCells(logoIndex(programs.IDAntigravity)) + "\x1b[39m\x1b[1m\x1b[38;2;1;2;3mb\x1b[0m"
	if got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	if !strings.Contains(got, "\x1b[38;2;162;177;3m") {
		t.Errorf("the image number is not the colour: %q", got)
	}
	half := "x" + string([]rune(tok)[0]) + "y" + string([]rune(tok)[1]) + "z"
	if got := DrawLogos(half); got != "x y z" {
		t.Errorf("a cut logo: %q", got)
	}
}

func TestTheLogosAreSentWholeAndWrappedForTmux(t *testing.T) {
	withTestLogos(t, true)
	plain := string(LogoTransmit(false))
	if strings.Contains(plain, "\x1bPtmux") || strings.Count(plain, "a=T,U=1,f=100,") != len(logoOrder) {
		t.Errorf("outside tmux: %d pictures", strings.Count(plain, "a=T,U=1,f=100,"))
	}
	for _, part := range strings.Split(plain, "\x1b\\")[:1] {
		if !strings.HasPrefix(part, "\x1b_Ga=T,U=1,f=100,i=") || !strings.Contains(part, ",c=2,r=1,q=2,m=1;") {
			t.Errorf("first piece %q", part[:min(60, len(part))])
		}
	}
	for _, piece := range strings.Split(plain, "\x1b_G")[1:] {
		if body := piece[strings.Index(piece, ";")+1 : strings.Index(piece, "\x1b\\")]; len(body) > logoChunk {
			t.Errorf("a piece of %d bytes", len(body))
		}
	}
	wrapped := string(LogoTransmit(true))
	pieces := strings.Count(plain, "\x1b_G")
	if strings.Count(wrapped, "\x1bPtmux;\x1b\x1b_G") != pieces {
		t.Errorf("not every piece is passed through tmux")
	}
	if strings.Count(wrapped, "\x1bPtmux;") != pieces {
		t.Errorf("tmux wrappers %d, pieces %d", strings.Count(wrapped, "\x1bPtmux;"), pieces)
	}
}
