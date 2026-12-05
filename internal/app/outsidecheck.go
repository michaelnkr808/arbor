package app

import (
	"context"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file wires Codex as the outside check (internal/outsidecheck decides).
//
// The idea in plain words: Arbor asks Codex for a second opinion in two
// places, within a daily cap. The autopilot's pull
// requests get an automatic review (outsideEnv is what it asks), and once a
// day Codex reads each lead's decisions log (outsideTick). All of it runs
// off the UI thread; what it found comes back as daily-log lines and notices,
// which the UI thread takes in outsideDrain, and as the answer file the
// inbox's flag reads. The Settings rows are copied onto the UI thread's
// snapshot (outsideSync) before each use, so no goroutine reads the settings.

// outsideReadEvery is how often the leads' decisions logs are looked at (each
// project is read once a day at most, whatever this says).
const outsideReadEvery = 10 * time.Minute

// outsideAuto turns the background decisions-log read on after each agents
// poll. TestMain turns it off, so no test reads unless it asks (outsideLive).
var outsideAuto = true

// outsideCodexClient is the Codex the outside check uses (tests replace it, so
// none ever reaches a real Codex).
var outsideCodexClient = func() outsidecheck.Codex { return codexcli.New() }

// outsideReviewTimeout bounds one review the outside check runs.
const outsideReviewTimeout = 20 * time.Minute

// outsideState is the outside check in this window.
type outsideState struct {
	mu       sync.Mutex
	cfg      outsidecheck.Config // the Settings rows, as of the last sync
	events   []string            // daily-log lines waiting for the UI thread
	notices  []string
	reviewer *unattendedReview
	env      *outsidecheck.Env
	// A pull-request look runs at a time; one more waits (the newest ask
	// replaces an older waiting one), so asks never pile up behind a slow look.
	prRunning bool
	prNext    *autopilot.State

	readBusy bool
	readAt   time.Time
	said     map[string]bool // a skip reason said today (one line a day)
	live     bool            // read even with outsideAuto off (tests)
}

// outsideSync copies the Settings rows onto the snapshot the goroutines read.
// It runs on the UI thread before each use.
func (m *Model) outsideSync() {
	o := &m.outside
	s := m.keys.settings
	cfg := outsidecheck.ConfigFrom(*s) // the checker choice too: Codex, a custom command or off
	if o.reviewer != nil {
		o.reviewer.setModel(s.Model("claudecode"))
	}
	o.mu.Lock()
	o.cfg = cfg
	o.mu.Unlock()
}

// outsideEnv is the outside check's world, built once. The review host
// (its Claude model, its roles) is built with it.
func (m *Model) outsideEnv() *outsidecheck.Env {
	o := &m.outside
	if o.env != nil {
		return o.env
	}
	if o.reviewer == nil {
		o.reviewer = m.newUnattendedReview()
	}
	host := unattendedHost{o.reviewer}
	ws := m.ws
	o.env = &outsidecheck.Env{
		WS:  ws,
		Now: m.oneNow,
		Config: func() outsidecheck.Config {
			o.mu.Lock()
			defer o.mu.Unlock()
			return o.cfg
		},
		Codex: outsideCodexClient,
		ClaudeRole: func() (workspace.Role, bool) {
			for _, r := range review.Roles(ws) {
				if r.Backend == workspace.BackendClaudeCode && review.Refusal(r) == "" {
					return r, true
				}
			}
			return workspace.Role{}, false
		},
		Once: func(ctx context.Context, t review.Target, role workspace.Role) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, outsideReviewTimeout)
			defer cancel()
			return review.RunOnce(ctx, host, t, role)
		},
		Post: func(ctx context.Context, dir string, number int, body string) error {
			return review.PostComment(ctx, host, dir, number, body)
		},
		Marked: func(ctx context.Context, dir string, number int, marker string) (bool, error) {
			return review.MarkedAlready(ctx, host.Deps().GHBin(), dir, number, marker)
		},
		FindPR: func(_ context.Context, dir string) (int, string, string, error) {
			return review.FindOpenPR(host.Deps().GHBin(), dir)
		},
		GH: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
			return review.GHOutput(ctx, host.Deps().GHBin(), dir, args...)
		},
		Git:     review.GitOutput,
		Resolve: review.ResolveTarget,
	}
	return o.env
}

