package ui

import (
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// recorder is a bubbletea model that keeps every key it is given and quits
// on Enter.
type recorder struct {
	mu   *sync.Mutex
	keys *[]string
}

func newRecorder() recorder { return recorder{&sync.Mutex{}, &[]string{}} }

func (r recorder) Init() tea.Cmd { return nil }
func (r recorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		r.mu.Lock()
		*r.keys = append(*r.keys, k.String())
		r.mu.Unlock()
		if k.Type == tea.KeyEnter {
			return r, tea.Quit
		}
	}
	return r, nil
}
func (r recorder) View() string { return "" }
func (r recorder) got() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(*r.keys, " ")
}

// chunks is an input that gives its pieces one read at a time, each after
// its pause, the way keys and answers reach bubbletea from a terminal.
type chunks struct {
	pieces []string
	pause  time.Duration
}

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.pieces) == 0 {
		return 0, io.EOF
	}
	time.Sleep(c.pause)
	n := copy(p, c.pieces[0])
	c.pieces = c.pieces[1:]
	return n, nil
}

// gatedReader is GatedInput's gate in front of a reader that is not a file,
// so the tests read keys the way the real program does (Program).
type gatedReader struct {
	inputGate
	r io.Reader
}

func (g *gatedReader) Read(p []byte) (int, error) { return g.read(p, g.r.Read) }

// gated is tea.NewProgram over in the way Program builds Arbor's: KeepCSI as
// the filter and the gate in front of every read.
func gated(model tea.Model, in io.Reader, filter func(tea.Model, tea.Msg) tea.Msg) *tea.Program {
	g := &gatedReader{r: in}
	prog := tea.NewProgram(model, tea.WithInput(g), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler(), tea.WithFilter(filter))
	g.attach(prog)
	return prog
}

// run runs model with bubbletea's real input reading over in, as Arbor's
// program reads (gated), and returns the keys the recorder was given.
func run(t *testing.T, r recorder, model tea.Model, in io.Reader) string {
	t.Helper()
	prog := gated(model, in, KeepCSI)
	done := make(chan error, 1)
	go func() { _, err := prog.Run(); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		prog.Kill()
		t.Fatalf("stuck; got %q", r.got())
	}
	return r.got()
}

// Keys typed while Arbor listened reach the model before any read later, by
// construction: here bubbletea's own reader has later keys ready from the
// first moment and is free to read them at once. (Handed over with prog.Send
// from a goroutine, as before, this came out of order in about half of the
// runs.)
func TestStartModelKeepsTheOrderOfKeys(t *testing.T) {
	ans := TermAnswer{Asked: true, Finished: true, Typed: []byte("ab\x1b[Ac")}
	for i := 0; i < 200; i++ {
		r := newRecorder()
		got := run(t, r, StartModel(r, ans, time.Now), strings.NewReader("x\r"))
		if got != "a b up c x enter" {
			t.Fatalf("run %d: the model got %q, want a b up c x enter", i, got)
		}
	}
}

// Nothing typed and every answer in: the model is used as it is.
func TestStartModelStepsAsideWhenThereIsNothingToDo(t *testing.T) {
	r := newRecorder()
	if m := StartModel(r, TermAnswer{Asked: true, Finished: true}, time.Now); m != tea.Model(r) {
		t.Error("the model was wrapped for nothing")
	}
	if m := StartModel(r, TermAnswer{}, time.Now); m != tea.Model(r) {
		t.Error("the model was wrapped although the terminal was not asked")
	}
}

// late is the outcome of a start where the terminal did not finish answering.
func late(cut string) TermAnswer { return TermAnswer{Asked: true, Cut: cut} }

// Answers that come after Arbor stopped listening never reach the model; the
// keys around them all do, in order.
func TestStartModelDropsLateAnswers(t *testing.T) {
	in := &chunks{pieces: []string{
		"j",
		"\x1b]10;rgb:dddd/cccc/bbbb\x1b\\\x1b]11;rgb:2020/1c1c/1818\x07",
		"k",
		da1,
		"x\r",
	}, pause: 5 * time.Millisecond}
	r := newRecorder()
	if got := run(t, r, StartModel(r, late(""), time.Now), in); got != "j k x enter" {
		t.Errorf("the model got %q, want j k x enter", got)
	}
}

