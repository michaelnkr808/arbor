package ui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const da1 = "\x1b[?62;22c"

func TestParseTermRepliesGoodAnswers(t *testing.T) {
	in := "\x1b]10;rgb:dddd/cccc/bbbb\x1b\\" + // ST end, four digits each
		"\x1b]11;rgb:20/1c/18\x07" + // BEL end, two digits each
		da1
	tc, done, typed, cut := ParseTermReplies([]byte(in))
	if !done || len(typed) != 0 || cut != "" {
		t.Fatalf("done = %v, typed = %q, cut = %q", done, typed, cut)
	}
	if tc != (TermColours{FG: "#ddccbb", BG: "#201c18"}) {
		t.Errorf("colours = %+v", tc)
	}
	// The other ways terminals write a colour.
	for in, want := range map[string]string{"rgba:ffff/0000/0000/ffff": "#ff0000", "rgb:8/f/0": "#88ff00", "#c89666": "#c89666", "#00000000ffff": "#0000ff"} {
		tc, _, _, _ := ParseTermReplies([]byte("\x1b]11;" + in + "\x1b\\"))
		if tc.BG != want {
			t.Errorf("%s gave %q, want %s", in, tc.BG, want)
		}
	}
}

func TestParseTermRepliesPartialAnswers(t *testing.T) {
	// Only the background, then DA1: a tmux that knows no text colour.
	tc, done, typed, _ := ParseTermReplies([]byte("\x1b]11;rgb:ffff/ffff/ffff\x1b\\" + da1))
	if !done || tc.BG != "#ffffff" || tc.FG != "" || len(typed) != 0 {
		t.Errorf("bg only: %+v done=%v typed=%q", tc, done, typed)
	}
	// Cut off in the middle of an answer (the time ran out): what came whole
	// is kept, the start of the cut one is reported as cut, never as keys.
	tc, done, typed, cut := ParseTermReplies([]byte("\x1b]10;rgb:1111/2222/3333\x1b\\\x1b]11;rgb:44"))
	if done || tc.FG != "#112233" || tc.BG != "" || len(typed) != 0 || cut != "\x1b]11;rgb:44" {
		t.Errorf("cut off: %+v done=%v typed=%q cut=%q", tc, done, typed, cut)
	}
	// Cut off inside the DA1 answer.
	if _, done, typed, cut := ParseTermReplies([]byte("\x1b[?62;2")); done || len(typed) != 0 || cut != "\x1b[?62;2" {
		t.Errorf("cut-off DA1: done=%v typed=%q cut=%q", done, typed, cut)
	}
	// A lone Esc at the end may start an answer while DA1 has not come; after
	// DA1 it is a key.
	if _, _, typed, cut := ParseTermReplies([]byte("j\x1b")); string(typed) != "j" || cut != "\x1b" {
		t.Errorf("lone Esc before DA1: typed=%q cut=%q", typed, cut)
	}
	if _, _, typed, cut := ParseTermReplies([]byte(da1 + "\x1b")); string(typed) != "\x1b" || cut != "" {
		t.Errorf("lone Esc after DA1: typed=%q cut=%q", typed, cut)
	}
}

func TestParseTermRepliesGarbage(t *testing.T) {
	in := "\x1b]11;rgb:zz/00/00\x1b\\" + // not hex
		"\x1b]10;rgb:12345/0/0\x1b\\" + // five digits
		"\x1b]10;cmy:1/2/3\x1b\\" + // a colour space nobody asked for
		"\x1b]4;1;rgb:ff/ff/ff\x1b\\" + // a numbered colour: not asked, not used
		"\x1b]52;c;aGVsbG8=\x1b\\" + // an answer to some other question
		"\x1b]11\x1b\\" + // no value at all
		da1
	tc, done, typed, cut := ParseTermReplies([]byte(in))
	if tc != (TermColours{}) || !done || len(typed) != 0 || cut != "" {
		t.Errorf("garbage gave %+v done=%v typed=%q cut=%q", tc, done, typed, cut)
	}
}

