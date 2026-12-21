package ui

import (
	"io"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
)

// Handing the terminal to another program (an editor).
//
// The idea in plain words: when Arbor opens an editor, the editor must get
// the terminal itself, and Arbor's own reading of the keyboard must let go of
// it at once and pick it up again when the editor ends. Bubble Tea gives a
// program it runs its own input when the program has none; Arbor's input is
// GatedInput, not the terminal file, so the editor would get a pipe fed
// through the gate (not a terminal, and stuck for good once the gate waits on
// a program busy running the editor). ExecProcess is the only way Arbor runs
// a program on its terminal (TestEveryEditorGoesThroughExecProcess holds
// that): the editor gets the terminal file, and the gate lets go while it
// runs.

// ExecProcess is tea.ExecProcess for Arbor: c runs on the terminal while
// Arbor waits, and fn's message comes when it ends. When c has no stdin of
// its own it reads the terminal itself.
func ExecProcess(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
	return func() tea.Msg { return handOffMsg{cmd: c, fn: fn} }
}

// handOffMsg asks the program's filter to hand the terminal to cmd.
type handOffMsg struct {
	cmd *exec.Cmd
	fn  tea.ExecCallback
}

// handOff turns h into Bubble Tea's own exec message, in the filter, just
// before Bubble Tea hands the terminal over. With the gate (in), cmd gets the
// terminal file as its stdin, and the gate is away from now until cmd ends
// (or the hand-over fails and cmd never runs). Without it, Bubble Tea gives
// cmd its input as always (the terminal it opened itself).
func handOff(h handOffMsg, in *GatedInput) tea.Msg {
	if in == nil {
		return tea.ExecProcess(h.cmd, h.fn)()
	}
	if h.cmd.Stdin == nil {
		h.cmd.Stdin = in.f
	}
	back := func() { in.setAway(false) }
	in.setAway(true)
	return tea.Exec(&handedCmd{cmd: h.cmd, back: back}, func(err error) tea.Msg {
		back() // also when the terminal could not be handed over and cmd never ran
		if h.fn == nil {
			return nil
		}
		return h.fn(err)
	})()
}

// handedCmd is cmd as Bubble Tea runs it: the gate is back as soon as cmd
// ends, before Bubble Tea starts reading the terminal again.
type handedCmd struct {
	cmd  *exec.Cmd
	back func()
}

func (c *handedCmd) Run() error {
	err := c.cmd.Run()
	c.back()
	return err
}

// SetStdin, SetStdout and SetStderr fill only what cmd has not set, as
// tea.ExecProcess does.
func (c *handedCmd) SetStdin(r io.Reader) {
	if c.cmd.Stdin == nil {
		c.cmd.Stdin = r
	}
}

func (c *handedCmd) SetStdout(w io.Writer) {
	if c.cmd.Stdout == nil {
		c.cmd.Stdout = w
	}
}

func (c *handedCmd) SetStderr(w io.Writer) {
	if c.cmd.Stderr == nil {
		c.cmd.Stderr = w
	}
}
