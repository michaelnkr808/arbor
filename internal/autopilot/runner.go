package autopilot

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Pane is one tmux pane: its session, its id and its first process.
type Pane struct {
	Session string
	ID      string
	PID     int
}

// Agent is what the last agents poll knew about the Claude agent in one tmux
// pane.
type Agent struct {
	Listed      bool   // Claude Code lists it
	State       string // Claude Code's word: working, needs-you, idle, ...
	Last        string // its newest assistant message that has text
	SessionID   string // its conversation id ("" when not known)
	PID         int    // its Claude process (0 when not known)
	LiveWorkers int    // crew workers of a lead still going: it waits on them, not on the owner
	Busy        func() []string
	Unread      bool
}

// Deps is everything the runner reads and calls.
type Deps struct {
	Store Store
	Now   func() time.Time // nil is time.Now
	// Panes lists every tmux pane. An error means tmux could not be asked:
	// nothing is decided that round.
	Panes func(ctx context.Context) ([]Pane, error)
	// Send types text into the target's pane as one checked paste and
	// presses Enter only when the text landed in its input line
	// (tmuxdesk.Desk.Reply). It types nothing, and returns an error, unless
	// the agent sits idle at an empty input line with no question on screen.
	// The runner has already checked the pane and the agent.
	Send func(ctx context.Context, t Target, text string) error
	// Pause stops exactly the agent in this session, pane and process, the
	// resumable way (the conversation is kept). An error means nothing
	// was stopped.
	Pause func(ctx context.Context, session, pane string, pid int) error
	// Usage reads the saved Claude usage figures.
	Usage func() (map[string]workspace.UsageFigure, error)
	// ClaimRefresh and Refresh are the usage refresh: when the weekly
	// figure is missing or old, ClaimRefresh says whether a refresh is due
	// (one limit for every Arbor window, RefreshEvery) and Refresh runs
	// it and saves the figures. Either nil: no refresh.
	ClaimRefresh func(now time.Time) (bool, error)
	Refresh      func(ctx context.Context) error
	// Busy names the commands still running in the background under the
	// Claude process (a build it waits on, a dev server); none when it is
	// not busy. nil is never busy.
	Busy func(pid int) []string
	// OnPRs asks for the run's pull requests to be looked at (and reviewed):
	// at most every PRCheckEvery while the run goes, and once, with final
	// set, when it ends. It must return at once (the round waits for it); the
	// work goes on in the caller's own goroutine. nil asks for nothing.
	OnPRs         func(s State, final bool)
	CodexLimits   func(ctx context.Context) (codexcli.Limits, error)
	PauseAgent    func(ctx context.Context, t Target) error
	OpenCodeSpend func(ctx context.Context, dir string) (map[string]float64, error)
}

// Config is what the runner reads from Settings each round.
type Config struct {
	// HardCeiling is the weekly usage hard stop in percent (the Settings
	// row, keys.Settings.HardStop). 0 is DefaultHardCeiling.
	HardCeiling int
	SpendCap    float64
}

// Report is what one round did and found.
type Report struct {
	State  State    // the run as saved after this round (zero when none)
	Active bool     // a run is active (in any window)
	Here   bool     // this window runs it
	Events []string // one daily-log line each: a nudge, a stop
	Notes  []string // what to tell the owner, not logged
	Paused *Paused  // the agent the hard stop paused this round
	// Waiting says, while the brief or the wrap-up waits for a background
	// command of the agent's to end, what it waits for ("" otherwise).
	Waiting string
	Err     error
}

// Paused is an agent the usage hard stop paused, for the list to mark.
type Paused struct {
	Session, Pane string
	PID           int
	Resume        string
}

