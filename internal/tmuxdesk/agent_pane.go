package tmuxdesk

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const EveryPaneFormat = "#{S:#{W:#{P:\n#{session_name}\t#{pane_id}\t" + livePIDFormat + "\t#{pane_active}\t#{" + holderOption + "}\t#{pane_current_command}\t#{pane_start_command}}}}"

type KnownPane struct {
	ID  string
	PID int
}

func AgentPane(list, name, program string, recorded KnownPane) (KnownPane, bool) {
	type paneLine struct {
		KnownPane
		session, holds, current, start string
		active                         bool
	}
	var all []paneLine
	shown := map[string]bool{}
	for _, line := range strings.Split(list, "\n") {
		f := strings.SplitN(line, "\t", 7)
		if len(f) != 7 || !paneIDPattern.MatchString(f[1]) {
			continue
		}
		if f[0] == name && f[4] != "" {
			shown[f[4]] = true
			continue
		}
		if pid, err := strconv.Atoi(f[2]); err == nil && pid > 1 {
			all = append(all, paneLine{KnownPane: KnownPane{ID: f[1], PID: pid}, session: f[0], current: f[5], start: f[6], active: f[3] == "1"})
		}
	}
	best, rank := KnownPane{}, 0
	for _, p := range all {
		if p.session != name && !shown[p.ID] {
			continue
		}
		r := 0
		if IsProgramCommand(program, p.current, p.start) {
			r += 8
		}
		if p.KnownPane == recorded {
			r += 4
		}
		if claudeVersion(p.current) {
			r += 2
		}
		if r > 0 && p.active {
			r++
		}
		if r > rank {
			best, rank = p.KnownPane, r
		}
	}
	return best, rank > 0
}

func (d *Desk) PaneHasAgent(ctx context.Context, pane string) (bool, error) {
	if !paneIDPattern.MatchString(pane) {
		return false, errors.New("not a pane Arbor can read")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane,
		"#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_start_command}")
	if PaneGone(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 5)
	if f[0] != pane {
		return false, nil
	}
	if len(f) != 5 {
		return false, errors.New("tmux gave an unexpected answer about pane " + pane)
	}
	if claudeVersion(f[2]) {
		return true, nil
	}
	for _, k := range programs.All() {
		if IsProgramCommand(k.Program, f[2], f[4]) {
			return true, nil
		}
	}
	return d.agentUnder(ctx, f[3])
}

func (d *Desk) agentUnder(ctx context.Context, panePID string) (bool, error) {
	root, err := strconv.Atoi(panePID)
	if err != nil || root <= 1 || d.ReadArgv == nil {
		return false, ErrProcessUnread
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return false, err
	}
	for pid := range parents {
		if _, below := walkToPane(parents, pid, func(p int) bool { return p == root }); !below {
			continue
		}
		argv, err := d.ReadArgv(pid)
		if err != nil {
			continue
		}
		for _, k := range programs.All() {
			if runs, _ := k.RunBy(argv); runs {
				return true, nil
			}
		}
	}
	return false, nil
}
