package agentsview

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const turnOwn, turnHelper = "ses_own", "ses_helper"

type endsRig struct {
	t      *testing.T
	m      *State
	ws     *workspace.Workspace
	start  time.Time
	pane   CodexPane
	file   string
	events []common.AgentEvent
}

func newEndsRig(t *testing.T, ws *workspace.Workspace) *endsRig {
	t.Helper()
	m, h, _, _ := newState(t)
	if ws != nil {
		h.ws = ws
	}
	r := &endsRig{t: t, m: m, ws: h.ws, start: time.Now().Truncate(time.Second).Add(-time.Hour), pane: ocPane(CodexIdle)}
	r.pane.proc = eventsPane
	r.file = r.line(-time.Minute, "begin")
	m.EnableNotify(notify.New())
	m.notify.StartedAt = time.Now().Add(-time.Hour)
	m.AddListener(func(evs []common.AgentEvent) { r.events = append(r.events, evs...) })
	return r
}

func (r *endsRig) line(at time.Duration, said string) string {
	f := strings.Fields(said)
	text := fmt.Sprintf("{\"v\":1,\"pid\":%d,\"at\":%d,\"event\":%q", eventsReporter, r.start.Add(at).UnixMilli(), f[0])
	for i, key := range []string{"session", "parent", "id"} {
		if len(f) > i+1 && f[i+1] != "-" {
			text += fmt.Sprintf(",%q:%q", key, f[i+1])
		}
	}
	return text + "}\n"
}

func (r *endsRig) says(at time.Duration, said ...string) {
	for i, s := range said {
		r.file += r.line(at+time.Duration(i)*300*time.Millisecond, s)
	}
}

func (r *endsRig) look(at time.Duration, state CodexState, change func(*CodexPane)) string {
	r.t.Helper()
	if r.file != "" {
		putEvents(r.t, r.ws, "oc", r.file)
	}
	p := r.pane
	p.State = state
	session := turnOwn
	if change != nil {
		change(&p)
	}
	if p.shownFrom != "" {
		session = p.shownFrom
	}
	panes := []CodexPane{p}
	now := r.start.Add(at)
	takeOwnEvents(context.Background(), eventsDesk(false), r.ws, panes, func(string) string { return session }, func() time.Time { return now })
	r.events, r.m.agents.Now = nil, func() time.Time { return now }
	r.m.handlePoll(ClaudePollMsg{At: now, Tmux: tmuxResult{Ok: true, Live: map[string]bool{"oc": true}}, Codex: CodexResult{Ok: true}, OpenCode: CodexResult{Ok: true, Panes: panes}, Basic: CodexResult{Ok: true}})
	var words []string
	for _, ev := range r.events {
		words = append(words, strings.TrimPrefix(ev.Text, "oc "))
	}
	return strings.Join(words, "+")
}

func nobodyKnows(p *CodexPane) { p.shownFrom = turnOwn }

func limitBox(p *CodexPane) { p.unreported, p.State = true, CodexNeedsYou }