// Runner is the autopilot in one Arbor window. Tick runs one round, after
// each agents poll.
type Runner struct {
	d Deps

	// mu is held for a whole round (one Tick at a time), tmux calls and the
	// usage refresh included. Nothing the UI waits on takes it: Here and
	// Close only take lockMu.
	mu sync.Mutex
	// lockMu guards lock and closed, and is never held across any I/O.
	lockMu sync.Mutex
	lock   *RunnerLock // held while this window runs the autopilot
	closed bool        // Close was called: this window takes the lock no more
	// Memory about the current run only (run), reset for a new one.
	run        string
	idleSince  time.Time // when the agent was first seen idle in this spell
	lastTry    time.Time // when a message last failed to be typed
	pauseTries int
	saidAsk    bool      // "it waits on a question" was said this spell
	lastPRs    time.Time // when OnPRs was last asked (or the run began)
	busySince  time.Time // when the brief or wrap-up first found the agent busy with a background command
	lastNote   string    // the last "waits" notice, said once per reason
	// unsaved is a round's result whose write failed, with the state it was
	// worked out from: what was typed is in it, so the next round goes on
	// from it (no second brief, the nudge spacing and cap kept) and types
	// nothing more until a write works.
	unsaved, unsavedBase *State
	codexAt              time.Time
	codexWeek            *codexcli.Window
	codexErr             string
	blindSince           time.Time
	blindSpans           []blindSpan
}

// NewRunner makes a runner; it holds no lock until a round finds an active
// run.
func NewRunner(d Deps) *Runner { return &Runner{d: d} }

func (r *Runner) now() time.Time {
	if r.d.Now != nil {
		return r.d.Now()
	}
	return time.Now()
}

// Here reports whether this window holds the runner lock. It never waits
// for a round.
func (r *Runner) Here() bool {
	r.lockMu.Lock()
	defer r.lockMu.Unlock()
	return r.lock != nil
}

// Close gives the runner lock back (Arbor quits). It never waits for a
// round: a round still running starts no new message after it, but one
// already being typed finishes, and Arbor may exit before that round saves
// it, so the next window can type that message again (a known gap, in the
// docs).
func (r *Runner) Close() {
	r.lockMu.Lock()
	defer r.lockMu.Unlock()
	r.lock.Release()
	r.lock, r.closed = nil, true
}

// claim takes the runner lock unless this window holds it already or was
// closed. ok says this window runs the autopilot.
func (r *Runner) claim() (ok bool, err error) {
	r.lockMu.Lock()
	defer r.lockMu.Unlock()
	switch {
	case r.closed:
		return false, nil
	case r.lock != nil:
		return true, nil
	}
	l, err := r.d.Store.ClaimRunner()
	if err != nil {
		if errors.Is(err, ErrRunnerHeld) {
			err = nil
		}
		return false, err
	}
	r.lock = l
	return true, nil
}

// holding reports whether this window still holds the runner lock (Close
// may have come during the round).
func (r *Runner) holding() bool { return r.Here() }

// Tick is one round. When a run is active and no other window runs it, this
// window takes the runner lock and: checks that the target's pane still runs
// the recorded agent, types the brief when it is due, stops the run at its
// time, at a fresh weekly hard stop or after ":autopilot off" (one wrap-up
// message; the pause at the hard stop), and nudges the target when it sits
// idle, within the limits. The typing and the pause happen outside the change
// lock; what the round decided is then merged with the file under it (an off
// written meanwhile by another window is kept). agents is what the poll found,
// by tmux pane id; only the target's pane is read.
func (r *Runner) Tick(ctx context.Context, agents map[string]Agent, cfg Config) Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cfg.HardCeiling <= 0 {
		cfg.HardCeiling = DefaultHardCeiling
	}
	var rep Report
	st, err := r.d.Store.Load()
	if err != nil {
		rep.Err = err
		return rep
	}
	rep.State = st
	if !st.Active() {
		r.release()
		return rep
	}
	rep.Active = true
	if here, err := r.claim(); !here {
		rep.Err = err
		return rep // another window runs it (or this one is quitting)
	}
	rep.Here = true
	s := st
	if r.unsaved != nil && r.unsaved.Run == st.Run {
		s = merge(*r.unsavedBase, *r.unsaved, st)
	}
	if s.Active() {
		r.step(ctx, &s, agents, cfg, &rep)
	}
	if reflect.DeepEqual(s, st) {
		r.unsaved, r.unsavedBase = nil, nil
		return rep
	}
	saved, err := r.d.Store.Change(func(cur *State) error {
		next := merge(st, s, *cur)
		if reflect.DeepEqual(next, *cur) {
			return errNoWrite
		}
		*cur = next
		return nil
	})
	if err != nil {
		base := st
		r.unsaved, r.unsavedBase = &s, &base
		rep.Err = fmt.Errorf("the autopilot's state could not be saved, so Arbor types nothing more until it can: %w", err)
		rep.State, rep.Active = s, s.Active()
		return rep
	}
	r.unsaved, r.unsavedBase = nil, nil
	rep.State, rep.Active = saved, saved.Active()
	if !saved.Active() {
		r.release()
	}
	return rep
}

