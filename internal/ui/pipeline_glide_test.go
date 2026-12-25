package ui

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

var glideSizes = [][2]int{{170, 50}, {120, 34}, {80, 24}, {60, 20}}

func glideLights(i int) []pipeline.Light {
	at := float64(i%97) / 97
	return []pipeline.Light{
		{Kind: pipeline.LightWork, Route: []string{"k-lead", "k-tester"}, At: at},
		{Kind: pipeline.LightWork, Route: []string{"k-lead", "k-web"}, At: float64((i+30)%97) / 97},
		{Kind: pipeline.LightPass, Route: []string{"k-tester", "k-lead", "k-web"}, At: at},
		{Kind: pipeline.LightNeed, Route: []string{"k-web", pipeline.YouID}, At: at},
	}
}

func pathCells(t *testing.T, l pipeline.Light, width, height int) int {
	t.Helper()
	v := litView([]pipeline.Light{l}, 0)
	v.Page = &LightPage{}
	RenderTeam(v, width, height)
	if len(v.Page.places) != 1 {
		t.Fatalf("%d lights on the page, want 1", len(v.Page.places))
	}
	return v.Page.places[0].cells
}

func TestALightMovesWithinACell(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	for _, kind := range []string{"work", "pass", "need"} {
		l := lightKinds[kind][0]
		n := float64(pathCells(t, l, 170, 50))
		seen := map[string]bool{}
		for i := range 8 {
			l.At = (float64(int(n/2)) + float64(i)/8) / n
			seen[strings.Join(RenderTeam(litView([]pipeline.Light{l}, 0), 170, 50), "\n")] = true
		}
		if len(seen) < 7 {
			t.Errorf("%s: %d pictures while the light crosses one cell, want 7 or more", kind, len(seen))
		}
	}
}

func TestWithoutShadesALightStepsFromCellToCell(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for _, look := range []struct {
		palette string
		profile termenv.Profile
	}{{"terminal", termenv.TrueColor}, {"terminal", termenv.ANSI256}, {"arbor", termenv.ANSI}, {"arbor", termenv.Ascii}} {
		ApplyTheme(lightPalettes[look.palette])
		lightColours(t, look.profile)
		if LightsGlide() {
			t.Errorf("%v: lights glide without shades", look)
		}
		l := lightKinds["pass"][0]
		n := float64(pathCells(t, l, 170, 50))
		seen := map[string]bool{}
		for i := range 8 {
			l.At = (float64(int(n/2)) + (float64(i)+0.5)/8) / n
			seen[strings.Join(RenderTeam(litView([]pipeline.Light{l}, 0), 170, 50), "\n")] = true
		}
		if len(seen) != 1 {
			t.Errorf("%v: %d pictures within one cell, want 1", look, len(seen))
		}
	}
}

func TestAMovedLightDrawsThePageAsAFullDrawDoes(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for name, p := range lightPalettes {
		ApplyTheme(p)
		for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
			lightColours(t, profile)
			for _, sz := range glideSizes {
				page := &LightPage{}
				v := litView(glideLights(0), 0)
				v.Page = page
				rows := RenderTeam(v, sz[0], sz[1])
				for i := 1; i < 120; i += 7 {
					lights, fade := glideLights(i), float64(i%5)/4
					if i%3 == 0 {
						lights = lights[:i%4]
					}
					moved, _ := page.Move(lights, fade)
					for row, line := range moved {
						rows[row] = line
					}
					if want := RenderTeam(litView(lights, fade), sz[0], sz[1]); !reflect.DeepEqual(rows, want) {
						t.Fatalf("%s %v %v, step %d: a moved light draws another page", name, profile, sz, i)
					}
				}
			}
		}
	}
}

func TestALightThatDidNotMoveDrawsNothing(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	for _, sz := range glideSizes {
		page := &LightPage{}
		v := litView(glideLights(10), 0.5)
		v.Page = page
		RenderTeam(v, sz[0], sz[1])
		if rows, lit := page.Move(glideLights(10), 0.5); len(rows) != 0 || !lit {
			t.Errorf("%v: %d rows drawn, lit %v", sz, len(rows), lit)
		}
	}
}

func TestInkIsWhatTheStyleRenders(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for name, p := range lightPalettes {
		ApplyTheme(p)
		for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
			lightColours(t, profile)
			c := newFlowCanvas(1, 1)
			for cls := fcText; cls <= fcHead; cls++ {
				for _, look := range []paint{{}, {on: true, color: ThemeWorking}, {on: true, bold: true, color: ThemeNeeds}} {
					for _, text := range []string{"─", "  two  words ", "│ ▶"} {
						if got, want := c.ink(look, cls, text), look.style(cls).Render(text); got != want {
							t.Errorf("%s %v class %d %q: %q, want %q", name, profile, cls, text, got, want)
						}
					}
				}
			}
		}
	}
}

