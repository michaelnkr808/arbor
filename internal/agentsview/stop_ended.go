package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (m *State) StopEndedPane(ctx context.Context, name, pane string, pid int) (tmuxdesk.StopOutcome, error) {
	if m.desk == nil {
		return 0, tmuxdesk.ErrNotInstalled
	}
	return m.desk.StopEndedPane(ctx, name, pane, pid)
}