// outsideDrain writes what the goroutines found: a daily-log line each, and
// the last notice in the status bar.
func (m *Model) outsideDrain() {
	o := &m.outside
	o.mu.Lock()
	events, notices := o.events, o.notices
	o.events, o.notices = nil, nil
	o.mu.Unlock()
	for _, e := range events {
		_ = m.logEvent(e)
	}
	if len(notices) > 0 {
		m.notice = common.CleanLine(notices[len(notices)-1], 200)
	}
}

// outsideOnPRs is the autopilot's ask (autopilot.Deps.OnPRs): look at the
// run's pull requests, in a goroutine of its own, one look at a time.
func (m *Model) outsideOnPRs(s autopilot.State, final bool) {
	env := m.outsideEnv()
	if env == nil {
		return
	}
	o := &m.outside
	o.mu.Lock()
	if o.prRunning {
		o.prNext = &s
		o.mu.Unlock()
		return
	}
	o.prRunning = true
	o.mu.Unlock()
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 2*outsideReviewTimeout)
			out := env.ReviewPRs(ctx, s)
			cancel()
			o.mu.Lock()
			o.events = append(o.events, out.Events...)
			o.notices = append(o.notices, out.Notices...)
			next := o.prNext
			o.prNext = nil
			if next == nil {
				o.prRunning = false
				o.mu.Unlock()
				return
			}
			s = *next
			o.mu.Unlock()
		}
	}()
}

// outsideReadMsg is what a decisions-log read found.
type outsideReadMsg struct{ events []projectLine }

// outsideTick runs after an agents poll: it writes what the goroutines found
// and, at most every outsideReadEvery, reads the leads' decisions logs that
// are due, in a command.
func (m *Model) outsideTick() tea.Cmd {
	m.outsideDrain()
	o := &m.outside
	if o.readBusy || (!outsideAuto && !o.live) {
		return nil
	}
	now := m.oneNow()
	if !o.readAt.IsZero() && now.Sub(o.readAt) < outsideReadEvery && !o.readAt.After(now) {
		return nil
	}
	m.outsideSync()
	o.mu.Lock()
	cfg := o.cfg
	o.mu.Unlock()
	if !cfg.Read || cfg.Limit <= 0 {
		return nil
	}
	rows := m.leadRows()
	if len(rows) == 0 {
		return nil
	}
	env := m.outsideEnv()
	if env == nil {
		return nil
	}
	o.readBusy, o.readAt = true, now
	var leads []outsidecheck.LeadLog
	for _, r := range rows {
		leads = append(leads, outsidecheck.LeadLog{ProjectID: r.ProjectID, Project: m.autopilotProjectName(r), Lead: leadName(r), Dirs: []string{r.Cwd}})
	}
	ws := m.ws
	return func() tea.Msg {
		paths := map[string]string{}
		if projects, err := ws.ListProjects(); err == nil {
			for _, p := range projects {
				paths[p.ID] = p.Path
			}
		}
		var events []projectLine
		for _, l := range leads {
			if p := paths[l.ProjectID]; p != "" {
				l.Dirs = append(l.Dirs, p)
			}
			ctx, cancel := context.WithTimeout(context.Background(), outsideReviewTimeout)
			for _, e := range env.ReadDecisions(ctx, l) {
				events = append(events, projectLine{l.ProjectID, e}) // under the lead's own project
			}
			cancel()
		}
		return outsideReadMsg{events: events}
	}
}

// handleOutsideRead logs what a read found; a skip reason is said once a day.
func (m *Model) handleOutsideRead(msg outsideReadMsg) {
	o := &m.outside
	o.readBusy = false
	if o.said == nil {
		o.said = map[string]bool{}
	}
	day := m.oneNow().Local().Format("2006-01-02")
	for _, e := range msg.events {
		if o.said[day+e.text] {
			continue
		}
		o.said[day+e.text] = true
		_ = m.logLine(e)
	}
}