func (r *Runner) release() {
	r.lockMu.Lock()
	defer r.lockMu.Unlock()
	r.lock.Release()
	r.lock = nil
}

// offWhy is the stop reason of ":autopilot off".
const offWhy = "the owner turned autopilot off"

// merge is what a round writes: ours (the round's result, worked out from
// base) laid over cur (the file now). Only ":autopilot off" changes a run
// besides the window that runs it, and it only moves the phase on, so when
// cur's phase is still base's the round's result is written as it is;
// otherwise the off is kept.
func merge(base, ours, cur State) State {
	if cur.Run != ours.Run || cur.Phase == base.Phase || ours.Phase == PhaseEnded {
		if cur.Run != ours.Run {
			return cur
		}
		return ours
	}
	switch {
	case cur.Phase == PhaseEnded && ours.Briefed.IsZero():
		return cur // off before the brief, and the brief was not typed
	case cur.Phase == PhaseEnded:
		// off ended it as still briefing, but this round typed the brief:
		// it gets its wrap-up.
		ours.Phase, ours.StopAt, ours.StopWhy, ours.Pause = PhaseStopping, cur.Ended, offWhy, false
	case cur.Phase == PhaseStopping && ours.Phase != PhaseStopping:
		ours.Phase, ours.StopAt, ours.StopWhy, ours.Pause, ours.PauseAt = PhaseStopping, cur.StopAt, cur.StopWhy, cur.Pause, cur.PauseAt
	}
	return ours
}

// step is one round's decisions on the run s (changed in place).
func (r *Runner) step(ctx context.Context, s *State, agents map[string]Agent, cfg Config, rep *Report) {
	now := r.now()
	if s.Run != r.run { // a new run: nothing remembered about the last one counts
		r.run, r.idleSince, r.lastTry, r.pauseTries, r.saidAsk, r.busySince, r.lastNote = s.Run, time.Time{}, time.Time{}, 0, false, time.Time{}, ""
		r.lastPRs, r.blindSince, r.blindSpans = now, time.Time{}, nil
	}
	panes, err := r.d.Panes(ctx)
	if err != nil {
		return // tmux could not be asked: nothing is decided this round
	}
	if !paneThere(panes, s.Target) {
		r.end(s, now, "its pane is gone or runs another process now (nothing else is ever typed into)", rep)
		return
	}
	ag, seen := agents[s.Target.Pane]
	if seen && changedAgent(s.Target, ag) {
		r.end(s, now, "another agent process or conversation runs in its pane now (nothing is typed into it)", rep)
		return
	}
	hardWhy, over, blind := r.limit(ctx, s, now, cfg, rep)
	if blind {
		r.blind(ctx, s, ag, now, hardWhy, rep)
		return
	}
	r.seeing(now)
	timeUp := !s.Until.IsZero() && !now.Before(s.Until)
	switch s.Phase {
	case PhaseBriefing:
		switch {
		case over:
			// Nothing was typed yet: the run ends and the agent is left as
			// it is (it has no brief, so nothing of autopilot's to stop).
			r.end(s, now, hardWhy+", before the brief could be typed (nothing was typed)", rep)
		case timeUp:
			r.end(s, now, "the stop time came before the brief could be typed", rep)
		case r.mayType(s, ag, seen, waitBusyBounded, now, rep):
			if !r.send(ctx, now, "the brief", s, Brief(*s), rep) {
				return
			}
			s.Phase, s.Briefed, s.LastAtBrief = PhaseOn, now, Fingerprint(ag.Last)
			r.typed() // the wrap-up gets a wait of its own
			rep.Notes = append(rep.Notes, "Autopilot on for "+s.Target.Name+": it has its brief")
		}
	case PhaseOn:
		r.askPRs(s, now)
		switch {
		case r.saidDone(s, ag):
			r.end(s, now, s.Target.Name+" said it is done ("+DoneMarker+")", rep)
		case over:
			s.Phase, s.StopAt, s.StopWhy, s.Pause, s.PauseAt = PhaseStopping, now, hardWhy, true, now
			r.stopping(ctx, s, ag, seen, now, hardWhy, over, rep)
		case timeUp:
			s.Phase, s.StopAt, s.StopWhy = PhaseStopping, now, "the stop time ("+s.UntilText()+") has come"
			r.stopping(ctx, s, ag, seen, now, hardWhy, over, rep)
		default:
			r.nudge(ctx, s, ag, seen, now, rep)
		}
	case PhaseStopping:
		r.askPRs(s, now)
		r.stopping(ctx, s, ag, seen, now, hardWhy, over, rep)
	case PhaseNone, PhaseEnded:
		// not active; Tick never calls step for these
	}
}

