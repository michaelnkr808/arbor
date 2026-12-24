package tmuxdesk

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
)

const markPrefix = "ARBOR_STARTED_"

type Mark struct {
	token string
	note  func(session string, r Report) error
}

func NewMark(token string, note func(session string, r Report) error) *Mark {
	return &Mark{token: token, note: note}
}

type markKey struct{}

func WithMark(ctx context.Context, m *Mark) context.Context {
	return context.WithValue(ctx, markKey{}, m)
}

func MarkIn(ctx context.Context) *Mark {
	m, _ := ctx.Value(markKey{}).(*Mark)
	return m
}

func (m *Mark) Token() string {
	if m == nil {
		return ""
	}
	return m.token
}

func (m *Mark) Take(session string, r Report) error {
	if m == nil || m.note == nil {
		return nil
	}
	return m.note(session, r)
}

func MarkWord(token string) string { return markPrefix + token }

func TokenIn(text string) string {
	_, rest, ok := strings.Cut(text, markPrefix)
	if !ok {
		return ""
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') })
	if end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func markedArgs(ctx context.Context, args []string, session string) ([]string, error) {
	m := MarkIn(ctx)
	if m == nil {
		return args, nil
	}
	at := slices.Index(args, "--")
	if at < 0 || at+1 >= len(args) || args[at+1] != envProgram {
		return args, nil
	}
	if err := m.Take(session, givenOf(ctx).report); err != nil {
		return nil, NothingStarted(errors.New("Arbor could not note this start on disk, so it started nothing: " + err.Error()))
	}
	return slices.Concat(args[:at+2], []string{"-u", MarkWord(m.token)}, args[at+2:]), nil
}

type MarkedPane struct {
	Session, Pane string
	PID           int
}

type MarkedPanes struct {
	Server    string
	ServerPID int
	Panes     map[string]MarkedPane
	Sessions  map[int]MarkedPane
}

func (d *Desk) MarkedPanes(ctx context.Context) (MarkedPanes, error) {
	out := MarkedPanes{Panes: map[string]MarkedPane{}, Sessions: map[int]MarkedPane{}}
	text, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{start_time}:#{pid}\t#{session_name}\t#{pane_id}\t"+livePIDFormat+"\t#{pane_dead}\t#{pane_start_command}")
	if err != nil {
		if noServer(err) {
			return out, nil
		}
		return out, err
	}
	for _, line := range strings.Split(text, "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 || !paneIDRe.MatchString(f[2]) {
			continue
		}
		out.Server = f[0]
		if _, pid, ok := strings.Cut(f[0], ":"); ok {
			out.ServerPID, _ = strconv.Atoi(pid)
		}
		pid, err := strconv.Atoi(f[3])
		if err != nil || pid <= 1 || f[4] == "1" {
			continue
		}
		p := MarkedPane{Session: f[1], Pane: f[2], PID: pid}
		out.Sessions[pid] = p
		if token := TokenIn(f[5]); token != "" {
			out.Panes[token] = p
		}
	}
	return out, nil
}

func (d *Desk) TakeReportOf(pane string, pid int, r Report) { d.rememberReport(pane, pid, r) }