func TestATurnNoLookSawIsSaidOnce(t *testing.T) {
	type look struct {
		says   []string
		screen CodexState
		change func(*CodexPane)
		want   string
	}
	idle := look{screen: CodexIdle}
	for name, looks := range map[string][]look{
		"it failed at once":                    {idle, {says: []string{"started ses_own", "failed ses_own"}, want: "failed"}, idle, idle},
		"the first message of a new session":   {idle, {says: []string{"made ses_own", "started ses_own", "failed ses_own"}, want: "failed"}, idle, idle},
		"it finished at once":                  {idle, {says: []string{"started ses_own", "finished ses_own"}, want: "finished"}, idle, idle},
		"a notice hides which session it is":   {idle, {says: []string{"started ses_own", "failed ses_own"}, screen: CodexStarting, change: nobodyKnows}, {screen: CodexStarting, change: nobodyKnows}, {want: "failed"}, idle},
		"the limit box came with it":           {idle, {says: []string{"started ses_own", "failed ses_own"}, change: limitBox, want: "needs you"}, {change: limitBox}, idle, idle},
		"one turn, then another":               {idle, {says: []string{"started ses_own", "failed ses_own"}, want: "failed"}, {says: []string{"started ses_own", "finished ses_own"}, want: "finished"}, idle},
		"two turns between two looks":          {idle, {says: []string{"started ses_own", "failed ses_own", "started ses_own", "finished ses_own"}, want: "failed+finished"}, idle},
		"the next turn already works":          {idle, {says: []string{"started ses_own", "failed ses_own", "started ses_own"}, want: "failed"}, {says: []string{"finished ses_own"}, want: "finished"}, idle},
		"it was seen at work":                  {idle, {says: []string{"started ses_own"}}, {says: []string{"finished ses_own"}, want: "finished"}, idle, idle},
		"the person stopped it":                {idle, {says: []string{"started ses_own", "stopped ses_own"}}, idle},
		"the reporter begins again":            {idle, {says: []string{"started ses_own", "finished ses_own"}, want: "finished"}, {says: []string{"over", "begin"}}, idle, idle},
		"it ended before the first look":       {{says: []string{"started ses_own", "failed ses_own"}}, idle, idle},
		"a helper's turn":                      {idle, {says: []string{"made ses_helper ses_own", "started ses_helper", "finished ses_helper"}}, idle, idle},
		"it ended while its helper worked":     {idle, {says: []string{"started ses_own", "made ses_helper ses_own", "started ses_helper", "finished ses_own", "finished ses_helper"}}, {want: "finished"}, idle},
		"it goes on after its helper":          {idle, {says: []string{"started ses_own", "made ses_helper ses_own", "started ses_helper", "finished ses_own"}}, {says: []string{"finished ses_helper", "started ses_own", "finished ses_own"}, want: "finished"}, idle},
		"the helper's own screen is on show":   {idle, {says: []string{"made ses_helper ses_own", "started ses_helper", "finished ses_helper"}, change: func(p *CodexPane) { p.shownFrom, p.shown = turnOwn, turnHelper }}, idle},
		"the screen said it already":           {idle, {says: []string{"started ses_own"}, screen: CodexWorking, change: nobodyKnows}, {says: []string{"finished ses_own"}, change: nobodyKnows}, {change: nobodyKnows, want: "finished"}, idle, idle},
		"the screen saw it, the file ended it": {idle, {says: []string{"started ses_own"}, screen: CodexWorking, change: nobodyKnows}, {says: []string{"finished ses_own"}, want: "finished"}, idle, idle},
		"it asked, was answered and finished":  {idle, {says: []string{"started ses_own", "asked ses_own - per_1"}, want: "needs you"}, {says: []string{"answered ses_own - per_1", "finished ses_own"}, want: "finished"}, idle},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEndsRig(t, nil)
			for i, l := range looks {
				at := time.Duration(i) * 5 * time.Second
				r.says(at-4*time.Second, l.says...)
				if l.screen == "" {
					l.screen = CodexIdle
				}
				if got := r.look(at, l.screen, l.change); got != l.want {
					t.Errorf("look %d says %q, want %q", i+1, got, l.want)
				}
			}
		})
	}
}

func TestAFreshFailureWaitsForTheLimitBox(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*CodexPane)
		want   string
	}{"no box": {nil, "failed"}, "a box": {limitBox, "needs you"}} {
		r := newEndsRig(t, nil)
		r.look(0, CodexIdle, nil)
		r.says(4*time.Second, "started ses_own", "failed ses_own")
		if got := r.look(4500*time.Millisecond, CodexIdle, nil); got != "" {
			t.Errorf("%s: said %q before the box could show", name, got)
		}
		if got := r.look(8*time.Second, CodexIdle, c.change); got != c.want {
			t.Errorf("%s: said %q, want %q", name, got, c.want)
		}
		if got := r.look(11*time.Second, CodexIdle, nil); got != "" {
			t.Errorf("%s: said %q again", name, got)
		}
	}
}

