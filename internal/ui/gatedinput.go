package ui

import (
	"bytes"
	"os"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Arbor's keyboard, gated.
//
// The idea in plain words: Bubble Tea reads the keyboard into one buffer it
// reuses, and hands on a sequence it does not know as a slice of that buffer
// (csimsg.go). KeepCSI copies the slice the moment the program takes the
// message in, but Bubble Tea's reader is free to read the next keys into the
// same buffer from that moment on, so the copy could still meet them. The
// gate closes that gap: the reader may not read again before the program has
// finished with what it read last.

// GatedInput is the terminal Arbor's program reads its keys from. Its one
// rule: before each read, wait until the program has taken in everything from
// the read before.
//
// Only a sequence starting with ESC can leave the program holding a slice of
// the buffer (plain keys, pastes and mouse reports come as copies), so after
// a read with no ESC in it there is nothing to wait for, and typed text goes
// straight through as it always has.
//
// It waits by sending the program a marker (inputMark) through the program's
// own message queue and returning once the program takes it. The program
// takes messages one at a time, so by then it has finished with every message
// of the read before, KeepCSI's copy included. KeepCSI drops the marker:
// Bubble Tea's loop then goes straight on to the next message, before
// Update and before anything is drawn ("if msg == nil { continue }" in
// eventLoop), so the marker reaches no model and redraws nothing.
//
// It never holds a read on a program that has ended or is ending:
// Program.Send returns at once when the program's context is done, which
// Kill does and which Bubble Tea's shutdown does first, before it waits for
// its reader (quit, Ctrl+C, SIGHUP's Quit, an error from the terminal). Until
// Attach there is no program, and a read is a plain read.
//
// When Arbor hands the terminal to another program (ExecProcess, handoff.go),
// a read waiting in the gate lets go at once: it returns having read
// nothing, so Bubble Tea's reader goes round, finds itself cancelled and
// ends, and the keys still unread go to the other program. Until the
// terminal comes back every read through the gate does the same.
//
// Only the real program uses it, and only when stdin is a terminal (Program).
type GatedInput struct {
	f *os.File
	inputGate
}

// inputGate is GatedInput's wait, kept apart so a test can put it in front
// of a reader that is not a file.
type inputGate struct {
	mu    sync.Mutex
	prog  *tea.Program
	esc   bool          // the read before had an ESC in it
	away  bool          // the terminal is handed to another program
	awayC chan struct{} // closed while away
}

// inputMark is GatedInput's marker; KeepCSI drops it.
type inputMark struct{}

// GateInput is f with the gate in front of its reads; Attach turns it on.
func GateInput(f *os.File) *GatedInput { return &GatedInput{f: f} }

// Attach gives the gate the program that reads from it.
func (in *GatedInput) Attach(p *tea.Program) { in.attach(p) }

func (g *inputGate) attach(p *tea.Program) {
	g.mu.Lock()
	g.prog = p
	g.mu.Unlock()
}

// setAway records that the terminal is handed to another program (on) or
// back (off); a read waiting in the gate lets go when it is handed away.
func (g *inputGate) setAway(on bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.awayC == nil {
		g.awayC = make(chan struct{})
	}
	if on == g.away {
		return
	}
	g.away = on
	if on {
		close(g.awayC)
	} else {
		g.awayC = make(chan struct{})
	}
}

// state is what a read needs to know, read together.
func (g *inputGate) state() (p *tea.Program, esc, away bool, awayC chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.awayC == nil {
		g.awayC = make(chan struct{})
	}
	return g.prog, g.esc, g.away, g.awayC
}

// letGo is a read while the terminal is handed away: nothing read, so
// Bubble Tea's reader goes round and finds itself cancelled. The pause keeps
// it from spinning in the moment before its cancel lands.
func letGo() (int, error) {
	time.Sleep(time.Millisecond)
	return 0, nil
}

// read is one read through the gate: when the read before had an ESC in
// it, it first waits until the program has taken in everything sent before
// (or at once when there is no program or it has ended), then reads. While
// the terminal is handed away it reads nothing (letGo).
func (g *inputGate) read(b []byte, from func([]byte) (int, error)) (int, error) {
	p, esc, away, awayC := g.state()
	if away {
		return letGo()
	}
	if p != nil && esc {
		// The marker goes from a goroutine of its own, so the wait can end
		// when the terminal is handed away (the program is then busy with
		// the other program and takes nothing until it is back). The
		// marker is still taken then, and dropped, as any other.
		taken := make(chan struct{})
		go func() {
			p.Send(inputMark{}) // returns once taken, or at once when the program has ended
			close(taken)
		}()
		select {
		case <-taken:
		case <-awayC:
			return letGo()
		}
		if _, _, away, _ := g.state(); away {
			return letGo()
		}
	}
	n, err := from(b)
	g.mu.Lock()
	g.esc = n > 0 && bytes.IndexByte(b[:n], 0x1b) >= 0
	g.mu.Unlock()
	return n, err
}

// Read is the file's read through the gate (the rule above).
func (in *GatedInput) Read(b []byte) (int, error) { return in.read(b, in.f.Read) }

// Write, Close, Fd and Name are the file's own: Bubble Tea puts the terminal
// in raw mode through Fd and watches it for keys through Fd and Name.
func (in *GatedInput) Write(b []byte) (int, error) { return in.f.Write(b) }
func (in *GatedInput) Close() error                { return in.f.Close() }
func (in *GatedInput) Fd() uintptr                 { return in.f.Fd() }
func (in *GatedInput) Name() string                { return in.f.Name() }

// Program is tea.NewProgram for Arbor's own window: KeepCSI as the filter
// and, when stdin is a terminal, the keys read through GatedInput. When stdin
// is not a terminal (piped or redirected), Bubble Tea opens /dev/tty itself,
// as it always has, and reads it ungated: KeepCSI still copies, and only the
// moment described above is open there. Arbor always runs in a tmux pane,
// where stdin is the terminal, so that case does not come up in use.
func Program(model tea.Model, opts ...tea.ProgramOption) *tea.Program {
	var in *GatedInput
	if isTerminal(os.Stdin) {
		in = GateInput(os.Stdin)
	}
	return gatedProgram(model, in, opts...)
}

// gatedProgram is Program with its input given: in may be nil. Its filter
// (KeepCSI, and the hand-off of ExecProcess) comes after opts, so a filter
// among opts would be replaced.
func gatedProgram(model tea.Model, in *GatedInput, opts ...tea.ProgramOption) *tea.Program {
	opts = append(opts, tea.WithFilter(func(m tea.Model, msg tea.Msg) tea.Msg {
		if h, ok := msg.(handOffMsg); ok {
			return handOff(h, in)
		}
		return KeepCSI(m, msg)
	}))
	if in != nil {
		opts = append(opts, tea.WithInput(in))
	}
	p := tea.NewProgram(model, opts...)
	if in != nil {
		in.Attach(p)
	}
	return p
}