// askPRs asks for the run's pull requests to be looked at when the last ask
// is PRCheckEvery old.
func (r *Runner) askPRs(s *State, now time.Time) {
	if r.d.OnPRs == nil || now.Sub(r.lastPRs) < PRCheckEvery {
		return
	}
	r.lastPRs = now
	r.d.OnPRs(*s, false)
}

// hardStop is the weekly usage hard stop (the freshness rule is figureFresh):
// when the weekly figure is missing or old it runs the usage refresh,
// when one is due, and looks again. A figure that is still not fresh never
// stops anything.
func (r *Runner) hardStop(ctx context.Context, now time.Time, cfg Config, rep *Report) (float64, bool) {
	read := func() map[string]workspace.UsageFigure {
		if r.d.Usage == nil {
			return nil
		}
		f, _ := r.d.Usage()
		return f
	}
	used, fresh, over := WeeklyHardStop(read(), cfg.HardCeiling, now)
	if fresh || r.d.ClaimRefresh == nil || r.d.Refresh == nil {
		return used, over
	}
	if due, err := r.d.ClaimRefresh(now); err != nil || !due {
		return used, over
	}
	if err := r.d.Refresh(ctx); err != nil {
		rep.Notes = append(rep.Notes, "Autopilot: the usage refresh failed ("+common.CleanLine(err.Error(), 100)+")")
	}
	used, _, over = WeeklyHardStop(read(), cfg.HardCeiling, now)
	return used, over
}

func (r *Runner) limit(ctx context.Context, s *State, now time.Time, cfg Config, rep *Report) (string, bool, bool) {
	switch k := s.Target.Kind(); {
	case k.IsCodex():
		used, over := r.codexStop(ctx, now, cfg, rep)
		return fmt.Sprintf("Codex's weekly usage is %d%%, at or above the hard stop of %d%%", used, cfg.HardCeiling), over, false
	case k.IsOpenCode():
		spent, err := r.spent(ctx, s, now)
		if err != nil {
			return "OpenCode's spending can't be read (" + common.CleanLine(err.Error(), 100) + "), so the nightly cap can't be kept", false, true
		}
		return fmt.Sprintf("OpenCode spent $%.2f under autopilot in the last 24 hours, at or above the nightly cap of $%.2f", spent, cfg.SpendCap), spent >= cfg.SpendCap, false
	}
	used, over := r.hardStop(ctx, now, cfg, rep)
	return fmt.Sprintf("the weekly usage is %.0f%%, at or above the hard stop of %d%%", used, cfg.HardCeiling), over, false
}

