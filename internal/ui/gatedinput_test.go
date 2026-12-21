package ui

import (
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// pipeIn is a pipe to type into, its read end behind a GatedInput.
func pipeIn(t *testing.T) (*GatedInput, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return GateInput(r), w
}

// start runs prog and returns the channel its Run's error comes on.
func start(prog *tea.Program) chan error {
	done := make(chan error, 1)
	go func() { _, err := prog.Run(); done <- err }()
	return done
}

// ended waits for Run to return.
func ended(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not end")
		return nil
	}
}

// inGate reports whether a goroutine is reading through a GatedInput.
func inGate() bool {
	buf := make([]byte, 1<<20)
	return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "ui.(*GatedInput).Read")
}

// until waits up to 5 s for ok.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited 5 s for %s", what)
}

// The real GatedInput over a pipe, as over the terminal: Shift+Enter and the
// keys typed after it, in a read of their own, reach the model as they were
// typed, and the gate's markers reach it not at all. (The race detector
// sees the kernel fill the buffer only some of the time; the tests that fail
// under it every time without the gate are TestKeepCSIGivesArborItsOwnCopy
// and TestStartModelDropsLateAnswers, with the same gate in front of a reader
// written in Go.)
func TestGatedInputKeepsShiftEnterFromTheNextRead(t *testing.T) {
	in, w := pipeIn(t)
	c := newCollector(2)
	done := start(gatedProgram(c, in, tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler()))
	if _, err := w.WriteString("\x1b[27;2;13~"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // a read of its own
	if _, err := w.WriteString("lower"); err != nil {
		t.Fatal(err)
	}
	if err := ended(t, done); err != nil {
		t.Fatal(err)
	}
	got := c.got()
	if len(got) != 2 || !IsShiftEnter(got[0]) {
		t.Fatalf("the model got %#v, want Shift+Enter then lower", got)
	}
	if k, ok := got[1].(tea.KeyMsg); !ok || k.String() != "lower" {
		t.Errorf("after Shift+Enter the model got %#v, want lower", got[1])
	}
}

// slowModel stops in Update on its first key until let goes, so a read can
// be made to wait in the gate; then it does what then says.
type slowModel struct {
	busy chan struct{}
	let  chan struct{}
	then tea.Cmd
	seen *bool
}

func (m slowModel) Init() tea.Cmd { return nil }
func (m slowModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyMsg); !ok || *m.seen {
		return m, nil
	}
	*m.seen = true
	close(m.busy)
	<-m.let
	return m, m.then
}
func (m slowModel) View() string { return "" }

// A read waiting in the gate never outlives the program: it goes on as it
// would without the gate when the program quits or is killed while it waits,
// and when the terminal goes away under it. Nothing is left reading.
func TestGatedInputNeverHoldsAReadPastTheEnd(t *testing.T) {
	for _, how := range []string{"quit", "kill", "terminal gone"} {
		t.Run(how, func(t *testing.T) {
			in, w := pipeIn(t)
			m := slowModel{busy: make(chan struct{}), let: make(chan struct{}), seen: new(bool)}
			if how == "quit" {
				m.then = tea.Quit
			}
			prog := gatedProgram(m, in, tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
			done := start(prog)
			if _, err := w.WriteString("\x1b[A"); err != nil { // Up: a read with an ESC, so the next one waits
				t.Fatal(err)
			}
			<-m.busy // the program is busy with Up
			if _, err := w.WriteString("b"); err != nil {
				t.Fatal(err)
			}
			until(t, "the read of b to wait in the gate", inGate)
			switch how {
			case "kill":
				prog.Kill()
			case "terminal gone":
				w.Close()
			}
			close(m.let)
			if how == "terminal gone" {
				until(t, "the read to end", func() bool { return !inGate() })
				prog.Quit()
			}
			ended(t, done)
			until(t, "no read left in the gate", func() bool { return !inGate() })
		})
	}
}

// Before Attach there is no program: a read is the file's own read, even
// after one with an ESC in it.
func TestGatedInputWithoutAProgramIsAPlainRead(t *testing.T) {
	in, w := pipeIn(t)
	b := make([]byte, 8)
	for _, keys := range []string{"\x1b[A", "j"} {
		if _, err := w.WriteString(keys); err != nil {
			t.Fatal(err)
		}
		n, err := in.Read(b)
		if err != nil || string(b[:n]) != keys {
			t.Fatalf("read %q, %v; want %q", b[:n], err, keys)
		}
	}
	if in.Fd() != in.f.Fd() || in.Name() != in.f.Name() {
		t.Error("Fd and Name are not the file's")
	}
}