func TestParseTermRepliesNoAnswer(t *testing.T) {
	if tc, done, typed, cut := ParseTermReplies(nil); tc != (TermColours{}) || done || typed != nil || cut != "" {
		t.Errorf("nothing: %+v %v %q %q", tc, done, typed, cut)
	}
	// DA1 alone: the terminal (or an old tmux) does not answer colour questions.
	if tc, done, _, _ := ParseTermReplies([]byte(da1)); tc != (TermColours{}) || !done {
		t.Errorf("DA1 only: %+v %v", tc, done)
	}
}

// Keys typed while Arbor listens come out in order, whatever they sit between.
func TestParseTermRepliesKeepsTypedKeys(t *testing.T) {
	in := "j\x1b]11;rgb:00/00/00\x1b\\\x1b[Aé\x1b" + da1 + "k\x1b"
	tc, done, typed, _ := ParseTermReplies([]byte(in))
	if !done || tc.BG != "#000000" {
		t.Fatalf("%+v done=%v", tc, done)
	}
	if string(typed) != "j\x1b[Aé\x1bk\x1b" {
		t.Errorf("typed = %q", typed)
	}
}

func TestTypedKeysAreTheKeysBubbleteaWouldMake(t *testing.T) {
	got := TypedKeys([]byte("jK \r\t\x7f\x03\x1b[A\x1bOB\x1b[5~\x1b[Z\x1bxé\x1b[99~\xff\x1b"))
	want := []string{"j", "K", " ", "enter", "tab", "backspace", "ctrl+c", "up", "down", "pgup", "shift+tab", "alt+x", "é", "esc"}
	if len(got) != len(want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	for i, m := range got {
		if s := m.(tea.KeyMsg).String(); s != want[i] {
			t.Errorf("key %d = %q, want %q", i, s, want[i])
		}
	}
}

// truecolor draws the test in true colour and restores the palette after.
func truecolor(t *testing.T) {
	t.Helper()
	old, saved := lipgloss.ColorProfile(), CurrentPalette()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old); ApplyTheme(saved) })
}

// readableEverywhere checks every text colour of p against its background and
// the selected row, as KittyPalette promises.
func readableEverywhere(t *testing.T, p Palette) {
	t.Helper()
	bg, _ := parseHex(string(p.BG))
	sel, _ := parseHex(string(p.Selected))
	for name, c := range map[string]lipgloss.Color{"Text": p.Text, "Dim": p.Dim, "Accent": p.Accent, "Needs": p.Needs, "Working": p.Working, "Done": p.Done, "Killed": p.Killed} {
		x, ok := parseHex(string(c))
		if !ok {
			t.Errorf("%s = %q is not a colour", name, c)
			continue
		}
		floor := minDimContrast
		if name == "Text" {
			floor = minTextContrast
		}
		if r := contrast(x, bg); r < floor-0.01 {
			t.Errorf("%s %s on the background %s: %.2f:1, want %.1f", name, c, p.BG, r, floor)
		}
		if r := contrast(x, sel); r < floor-0.01 {
			t.Errorf("%s %s on the selected row %s: %.2f:1, want %.1f", name, c, p.Selected, r, floor)
		}
	}
}

func TestTerminalPaletteOnADarkBackground(t *testing.T) {
	p := TerminalPalette(TermColours{FG: "#ddccbb", BG: "#201c18"})
	if p.BG != "#201c18" || p.Text != "#ddccbb" {
		t.Fatalf("BG %s Text %s, want the terminal's own", p.BG, p.Text)
	}
	// The quiet slots sit between the background and the text: a little
	// lighter than the background, never as light as the text.
	bg, fg := rgb{0x20, 0x1c, 0x18}, rgb{0xdd, 0xcc, 0xbb}
	for name, c := range map[string]lipgloss.Color{"Border": p.Border, "Selected": p.Selected} {
		x, _ := parseHex(string(c))
		if !(x.luminance() > bg.luminance() && x.luminance() < fg.luminance()) {
			t.Errorf("%s %s is not between the background and the text", name, c)
		}
	}
	readableEverywhere(t, p)
}