type cellTerm struct {
	cells    [][]styledCell
	row, col int
	style    look
	left     string
	closed   bool
}

func newCellTerm(w, h int) *cellTerm {
	f := &cellTerm{cells: make([][]styledCell, h)}
	for i := range f.cells {
		f.cells[i] = make([]styledCell, w)
	}
	return f
}

func (f *cellTerm) erase(row, from int) {
	for c := from; c < len(f.cells[row]); c++ {
		f.cells[row][c] = styledCell{text: " ", wide: 1}
	}
}

func (f *cellTerm) Write(b []byte) (int, error) {
	s := f.left + string(b)
	f.left = ""
	for s != "" && !f.closed {
		switch s[0] {
		case '\r':
			f.col, s = 0, s[1:]
			continue
		case '\n':
			f.row, s = min(f.row+1, len(f.cells)-1), s[1:]
			continue
		case 0x1b:
			seq, final, ok := csi(s)
			if !ok {
				f.left = s
				return len(b), nil
			}
			s = s[len(seq):]
			switch {
			case final == 'm':
				f.style = f.style.with(seq)
			case final == 'H':
				row, col, _ := strings.Cut(seq[2:len(seq)-1], ";")
				r, _ := strconv.Atoi(row)
				c, _ := strconv.Atoi(col)
				f.row, f.col = min(max(r, 1), len(f.cells))-1, max(c, 1)-1
			case final == 'K':
				from := f.col
				if seq == "\x1b[2K" {
					from = 0
				}
				f.erase(f.row, from)
			case final == 'J':
				first := f.row
				if seq == "\x1b[2J" {
					first = 0
				}
				for r := first; r < len(f.cells); r++ {
					f.erase(r, 0)
				}
			case seq == "\x1b[?1049l":
				f.closed = true
			}
			continue
		}
		seq, wide, n, _ := ansi.DecodeSequence(s, ansi.NormalState, nil)
		if f.col < len(f.cells[f.row]) {
			f.cells[f.row][f.col] = styledCell{text: seq, style: f.style, wide: wide}
			f.col += wide
		}
		s = s[n:]
	}
	return len(b), nil
}

func frameBytes(was, now []string) []byte {
	var b strings.Builder
	b.WriteString("\x1b[H")
	if was == nil {
		b.WriteString("\r")
	}
	for i, l := range now {
		if i < len(was) && was[i] == l {
			if i < len(now)-1 {
				b.WriteString("\n")
			}
			continue
		}
		b.WriteString(l)
		if i < len(now)-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString(ansi.CursorPosition(0, len(now)))
	return []byte(b.String())
}

func TestOnlyTheChangedCellsAreWrittenAndTheScreenIsTheSame(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for name, p := range lightPalettes {
		ApplyTheme(p)
		for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
			lightColours(t, profile)
			for _, sz := range glideSizes {
				plain, small := newCellTerm(sz[0], sz[1]), newCellTerm(sz[0], sz[1])
				var rows screenRows
				var last []string
				full, sent := 0, 0
				for i := range 60 {
					v := litView(glideLights(i), float64(i%5)/4)
					if i%20 == 10 {
						v.Selected = "k-web"
					}
					frame := strings.Split(ThemeBase(strings.Join(RenderTeam(v, sz[0], sz[1]), "\n"), sz[0]), "\n")
					if i == 40 {
						last = nil
					}
					b := frameBytes(last, frame)
					last = frame
					out := rows.shrink(b)
					if i%20 > 11 {
						full, sent = full+len(b), sent+len(out)
					}
					_, _ = plain.Write(b)
					_, _ = small.Write(out)
					if !reflect.DeepEqual(plain.cells, small.cells) {
						t.Fatalf("%s %v %v, frame %d: another screen", name, profile, sz, i)
					}
				}
				if profile == termenv.TrueColor && name == "arbor" && sent*3 > full {
					t.Errorf("%v: %d bytes sent of %d", sz, sent, full)
				}
			}
		}
	}
}

func TestAfterAnotherWriteTheNextFrameIsWrittenWhole(t *testing.T) {
	a, b := []string{"\x1b[31mone\x1b[0m"}, []string{"\x1b[32mone\x1b[0m"}
	next := frameBytes(a, b)
	for _, between := range []string{"\x1b[2J", "\x1b[?1049h", "hello"} {
		var rows screenRows
		rows.shrink(frameBytes(nil, a))
		rows.shrink([]byte(between))
		if got := rows.shrink(next); string(got) != string(next) {
			t.Errorf("after %q: %q", between, got)
		}
	}
	var rows screenRows
	rows.shrink(frameBytes(nil, a))
	if got := rows.shrink(frameBytes(nil, b)); string(got) != string(frameBytes(nil, b)) {
		t.Errorf("a repaint is not written whole: %q", got)
	}
}