func TestATurnThatEndedLongAgoIsNotSaid(t *testing.T) {
	r := newEndsRig(t, nil)
	r.look(0, CodexIdle, nil)
	r.says(time.Second, "started ses_own", "failed ses_own")
	for at := 5 * time.Second; at < 5*time.Minute; at += time.Minute {
		if got := r.look(at, CodexIdle, nobodyKnows); got != "" {
			t.Fatalf("said %q while nobody knew the session", got)
		}
	}
	if got := r.look(6*time.Minute, CodexIdle, nil); got != "" {
		t.Errorf("said %q minutes later", got)
	}
	r = newEndsRig(t, nil)
	r.look(0, CodexIdle, nil)
	r.says(time.Second, "started ses_own", "failed ses_own")
	if got := r.look(5*time.Minute, CodexIdle, nil); got != "failed" {
		t.Errorf("a slow look says %q", got)
	}
}

func TestWithoutItsFileNothingChanges(t *testing.T) {
	for name, file := range map[string]string{"no file": "", "a damaged one": "rubbish\n"} {
		r := newEndsRig(t, nil)
		r.file = file
		var got []string
		for i, s := range []CodexState{CodexIdle, CodexWorking, CodexIdle, CodexIdle, CodexIdle} {
			got = append(got, r.look(time.Duration(i)*3*time.Second, s, nil))
		}
		if strings.Join(got, ",") != ",,,finished," {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAnUnseenTurnReachesTheBellAndRecentOnce(t *testing.T) {
	r := newEndsRig(t, nil)
	other := newEndsRig(t, r.ws)
	other.start, other.pane = r.start, r.pane
	for i, want := range []int{0, 1, 2} {
		at := time.Duration(i) * 5 * time.Second
		if i > 0 {
			r.says(at-4*time.Second, "started ses_own", "failed ses_own")
		}
		other.file = r.file
		for _, w := range []*endsRig{r, other} {
			before := len(w.m.notify.Pending)
			said := w.look(at, CodexIdle, nil)
			if (said == "failed") != (i > 0) || len(w.m.notify.Pending)-before != min(i, 1) {
				t.Errorf("look %d: said %q, bell %+v", i+1, said, w.m.notify.Pending)
			}
			for _, done := range recordsOf(t, w.m) {
				if done.Err != nil || done.Rec.HowItEnded != workspace.EndedFailed {
					t.Errorf("record %+v", done)
				}
			}
			w.m.history.Pending = nil
		}
		recs, err := r.ws.ReadHistory(r.m.HistoryNow().Format(workspace.DayLayout))
		if err != nil || len(recs) != want {
			t.Errorf("look %d: %d records, want %d (%v)", i+1, len(recs), want, err)
		}
	}
}

func TestAnUnseenTurnArborAskedForIsNotSaid(t *testing.T) {
	for name, asks := range map[string]func(r *endsRig){
		"its first message after a start": func(r *endsRig) { r.m.starts.greets("oc", time.Now()) },
		"the wrap-up of a close": func(r *endsRig) {
			now := r.start.Add(5 * time.Second)
			if err := r.ws.ClaimClose("p/oc", workspace.CloseClaim{Token: "c", Session: "oc", Pane: "%5", Until: now.Add(time.Minute)}, now); err != nil {
				t.Fatal(err)
			}
		},
	} {
		r := newEndsRig(t, nil)
		r.look(0, CodexIdle, nil)
		asks(r)
		r.says(time.Second, "started ses_own", "finished ses_own")
		if got := r.look(5*time.Second, CodexIdle, nil); got != "" {
			t.Errorf("%s: said %q", name, got)
		}
	}
}