func TestTerminalPaletteOnALightBackground(t *testing.T) {
	// Light: Arbor's own accents, darkened to stay readable on it.
	p := TerminalPalette(TermColours{FG: "#3c3836", BG: "#fbf1c7"})
	if p.BG != "#fbf1c7" {
		t.Fatalf("BG = %s", p.BG)
	}
	readableEverywhere(t, p)
	sel, _ := parseHex(string(p.Selected))
	if bg, _ := parseHex("#fbf1c7"); sel.luminance() >= bg.luminance() {
		t.Errorf("the selected row %s should be a little darker than the light background", p.Selected)
	}
	// Pure white with soft grey text.
	readableEverywhere(t, TerminalPalette(TermColours{FG: "#4d4d4c", BG: "#ffffff"}))
	// A light background with no text colour said: dark text is assumed.
	p = TerminalPalette(TermColours{BG: "#f5f5f5"})
	if x, _ := parseHex(string(p.Text)); x.luminance() > 0.1 {
		t.Errorf("text %s on a light background should be dark", p.Text)
	}
	readableEverywhere(t, p)
}

// No answer (or no background in it): no background is painted anywhere, and
// the text keeps readable colours of the terminal's own.
func TestNoAnswerPaintsNoBackground(t *testing.T) {
	truecolor(t)
	for _, tc := range []TermColours{{}, {FG: "#ffffff"}} {
		if p := TerminalPalette(tc); p != NoBackgroundPalette {
			t.Fatalf("%+v gave %+v", tc, p)
		}
	}
	ApplyTheme(NoBackgroundPalette)
	drawn := ThemeBox([]string{ThemeRow("agent one", 20, true), ThemeRow("agent two", 20, false)}, 20, "arbor · 1 project", false) +
		ThemeHint(30, Hints("Esc back", "j/k move")) +
		ThemeBase(DimStyle.Render("dim")+" plain", 20) +
		PaintPane("pane", 10, 2) + ThemeOn(ThemeNeeds).Render("needs you")
	if bg := backgroundSGR(drawn); bg != "" {
		t.Errorf("a background was painted (%q): %q", bg, drawn)
	}
	if backgroundSGR("\x1b[38;2;40;41;42;48;5;1mx") == "" || backgroundSGR("\x1b[38;5;44mx\x1b[0m") != "" {
		t.Error("backgroundSGR does not tell a background from a foreground")
	}
	// The selected row has no colour of its own, so it is drawn in reverse
	// video from end to end (also after every reset inside it); the others not.
	sel, plain := ThemeRow("agent one", 20, true), ThemeRow("agent two", 20, false)
	if !strings.HasPrefix(sel, "\x1b[7m") || strings.Count(sel, "\x1b[0m\x1b[7m") < 1 {
		t.Errorf("selected row not in reverse video: %q", sel)
	}
	if strings.Contains(plain, "\x1b[7m") {
		t.Errorf("a row that is not selected is reversed: %q", plain)
	}
	if bg := backgroundSGR(sel); bg != "" {
		t.Errorf("the selected row paints a background (%q)", bg)
	}
	// With a selected colour (any answered palette) there is no reverse video.
	ApplyTheme(TerminalPalette(TermColours{FG: "#3c3836", BG: "#fbf1c7"}))
	if r := ThemeRow("agent one", 20, true); strings.Contains(r, "\x1b[7m") {
		t.Errorf("reverse video with a selected colour: %q", r)
	}
	for _, sgr := range []string{"\x1b[33m", "\x1b[38;5;244m", "\x1b[91m"} { // accent, dim, needs
		if !strings.Contains(drawn, sgr) {
			t.Errorf("%q is not drawn with the terminal's numbered colours (%q missing)", drawn, sgr)
		}
	}
}