const BlindFor = 2 * time.Minute

const BlindWithin = 10 * time.Minute

type blindSpan struct{ from, to time.Time }

func (r *Runner) seeing(now time.Time) {
	if !r.blindSince.IsZero() {
		r.blindSpans = append(r.blindSpans, blindSpan{r.blindSince, now})
		r.blindSince = time.Time{}
	}
}

func (r *Runner) blindTotal(now time.Time) time.Duration {
	from := now.Add(-BlindWithin)
	var total time.Duration
	add := func(a, b time.Time) {
		if a.Before(from) {
			a = from
		}
		if b.After(a) {
			total += b.Sub(a)
		}
	}
	var keep []blindSpan
	for _, sp := range r.blindSpans {
		if sp.to.After(from) {
			keep = append(keep, sp)
			add(sp.from, sp.to)
		}
	}
	r.blindSpans = keep
	if !r.blindSince.IsZero() {
		add(r.blindSince, now)
	}
	return total
}

func (r *Runner) blind(ctx context.Context, s *State, ag Agent, now time.Time, why string, rep *Report) {
	if r.blindSince.IsZero() {
		r.blindSince = now
		rep.Notes = append(rep.Notes, "Autopilot types nothing into "+s.Target.Name+" while "+why)
	}
	if r.blindTotal(now) < BlindFor {
		return
	}
	if s.Briefed.IsZero() {
		r.end(s, now, why+"; nothing was typed", rep)
		return
	}
	s.Pause = true
	if s.PauseAt.IsZero() {
		s.PauseAt = now
	}
	if s.Phase != PhaseStopping {
		s.Phase, s.StopAt, s.StopWhy = PhaseStopping, now, why
		r.finish(ctx, s, ag, now, "; no wrap-up was typed", rep)
		return
	}
	done := "; no wrap-up was typed, then "
	if !s.WrapSent.IsZero() {
		done = "; wrap-up message sent, then "
	}
	r.finish(ctx, s, ag, now, done+why, rep)
}

func (r *Runner) codexStop(ctx context.Context, now time.Time, cfg Config, rep *Report) (int, bool) {
	if r.d.CodexLimits == nil {
		return 0, false
	}
	if r.codexAt.IsZero() || now.Sub(r.codexAt) >= FreshFor || r.codexAt.After(now.Add(futureSlack)) {
		r.codexAt, r.codexWeek = now, nil
		l, err := r.d.CodexLimits(ctx)
		switch {
		case err != nil:
			if why := common.CleanLine(err.Error(), 100); why != r.codexErr {
				r.codexErr = why
				rep.Notes = append(rep.Notes, "Autopilot: Codex's usage could not be read ("+why+"); its hard stop waits for a figure")
			}
		default:
			if w := codexWeekOf(l); w != nil {
				r.codexWeek, r.codexErr = w, ""
			}
		}
	}
	w := r.codexWeek
	if w == nil || (!w.ResetsAt.IsZero() && w.ResetsAt.Before(now)) {
		return 0, false
	}
	return w.UsedPercent, w.UsedPercent >= cfg.HardCeiling
}

const codexWeekMinutes = 6 * 24 * 60

func codexWeekOf(l codexcli.Limits) *codexcli.Window {
	for _, w := range []*codexcli.Window{l.Secondary, l.Primary} {
		if w != nil && w.Minutes >= codexWeekMinutes {
			c := *w
			return &c
		}
	}
	if l.Secondary != nil && l.Secondary.Minutes == 0 {
		c := *l.Secondary
		return &c
	}
	return nil
}