// The rest of an answer cut off at the deadline is swallowed (it comes
// without its start), and nothing else.
func TestStartModelSwallowsTheRestOfACutAnswer(t *testing.T) {
	in := &chunks{pieces: []string{"1c/1818\x1b\\", "\x1b]10;rgb:dd/cc/bb\x1b\\", da1, "1c\r"}, pause: 5 * time.Millisecond}
	r := newRecorder()
	if got := run(t, r, StartModel(r, late("\x1b]11;rgb:2020/1c"), time.Now), in); got != "1c enter" {
		t.Errorf("the model got %q, want 1c enter (the owner's own keys only)", got)
	}
	// The rest of a cut DA1 answer.
	in = &chunks{pieces: []string{"2c", "j\r"}, pause: 5 * time.Millisecond}
	r = newRecorder()
	if got := run(t, r, StartModel(r, late("\x1b[?62;2"), time.Now), in); got != "j enter" {
		t.Errorf("the model got %q, want j enter", got)
	}
	// A key typed before the rest comes still gets through, and the rest is
	// still swallowed after it.
	in = &chunks{pieces: []string{"q", "1c/1818\x1b\\", da1, "\r"}, pause: 5 * time.Millisecond}
	r = newRecorder()
	if got := run(t, r, StartModel(r, late("\x1b]11;rgb:2020/1c"), time.Now), in); got != "q enter" {
		t.Errorf("the model got %q, want q enter", got)
	}
}

// A real Alt-] (and the keys after it) is never dropped while answers may
// still come: it is held only until it cannot be an answer.
func TestStartModelKeepsARealAltBracket(t *testing.T) {
	for name, pieces := range map[string][]string{
		"one read":      {"\x1b]jk\r"},
		"Alt-] alone":   {"\x1b]", "j", "k\r"},
		"looks like it": {"\x1b]", "11;rgb:20", "x\r"},
	} {
		r := newRecorder()
		got := run(t, r, StartModel(r, late(""), time.Now), &chunks{pieces: pieces, pause: 5 * time.Millisecond})
		want := map[string]string{"one read": "alt+] jk enter", "Alt-] alone": "alt+] j k enter", "looks like it": "alt+] 11;rgb:20 x enter"}[name]
		if got != want {
			t.Errorf("%s: the model got %q, want %q", name, got, want)
		}
	}
}

// An Esc held because an answer could start with it is handed on after
// heldFor when nothing follows; so is an Esc cut at the deadline.
func TestStartModelHandsOnAHeldEsc(t *testing.T) {
	r := newRecorder()
	got := run(t, r, StartModel(r, late(""), time.Now), &chunks{pieces: []string{"\x1b", "\r"}, pause: 3 * heldFor})
	if got != "esc enter" {
		t.Errorf("the model got %q, want esc enter", got)
	}
	r = newRecorder()
	got = run(t, r, StartModel(r, late("\x1b"), time.Now), &chunks{pieces: []string{"j\r"}, pause: 3 * heldFor})
	if got != "esc j enter" {
		t.Errorf("a cut Esc: the model got %q, want esc j enter", got)
	}
}

// After LateAnswerWindow nothing is held or dropped any more.
func TestStartModelStopsAfterTheWindow(t *testing.T) {
	clock := time.Now()
	now := func() time.Time { return clock }
	r := newRecorder()
	m := StartModel(r, late(""), now)
	clock = clock.Add(LateAnswerWindow + time.Second)
	got := run(t, r, m, &chunks{pieces: []string{"\x1b]11;rgb:20/1c/18\x1b\\", "\r"}, pause: 5 * time.Millisecond})
	if !strings.HasPrefix(got, "alt+]") || !strings.HasSuffix(got, "enter") {
		t.Errorf("the model got %q: after the window everything is handed on", got)
	}
}

func TestAnswerShape(t *testing.T) {
	for s, want := range map[string][2]bool{
		"\x1b":                         {true, false},
		"\x1b]":                        {true, false},
		"\x1b]11;rgb:20":               {true, false},
		"\x1b]11;rgb:2020/1c1c/1818":   {true, false},
		"\x1b]11;rgb:2020/1c1c/1818\a": {true, true},
		"\x1b]10;rgb:2/1/1\x1b\\":      {true, true},
		"\x1b]10;rgba:2/1/1/f\x1b\\":   {true, true},
		"\x1b]12;rgb:2/1/1\x1b\\":      {false, false},
		"\x1b]11;rgb:20202/1/1\a":      {false, false},
		"\x1b]11;rgb:2/1/1/1\a":        {false, false},
		"\x1b]j":                       {false, false},
		"\x1b[?62;22c":                 {true, true},
		"\x1b[?62":                     {true, false},
		"\x1b[?c":                      {false, false},
		"j":                            {false, false},
	} {
		if p, w := answerShape(s); p != want[0] || w != want[1] {
			t.Errorf("answerShape(%q) = %v %v, want %v %v", s, p, w, want[0], want[1])
		}
	}
}