func TestTmuxColour(t *testing.T) {
	for in, want := range map[lipgloss.Color]string{"#aa5500": "#aa5500", "8": "colour8", "244": "colour244", "": "default"} {
		if got := TmuxColour(in); got != want {
			t.Errorf("TmuxColour(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeTerm answers the question like a terminal: after delay, the given
// bytes, possibly in pieces. It records what was written to it.
type fakeTerm struct {
	wrote  bytes.Buffer
	pieces []string
	delay  time.Duration
}

func (f *fakeTerm) Write(b []byte) (int, error) { return f.wrote.Write(b) }

func (f *fakeTerm) read(wait time.Duration) ([]byte, error) {
	if len(f.pieces) == 0 {
		time.Sleep(wait)
		return nil, nil
	}
	if f.delay > wait {
		time.Sleep(wait)
		return nil, nil
	}
	time.Sleep(f.delay)
	p := f.pieces[0]
	f.pieces = f.pieces[1:]
	return []byte(p), nil
}

func TestAskOverStopsAtTheDA1Answer(t *testing.T) {
	f := &fakeTerm{pieces: []string{"q\x1b]11;rgb:20/1c/", "18\x1b\\" + da1, "late"}}
	start := time.Now()
	a := askOver(f, f.read, 2*time.Second)
	if time.Since(start) > time.Second {
		t.Errorf("waited %v after the DA1 answer", time.Since(start))
	}
	if !a.Asked || !a.Finished || a.Colours.BG != "#201c18" || string(a.Typed) != "q" {
		t.Errorf("answer = %+v typed %q", a, a.Typed)
	}
	if string(f.wrote.Bytes()) != "\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b[c" {
		t.Errorf("asked %q: want text and background, then DA1, and nothing else", f.wrote.Bytes())
	}
	if len(f.pieces) != 1 {
		t.Error("read on past the DA1 answer: a key typed after it would be taken from the program")
	}
}

func TestAskOverGivesUpAfterTheTimeout(t *testing.T) {
	f := &fakeTerm{}
	start := time.Now()
	a := askOver(f, f.read, 80*time.Millisecond)
	if d := time.Since(start); d < 80*time.Millisecond || d > time.Second {
		t.Errorf("gave up after %v, want about 80ms", d)
	}
	if !a.Asked || a.Finished || a.Colours != (TermColours{}) {
		t.Errorf("answer = %+v", a)
	}
	// A slow terminal: its answer comes after the timeout and is not waited for.
	f = &fakeTerm{pieces: []string{"\x1b]11;rgb:00/00/00\x1b\\" + da1}, delay: time.Second}
	if a := askOver(f, f.read, 50*time.Millisecond); a.Finished || a.Colours.BG != "" {
		t.Errorf("slow answer = %+v", a)
	}
	// The time runs out in the middle of an answer: Arbor reads on briefly so
	// its rest does not come later as keys.
	f = &fakeTerm{pieces: []string{"\x1b]10;rgb:dd/cc/bb\x1b\\\x1b]11;rgb:20", "/1c/18\x1b\\" + da1}, delay: 30 * time.Millisecond}
	if a := askOver(f, f.read, 40*time.Millisecond); !a.Finished || a.Colours.BG != "#201c18" || a.Cut != "" {
		t.Errorf("an answer cut by the deadline was not read to its end: %+v", a)
	}
	// A failing read ends the wait at once.
	failing := func(time.Duration) ([]byte, error) { return nil, errors.New("gone") }
	if a := askOver(io.Discard, failing, time.Hour); !a.Asked || a.Finished {
		t.Errorf("failing read = %+v", a)
	}
}

// Not a terminal (a pipe, as for report, tests or a redirect), or a terminal
// that would print the question: nothing is written at all.
func TestAskTerminalWritesNothingWithoutATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, term := range []string{"xterm-256color", "dumb", "linux", ""} {
		if a := AskTerminal(r, w, term, 50*time.Millisecond); a.Asked {
			t.Errorf("asked on a pipe with TERM=%q", term)
		}
	}
	w.Close()
	if got, _ := io.ReadAll(r); len(got) != 0 {
		t.Errorf("wrote %q to a pipe", got)
	}
}

// backgroundSGR returns the first SGR sequence in s that sets a background
// colour (40-47, 48;..., 100-107), "" when none does.
func backgroundSGR(s string) string {
	for _, m := range sgrPattern.FindAllStringSubmatch(s, -1) {
		ps := strings.Split(m[1], ";")
		for i := 0; i < len(ps); i++ {
			n, _ := strconv.Atoi(ps[i])
			switch {
			case n == 38: // a foreground colour: skip its arguments
				if i+1 < len(ps) && ps[i+1] == "5" {
					i += 2
				} else if i+1 < len(ps) && ps[i+1] == "2" {
					i += 4
				}
			case n >= 40 && n <= 48, n >= 100 && n <= 107:
				return m[0]
			}
		}
	}
	return ""
}

var sgrPattern = regexp.MustCompile("\x1b\\[([0-9;]*)m")