func (r *Runner) spent(ctx context.Context, s *State, now time.Time) (float64, error) {
	s.SpendLog = recentSpends(s.SpendLog, now)
	if r.d.OpenCodeSpend == nil {
		return 0, errors.New("Arbor has no reader for OpenCode's costs")
	}
	costs, err := r.d.OpenCodeSpend(ctx, s.Target.Cwd)
	if err != nil {
		return 0, err
	}
	if !s.SpendBased {
		s.SpendBased, s.SpendSeen = true, map[string]float64{}
		for id, c := range costs {
			s.SpendSeen[id] = c
		}
		return SpentSince(s.SpendLog, now), nil
	}
	if s.SpendSeen == nil {
		s.SpendSeen = map[string]float64{}
	}
	d := 0.0
	for id, c := range costs {
		if c > s.SpendSeen[id] {
			d += c - s.SpendSeen[id]
			s.SpendSeen[id] = c
		}
	}
	if d > 0 {
		s.SpendLog = append(s.SpendLog, Spend{At: now, Dollars: d})
	}
	return SpentSince(s.SpendLog, now), nil
}

// paneThere reports whether the target's pane is still there, in its
// session, with the first process recorded at the start.
func paneThere(panes []Pane, t Target) bool {
	for _, p := range panes {
		if p.ID == t.Pane {
			return p.Session == t.Session && p.PID == t.PanePID
		}
	}
	return false
}

// changedAgent reports whether the pane now holds another Claude than the
// one the run was started for: another process, or another conversation.
func changedAgent(t Target, ag Agent) bool {
	return (t.ClaudePID > 0 && ag.PID > 0 && ag.PID != t.ClaudePID) ||
		(t.SessionID != "" && ag.SessionID != "" && ag.SessionID != t.SessionID)
}

// saidDone reports whether the agent's last message, a new one since the
// brief, says DoneMarker.
func (r *Runner) saidDone(s *State, ag Agent) bool {
	return ag.Last != "" && Fingerprint(ag.Last) != s.LastAtBrief && SaidDone(ag.Last)
}

// busyWait is how a message waits for a command the agent runs in the
// background.
type busyWait int

const (
	waitWhileBusy   busyWait = iota // a nudge: as long as it runs
	waitBusyBounded                 // the brief, the wrap-up of a time stop or off: at most BusyWait
	noBusyWait                      // the wrap-up at the hard stop: the pause follows soon anyway
)

// mayType reports whether anything may be typed this round: the last write
// worked, no try failed in the last RetryAfter, the poll lists the agent, and
// it waits neither on its own workers nor on a command it runs in the
// background (it would wake up on its own, maybe into a question). A nudge
// waits for a background command however long it runs; the brief and the
// wrap-up (must, true) wait at most BusyWait, then go in anyway when the
// agent sits idle at an empty input line (Send checks that), with a notice
// while they wait.
func (r *Runner) mayType(s *State, ag Agent, seen bool, wait busyWait, now time.Time, rep *Report) bool {
	switch {
	case !r.holding():
		return false // Arbor is quitting
	case r.unsaved != nil:
		return false
	case !r.lastTry.IsZero() && now.Sub(r.lastTry) < RetryAfter:
		return false
	case !seen || !ag.Listed:
		return false
	case ag.LiveWorkers > 0:
		return false
	}
	var busy []string
	if ag.Busy != nil {
		busy = ag.Busy()
	} else if r.d.Busy != nil && ag.PID > 0 {
		busy = r.d.Busy(ag.PID)
	}
	if len(busy) == 0 {
		r.busySince = time.Time{}
		return true
	}
	switch wait {
	case waitWhileBusy:
		return false
	case noBusyWait:
		return true
	case waitBusyBounded:
	}
	names := common.CleanLine(strings.Join(busy, ", "), 80)
	if r.busySince.IsZero() {
		r.busySince = now
		rep.Notes = append(rep.Notes, fmt.Sprintf("Autopilot: %s runs %s in the background; Arbor waits up to %s for it to end before it types", s.Target.Name, names, common.HumanAgo(BusyWait)))
	}
	if now.Sub(r.busySince) >= BusyWait {
		return true
	}
	rep.Waiting = "waiting for its background command (" + names + ") to end, at most until " + r.busySince.Add(BusyWait).Local().Format("15:04")
	return false
}

