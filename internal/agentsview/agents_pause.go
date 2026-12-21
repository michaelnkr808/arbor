package agentsview

import (
	"context"
	"errors"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

// Pauser stops one agent Arbor started for the usage hard stop: the agent in
// exactly this tmux session, pane and process, and nothing else (the proof
// Arbor uses before any stop). It does not touch the worktree. An error means
// nothing was stopped.
type Pauser interface {
	Pause(ctx context.Context, session, pane string, pid int) error
}

// deskPauser is Pauser over the desk: tmuxdesk.StopStarted, which stops
// only the recorded pane, and only while it runs the recorded process in the
// recorded session.
type deskPauser struct {
	desk    *tmuxdesk.Desk
	unknown *unknownProcs
}

// Pauser is how the autopilot stops its agent at the usage hard stop.
func (m *State) Pauser() Pauser {
	return deskPauser{desk: m.desk, unknown: &m.agents.restore.unknown}
}

// Pause stops the agent, or says why nothing was stopped. Like every stop
// key it leaves an agent whose record Arbor wrote while ps could not read its
// process (tracking.IdentityUnknown) until a poll has read it.
func (d deskPauser) Pause(ctx context.Context, session, pane string, pid int) error {
	if d.unknown != nil && d.unknown.has(session, pane, pid) {
		return errors.New(tracking.UnknownIdentityWords)
	}
	if d.desk == nil || !d.desk.Available() {
		return tmuxdesk.ErrNotInstalled
	}
	out, err := d.desk.StopStarted(ctx, session, pane, pid)
	switch {
	case err != nil:
		return err
	case out != tmuxdesk.Stopped:
		return errors.New("the agent had already ended")
	}
	return nil
}

func (d deskPauser) PauseProgram(ctx context.Context, program, session, pane string, pid int) error {
	k := programs.ByProgram(program)
	if program == "" || !k.Learns(programs.ConversationNamed) || !k.Quit().Set() {
		return d.Pause(ctx, session, pane, pid)
	}
	if d.unknown != nil && d.unknown.has(session, pane, pid) {
		return errors.New(tracking.UnknownIdentityWords)
	}
	if d.desk == nil || !d.desk.Available() {
		return tmuxdesk.ErrNotInstalled
	}
	out, try, err := d.desk.QuitStarted(ctx, session, pane, pid, k.Quit())
	switch {
	case err != nil:
		return err
	case try.Quit, out == tmuxdesk.Stopped:
		return nil
	}
	return errors.New("the agent had already ended")
}
