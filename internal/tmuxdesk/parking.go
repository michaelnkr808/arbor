package tmuxdesk

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type Parking interface {
	Parked(pid int) (name string, parked bool)
	End(ctx context.Context, pid int) error
}

var (
	ErrAgentView   = errors.New("its pane shows Claude Code's list of agents, not its conversation; nothing was typed")
	ErrOtherOnPane = errors.New("Arbor can't tell that its pane shows its conversation; nothing was typed")
)

func (d *Desk) endParked(ctx context.Context, pid int) error {
	if d.Parking == nil {
		return nil
	}
	return d.Parking.End(ctx, pid)
}

func (d *Desk) ShowsConversation(ctx context.Context, t Target) error {
	return d.showsParked(ctx, t.PaneID, t.PID)
}

func (d *Desk) showsParked(ctx context.Context, pane string, pid int) error {
	if d.Parking == nil {
		return nil
	}
	name, parked := d.Parking.Parked(pid)
	if !parked {
		return nil
	}
	screen, title, err := d.PaneLook(ctx, pane)
	switch {
	case err != nil:
		return err
	case agentViewTitle(title):
		return ErrAgentView
	case titleNames(title, name) || boxNames(screen, name):
		return nil
	}
	return ErrOtherOnPane
}

func agentViewTitle(title string) bool {
	title = strings.TrimSpace(title)
	return title == "claude agents" || strings.HasSuffix(title, "· claude agents")
}

func titleNames(title, name string) bool {
	title = strings.TrimSpace(title)
	if name == "" || title == name {
		return name != ""
	}
	mark, rest, ok := strings.Cut(title, " ")
	return ok && rest == name && utf8.RuneCountInString(mark) == 1
}

func boxNames(screen, name string) bool {
	if name == "" {
		return false
	}
	lines := cleanLines(screen)
	for i, line := range slices.Backward(lines) {
		if i == 0 || !strings.HasPrefix(line, "❯") || !sessionRule(lines[i-1]) {
			continue
		}
		label := strings.TrimSpace(strings.Trim(lines[i-1], "─"))
		if cut, ok := strings.CutSuffix(label, "…"); ok {
			return utf8.RuneCountInString(cut) >= 8 && strings.HasPrefix(name, cut)
		}
		return label == name
	}
	return false
}