func TestALogoSentBetweenFramesForgetsNothing(t *testing.T) {
	logo := "\x1b_Ga=T;AAAA\x1b\\"
	inTmux := "\x1bPtmux;" + strings.ReplaceAll(logo, "\x1b", "\x1b\x1b") + "\x1b\\"
	for _, sent := range []string{logo, inTmux, inTmux + inTmux} {
		if changesScreen([]byte(sent)) {
			t.Errorf("%q changes the screen", sent)
		}
		if !changesScreen([]byte(sent + "x")) {
			t.Errorf("%q and a letter does not change the screen", sent)
		}
	}
}

func TestARowWithCharactersOfUnsureWidthIsWrittenWhole(t *testing.T) {
	joined := func(runes ...rune) string { return string(runes) + " x" }
	for _, text := range []string{joined(0x26a0, 0xfe0f), joined(0x1f469, 0x200d, 0x1f4bb), joined('e', 0x301)} {
		if _, ok := recolour("\x1b[31m"+text+"\x1b[0m", "\x1b[32m"+text+"\x1b[0m", 1); ok {
			t.Errorf("%q is patched", text)
		}
	}
	if got, ok := recolour("ab\x1b[31mcd\x1b[0m", "ab\x1b[32mcd\x1b[0m", 4); !ok || got != "\x1b[4;3H\x1b[0;32mcd\x1b[0m" {
		t.Errorf("the changed cells: %q, %v", got, ok)
	}
}

type frameModel struct {
	frames []string
	at     int
	last   *string
}

type nextFrame struct{}

func nextFrameSoon() tea.Cmd {
	return tea.Tick(20*time.Millisecond, func(time.Time) tea.Msg { return nextFrame{} })
}

func (m frameModel) Init() tea.Cmd { return nextFrameSoon() }

func (m frameModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(nextFrame); ok {
		if m.at++; m.at == len(m.frames)-1 {
			return m, tea.Quit
		}
		return m, nextFrameSoon()
	}
	return m, nil
}

func (m frameModel) View() string {
	*m.last = m.frames[m.at]
	return *m.last
}

func TestTheRealRendererLeavesTheRightScreen(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	const w, h = 170, 50
	var frames []string
	for i := range 40 {
		frames = append(frames, ThemeBase(strings.Join(RenderTeam(litView(glideLights(i), float64(i%5)/4), w, h), "\n"), w))
	}
	r, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	screen := newCellTerm(w, h)
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(screen, r)
		done <- err
	}()
	var last string
	in, stop := io.Pipe()
	prog := tea.NewProgram(frameModel{frames: frames, last: &last}, tea.WithAltScreen(), tea.WithInput(in), tea.WithOutput(NewLockedOutput(wr)), tea.WithoutSignalHandler())
	if _, err := prog.Run(); err != nil {
		t.Fatal(err)
	}
	stop.Close()
	wr.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := newCellTerm(w, h)
	_, _ = want.Write(frameBytes(nil, strings.Split(last, "\n")))
	if !reflect.DeepEqual(screen.cells[:h-1], want.cells[:h-1]) {
		t.Error("the terminal shows another page than the last one drawn")
	}
}

func crowdView(agents int) TeamView {
	f := teamBusyFacts(teamNow)
	for _, m := range f.Members {
		if m.Agent.Key != "k-tester" {
			continue
		}
		for i := range agents {
			m.Agent.Key, m.Agent.Name = fmt.Sprintf("k-busy%d", i), fmt.Sprintf("busy%d", i)
			m.Agent.State = pipeline.StateWorking
			f.Members = append(f.Members, m)
			f.Specialists = append(f.Specialists, m.Agent.Name)
		}
		break
	}
	return TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: teamStatus(teamNow)}
}

func BenchmarkALightFrame(b *testing.B) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(was)
	for _, agents := range []int{3, 20, 60} {
		for _, how := range []string{"whole", "moved"} {
			b.Run(fmt.Sprintf("%d/%s", agents, how), func(b *testing.B) {
				v := crowdView(agents)
				v.Page = &LightPage{}
				mo := pipeline.WatchFrom(v.Team.Project.ID, teamNow)
				rows := RenderTeam(v, 170, 200)
				var term screenRows
				sent, i := 0, 0
				b.ReportAllocs()
				for b.Loop() {
					i++
					v.Lights = mo.Lights(v.Team, teamNow.Add(time.Duration(i)*50*time.Millisecond))
					before := append([]string(nil), rows...)
					if how == "whole" {
						rows = RenderTeam(v, 170, 200)
						sent += len(frameBytes(before, rows))
						continue
					}
					moved, _ := v.Page.Move(v.Lights, 0)
					for r, l := range moved {
						rows[r] = l
					}
					sent += len(term.shrink(frameBytes(before, rows)))
				}
				if len(v.Page.places) < agents {
					b.Fatalf("%d lights for %d agents", len(v.Page.places), agents)
				}
				b.ReportMetric(float64(sent)/float64(i), "bytes/frame")
			})
		}
	}
}