// failed notes a message that could not be typed; it is tried again after
// RetryAfter.
// The same reason again (the box still holds text, the agent is still busy)
// is not said again: one reason, one notice.
func (r *Runner) failed(now time.Time, what string, s *State, err error, rep *Report) {
	r.lastTry = now
	note := "Autopilot: " + what + " for " + s.Target.Name + " waits (" + common.CleanLine(err.Error(), 200) + ")"
	if note != r.lastNote {
		r.lastNote = note
		rep.Notes = append(rep.Notes, note)
	}
}

func (r *Runner) send(ctx context.Context, now time.Time, what string, s *State, text string, rep *Report) bool {
	err := r.d.Send(ctx, s.Target, text)
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrMaybeSent):
		rep.Notes = append(rep.Notes, "Autopilot: "+what+" for "+s.Target.Name+" may have been sent ("+common.CleanLine(err.Error(), 200)+"); Arbor does not type it again")
		return true
	}
	r.failed(now, what, s, err, rep)
	return false
}

// typed notes that a message went in: a later failure is said again.
func (r *Runner) typed() { r.lastNote, r.busySince = "", time.Time{} }

// nudge types the nudge when the agent has sat idle at its input line for
// IdleFor, no nudge came in the last NudgeEvery, and fewer than NudgeCap were
// typed in this run. An agent working, waiting on its workers or on a
// background command, or showing a question (needs-you) is not nudged.
func (r *Runner) nudge(ctx context.Context, s *State, ag Agent, seen bool, now time.Time, rep *Report) {
	idle := seen && ag.Listed && ag.State == "idle"
	if idle && ag.Unread {
		return
	}
	if !idle {
		r.idleSince = time.Time{}
		if seen && ag.Listed && ag.State == "needs-you" && !r.saidAsk {
			r.saidAsk = true
			rep.Notes = append(rep.Notes, "Autopilot: "+s.Target.Name+" waits on a question on its screen; Arbor never answers those, it only nudges at the input line")
		}
		return
	}
	r.saidAsk = false
	if r.idleSince.IsZero() {
		r.idleSince = now
	}
	since := r.idleSince
	for _, t := range []time.Time{s.Briefed, s.LastNudge} {
		if t.After(since) {
			since = t
		}
	}
	switch {
	case now.Sub(since) < IdleFor:
		return
	case s.Nudges >= NudgeCap:
		if !s.CapSaid {
			s.CapSaid = true
			rep.Notes = append(rep.Notes, fmt.Sprintf("Autopilot: %s had its %d nudges for this run; Arbor nudges it no more", s.Target.Name, NudgeCap))
		}
		return
	case !s.LastNudge.IsZero() && now.Sub(s.LastNudge) < NudgeEvery:
		return
	case !r.mayType(s, ag, seen, waitWhileBusy, now, rep):
		return
	}
	if !r.send(ctx, now, "a nudge", s, Nudge(*s), rep) {
		return
	}
	r.typed()
	s.Nudges++
	s.LastNudge = now
	r.idleSince = time.Time{}
	rep.Events = append(rep.Events, fmt.Sprintf("Autopilot nudged %s to decide for itself and keep going (%d of %d)", s.Target.Name, s.Nudges, NudgeCap))
}

