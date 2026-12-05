package app

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// stubSidebar stands in for the live view (tmuxdesk.Sidebar) in the shell's
// tests: it records what Enter asked of it and answers as the test says.
type stubSidebar struct {
	toggles   []tmuxdesk.Target
	programs  []string
	outcome   tmuxdesk.Outcome
	err       error
	focuses   int
	attaches  []string // "<claude path> <id>"
	attachOut tmuxdesk.Outcome
	hides     int
}

func (s *stubSidebar) Toggle(_ context.Context, t tmuxdesk.Target, program string) (tmuxdesk.Outcome, error) {
	s.toggles = append(s.toggles, t)
	s.programs = append(s.programs, program)
	return s.outcome, s.err
}
func (s *stubSidebar) Focus(context.Context) error            { s.focuses++; return nil }
func (s *stubSidebar) SetLabel(context.Context, string) error { return nil }
func (s *stubSidebar) OpenAttach(_ context.Context, claudePath, id string) (tmuxdesk.Outcome, error) {
	s.attaches = append(s.attaches, claudePath+" "+id)
	return s.attachOut, nil
}
func (s *stubSidebar) Hide(context.Context) error                 { s.hides++; return nil }
func (s *stubSidebar) RestoreMarked(context.Context) (int, error) { return 0, nil }
func (s *stubSidebar) AttachShown() string                        { return "" }
func (s *stubSidebar) Origins() map[string]string                 { return nil }
func (s *stubSidebar) Widen(context.Context) error                { return nil }
func (s *stubSidebar) Size(context.Context, int, int) error       { return nil }
func (s *stubSidebar) Restore(context.Context) error              { return nil }
func (s *stubSidebar) RestoreSize(context.Context) error          { return nil }

// useStubSidebar gives the model's Agents view a stand-in live view.
func (d *deskEnv) useStubSidebar() *stubSidebar {
	s := &stubSidebar{outcome: tmuxdesk.Shown}
	d.m.agents.UseLiveSidebar(s)
	return s
}