// stopping types the one wrap-up message, then ends the run. It keeps trying
// until the message is typed, and the hard-stop watch stays on meanwhile: a
// hard stop that comes while the run waits to wrap up turns the stop into a
// pause. Once a pause is due, the wrap-up gets WrapWait to be typed and the
// agent WrapWait to finish it (or until it is idle again); then the agent is
// paused.
func (r *Runner) stopping(ctx context.Context, s *State, ag Agent, seen bool, now time.Time, hardWhy string, over bool, rep *Report) {
	if s.Briefed.IsZero() {
		r.end(s, now, s.StopWhy+", before the brief was typed (nothing was typed)", rep)
		return
	}
	if s.WrapSent.IsZero() {
		if over && !s.Pause {
			s.Pause, s.PauseAt = true, now
			s.StopWhy += "; then " + hardWhy
		}
		switch {
		case r.saidDone(s, ag):
			r.finish(ctx, s, ag, now, "; it had already said it is done", rep)
		case s.Pause && now.Sub(s.PauseAt) >= WrapWait:
			r.finish(ctx, s, ag, now, "; the wrap-up message could not be typed in time (the agent stayed busy or showed a question)", rep)
		case r.mayType(s, ag, seen, wrapWait(s), now, rep):
			if !r.send(ctx, now, "the wrap-up message", s, WrapUp(*s), rep) {
				return
			}
			r.typed()
			s.WrapSent = now
			if !s.Pause {
				r.end(s, now, s.StopWhy+"; wrap-up message sent", rep)
				return
			}
			rep.Notes = append(rep.Notes, "Autopilot: wrap-up sent to "+s.Target.Name+"; Arbor pauses it when it finishes")
		}
		return
	}
	// The hard stop's pause waits for the wrap-up to be done.
	idleAgain := seen && ag.Listed && ag.State == "idle" && !ag.Unread && now.Sub(s.WrapSent) >= time.Minute
	if idleAgain || r.saidDone(s, ag) || now.Sub(s.WrapSent) >= WrapWait {
		r.finish(ctx, s, ag, now, "; wrap-up message sent", rep)
	}
}

// wrapWait is how the wrap-up waits for a background command: at the hard
// stop not at all (the pause follows within WrapWait anyway), otherwise at
// most BusyWait.
func wrapWait(s *State) busyWait {
	if s.Pause {
		return noBusyWait
	}
	return waitBusyBounded
}

// finish ends a stopping run, pausing the agent first at the hard stop. A
// pause that fails is tried again on the next rounds, PauseTries in all.
func (r *Runner) finish(ctx context.Context, s *State, ag Agent, now time.Time, why string, rep *Report) {
	if !s.Pause {
		r.end(s, now, s.StopWhy+why, rep)
		return
	}
	if s.Target.Outside {
		r.end(s, now, s.StopWhy+why+"; not paused, because Arbor did not start this agent", rep)
		return
	}
	if !r.holding() {
		return // Arbor is quitting: the window that runs it next pauses it
	}
	pause := func() error { return r.d.Pause(ctx, s.Target.Session, s.Target.Pane, s.Target.PanePID) }
	if r.d.PauseAgent != nil {
		pause = func() error { return r.d.PauseAgent(ctx, s.Target) }
	}
	if err := pause(); err != nil {
		r.pauseTries++
		if r.pauseTries < PauseTries {
			rep.Notes = append(rep.Notes, "Autopilot: could not pause "+s.Target.Name+" yet ("+common.CleanLine(err.Error(), 100)+")")
			return
		}
		r.end(s, now, s.StopWhy+why+"; it could not be paused ("+common.CleanLine(err.Error(), 100)+")", rep)
		return
	}
	resume := ag.SessionID
	if resume == "" {
		resume = s.Target.SessionID
	}
	s.Resume = resume
	rep.Paused = &Paused{Session: s.Target.Session, Pane: s.Target.Pane, PID: s.Target.PanePID, Resume: resume}
	note := "; paused (w on its row resumes it"
	if resume != "" && s.Target.Kind().IsClaudeCode() {
		note += ", or claude --resume " + resume + " in " + s.Target.Cwd
	}
	r.end(s, now, s.StopWhy+why+note+")", rep)
}

// end ends the run with one daily-log line.
func (r *Runner) end(s *State, now time.Time, why string, rep *Report) {
	s.Phase, s.Ended, s.EndWhy = PhaseEnded, now, why
	if r.d.OnPRs != nil && !s.Briefed.IsZero() {
		r.d.OnPRs(*s, true) // the agent was briefed, so it may have opened pull requests
	}
	rep.Events = append(rep.Events, "Autopilot stopped for "+s.Target.Name+": "+why)
}
