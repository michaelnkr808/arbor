package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests use the fake tmux (its capture-pane prints one file) and a clock
// they move by hand. They never touch a real tmux server or session.

// ---- the agentsview.Fingerprint ----

func TestFingerprintIgnoresSpinnerCountersAndTheStatusLine(t *testing.T) {
	base := "Reading the repository\nedited main.go\n"
	same := []string{
		base + "⠋ Thinking… (3s · esc to interrupt)\n",
		base + "⠙ Pondering… (4s · ↓ 1.2k tokens · esc to interrupt)\n",
		base + "✻ Cogitating… (125s · ↓ 90.1k tokens · esc to interrupt)\n",
		base, // no status line at all
		base + "\n\n",
	}
	want := agentsview.Fingerprint(same[0])
	for i, f := range same {
		if got := agentsview.Fingerprint(f); got != want {
			t.Errorf("screen %d changed the agentsview.Fingerprint", i)
		}
	}
	// A spinner frame and a counter on an ordinary line also do not count.
	a := agentsview.Fingerprint(base + "◐ building 7 / 12   elapsed 00:41\n")
	b := agentsview.Fingerprint(base + "◓ building 8 / 12   elapsed 01:02\n")
	if a != b {
		t.Error("a spinner frame and a counter changed the agentsview.Fingerprint")
	}
}

func TestFingerprintNoticesRealOutput(t *testing.T) {
	a := "edited main.go\n⠋ Thinking… (3s · esc to interrupt)\n"
	for name, b := range map[string]string{
		"a new line":        "edited main.go\nran the tests\n⠋ Thinking… (3s · esc to interrupt)\n",
		"changed words":     "edited util.go\n⠋ Thinking… (3s · esc to interrupt)\n",
		"an error appeared": "edited main.go\nerror: build failed\n⠋ Thinking… (3s · esc to interrupt)\n",
	} {
		if agentsview.Fingerprint(a) == agentsview.Fingerprint(b) {
			t.Errorf("%s did not change the agentsview.Fingerprint", name)
		}
	}
}

func TestQuietAgeWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                               "0m",
		23*time.Minute + 59*time.Second: "23m",
		60 * time.Minute:                "1h00m",
		65 * time.Minute:                "1h05m",
		135 * time.Minute:               "2h15m",
	} {
		if got := agentsview.QuietAge(d); got != want {
			t.Errorf("agentsview.QuietAge(%v) = %q, want %q", d, got, want)
		}
	}
}

// ---- the timer, through real polls ----

// quietDesk is a notifications desk with two Claude agents in tmux, a screen
// the test controls, and a clock it moves.
type quietDesk struct {
	*notifyDesk
	capture string
}

const quietThreshold = 20 * time.Minute

func newQuietDesk(t *testing.T) *quietDesk {
	t.Helper()
	d := &quietDesk{notifyDesk: newNotifyDesk(t)}
	d.capture = filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv("FAKE_TMUX_CAPTURE", d.capture)
	d.screen("edited main.go\n⠋ Thinking… (3s · esc to interrupt)\n")
	d.hostInTmux("arbor-live-one", 400, 500)
	d.hostInTmux("arbor-live-two", 600, 700)
	d.working("working", "working")
	d.m.agents.Inner().QuietAfter = quietThreshold
	d.m.agents.Inner().Now = func() time.Time { return d.now }
	// The cursor on the project's heading: the preview reads no pane, so
	// every capture is the quiet check's.
	d.m.agents.SetCursorKey("head:" + d.a.ID)
	return d
}

// screen is what every pane shows from now on.
func (d *quietDesk) screen(text string) {
	if err := os.WriteFile(d.capture, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

// working lists the two agents with these states.
func (d *quietDesk) working(one, two string) {
	status := func(state string) string {
		if state == "working" {
			return "busy"
		}
		return state
	}
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, one, status(one)),
		interactive("i0000002", "y", d.a.Path, 700, two, status(two)),
	)
}

// quietPoll runs one poll that is a quiet check, after the clock moved by gap.
func (d *quietDesk) quietPoll(t *testing.T, gap time.Duration) {
	t.Helper()
	d.now = d.now.Add(gap)
	d.m.agents.Inner().PollCount = 1 // the next poll is number 2: a quiet check
	d.pollAndSend(t)
}

func (d *quietDesk) state(t *testing.T, name string) string {
	t.Helper()
	for _, r := range d.m.agents.AgentRows() {
		if r.Name == name {
			return r.State
		}
	}
	t.Fatalf("no row %q in %v", name, rowNames(d.m))
	return ""
}

func (d *quietDesk) captureCalls(t *testing.T) int { return len(d.tmuxCallsNamed(t, "capture-pane")) }

func TestQuietAppearsAtTheThresholdAndNotifiesOnce(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0) // first sight: the agentsview.Fingerprint is taken, the timer starts
	if got := d.state(t, "arbor-live-one"); got != "working" {
		t.Fatalf("state at the start = %q", got)
	}
	d.screen("edited main.go\n⠙ Thinking… (140s · esc to interrupt)\n") // only the spinner moved
	d.quietPoll(t, quietThreshold-time.Minute)
	if got := d.state(t, "arbor-live-one"); got != "working" {
		t.Errorf("one minute short of the threshold: %q", got)
	}
	d.quietPoll(t, time.Minute) // exactly the threshold
	if got := d.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Errorf("at the threshold: %q, want quiet 20m", got)
	}
	var row agentsview.Row
	for _, r := range d.m.agents.AgentRows() {
		if r.Name == "arbor-live-one" {
			row = r
		}
	}
	if !row.Warn || row.Rank != agentsview.RankQuiet {
		t.Errorf("a quiet row is not marked: warn %v rank %d", row.Warn, row.Rank)
	}
	want := []string{script("arbor-live-one has been quiet for 20 min"), script("arbor-live-two has been quiet for 20 min")}
	if got := d.alerts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v, want %v", got, want)
	}
	d.quietPoll(t, 5*time.Minute) // still quiet: the word grows, no second notification
	if got := d.state(t, "arbor-live-one"); got != "quiet 25m" {
		t.Errorf("later: %q, want quiet 25m", got)
	}
	if got := d.alerts(t); len(got) != 2 {
		t.Errorf("the same spell notified again: %v", got)
	}
}

func TestQuietClearsOnNewOutputAndAnotherSpellNotifiesAgain(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	if got := d.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Fatalf("not quiet: %q", got)
	}
	d.screen("edited main.go\nran the tests: all passed\n")
	d.quietPoll(t, time.Minute)
	if got := d.state(t, "arbor-live-one"); got != "working" {
		t.Errorf("after new output: %q, want working", got)
	}
	d.quietPoll(t, quietThreshold)
	if got := d.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Errorf("second spell: %q", got)
	}
	if got := len(d.alerts(t)); got != 4 { // two agents, two spells
		t.Errorf("%d notifications, want 4: %v", got, d.alerts(t))
	}
}

func TestQuietClearsWhenTheStateLeavesWorking(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	d.working("working", "idle")
	d.quietPoll(t, time.Minute) // a poll with no agentsview.Fingerprint for the idle agent still clears it
	if got := d.state(t, "arbor-live-two"); got != "idle" {
		t.Errorf("state = %q, want idle", got)
	}
	if _, kept := d.m.agents.Inner().Quiet["arbor-live-two"]; kept {
		t.Error("the idle agent's agentsview.Fingerprint was kept")
	}
	// Back to working: a fresh spell, not the old one.
	d.working("working", "working")
	d.quietPoll(t, time.Minute)
	if got := d.state(t, "arbor-live-two"); got != "working" {
		t.Errorf("after coming back: %q, want working", got)
	}
	// The mark is cleared between quiet checks too (a poll that does not capture).
	d.working("idle", "working")
	d.now = d.now.Add(time.Minute)
	d.m.agents.Inner().PollCount = 2 // the next poll is number 3: no capture
	d.pollAndSend(t)
	if got := d.state(t, "arbor-live-one"); got != "idle" {
		t.Errorf("state = %q, want idle", got)
	}
}

func TestQuietCheckRunsEveryOtherPollAndZeroTurnsItOff(t *testing.T) {
	d := newQuietDesk(t)
	d.m.agents.Inner().PollCount = 0
	for i := 0; i < 4; i++ {
		d.pollAndSend(t)
	}
	if got := d.captureCalls(t); got != 4 { // polls 2 and 4, two agents each
		t.Errorf("%d captures over 4 polls, want 4", got)
	}

	off := newQuietDesk(t)
	off.m.agents.Inner().QuietAfter = 0 // the test settings' quiet minutes are 0 too, so the check is off
	off.m.agents.Inner().PollCount = 0
	for i := 0; i < 4; i++ {
		off.pollAndSend(t)
	}
	if got := off.captureCalls(t); got != 0 {
		t.Errorf("%d captures with the check off", got)
	}
}

func TestQuietZeroInTheSettingTurnsItOffAndTheSettingIsUsed(t *testing.T) {
	m := newDeskEnv(t).m
	if m.agents.QuietAfter() != 0 {
		t.Error("with the test settings' 0 minutes the check should be off")
	}
	s := keys.DefaultSettings()
	m.keys = newKeySetup(&settingsview.State{Settings: s})
	if got := m.agents.QuietAfter(); got != 20*time.Minute {
		t.Errorf("default = %v, want 20m", got)
	}
	m.keys.Settings.QuietMinutes = 0
	if got := m.agents.QuietAfter(); got != 0 {
		t.Errorf("0 = %v, want off", got)
	}
	m.keys.Settings.QuietMinutes = 30
	if got := m.agents.QuietAfter(); got != 30*time.Minute {
		t.Errorf("30 = %v", got)
	}
}

func TestAQuietRowKeepsItsPlace(t *testing.T) {
	d := newQuietDesk(t)
	d.hostInTmux("arbor-live-three", 800, 900)
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, "working", "busy"),
		blockedInteractive("i0000003", d.a.Path, 900),
	)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold) // agent one is quiet
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, "working", "busy"),
		interactive("i0000002", "y", d.a.Path, 700, "working", "busy"), // just started working
		blockedInteractive("i0000003", d.a.Path, 900),
	)
	d.quietPoll(t, time.Minute)
	var order []string
	for _, r := range d.m.agents.AgentRows() {
		if !r.Header {
			order = append(order, r.Name+" | "+r.State)
		}
	}
	want := []string{"arbor-live-one | quiet 21m", "arbor-live-three | needs you", "arbor-live-two | working"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestQuietNoticeHonoursMutesAndItsOwnSwitch(t *testing.T) {
	d := newQuietDesk(t)
	if _, err := d.ws.SetMuted("arbor-live-one", true); err != nil {
		t.Fatal(err)
	}
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("arbor-live-two has been quiet for 20 min")}) {
		t.Errorf("muted agent was announced, or the other was not: %v", got)
	}
	if got := d.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Errorf("a muted agent still shows quiet: %q", got)
	}

	// The quiet switch off: the mark stays, the notice does not come.
	d2 := newQuietDesk(t)
	cfg := d2.m.agents.Notify().Cfg
	cfg.QuietNotices = false
	if err := d2.ws.SaveNotify(cfg); err != nil {
		t.Fatal(err)
	}
	d2.quietPoll(t, 0)
	d2.quietPoll(t, quietThreshold)
	if got := d2.alerts(t); len(got) != 0 {
		t.Errorf("quiet notices are off but sent %v", got)
	}
	if got := d2.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Errorf("the mark should stay: %q", got)
	}
}

// ---- which panes are read ----

func TestOnlyWorkingTmuxAgentsAreCaptured(t *testing.T) {
	d := newQuietDesk(t)
	d.hostInTmux("arbor-live-three", 800, 900)
	d.hostInTmux("arbor-live-four", 1000, 1100)
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, "working", "busy"),               // read
		interactive("i0000002", "y", d.a.Path, 700, "idle", "idle"),                  // idle: not read
		blockedInteractive("i0000003", d.a.Path, 900),                                // needs you: only its question is read
		interactive("i0000004", "z", d.a.Path, 1100, "done", "idle"),                 // done: not read
		interactive("i0000005", "plain-terminal", d.a.Path, 1300, "working", "busy"), // not in tmux: not read
		working("bg000001", "arbor-bg", d.a.Path),                                    // --bg: not read
	)
	d.quietPoll(t, 0)
	var got []string
	for _, c := range d.tmuxCallsNamed(t, "capture-pane") {
		got = append(got, strings.Join(c, " "))
	}
	want := []string{
		"capture-pane -p -J -t %400 -S -60", // the quiet watch: the pane the agent runs in, not the session
		"capture-pane -p -t %800 -S -60",    // the waiting agent's question, for its next alert
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("captures = %q, want %q", got, want)
	}
	if len(d.m.agents.Inner().Quiet) != 1 {
		t.Errorf("fingerprints kept for %v", d.m.agents.Inner().Quiet)
	}
}

func TestQuietTargetsPickWorkingCodexPanesByIDAndNotClaudeHosts(t *testing.T) {
	panes := []agentsview.CodexPane{
		{Name: "codex-working", State: agentsview.CodexWorking, PaneID: "%4"},
		{Name: "codex-idle", State: agentsview.CodexIdle, PaneID: "%5"},
		{Name: "codex-asking", State: agentsview.CodexNeedsYou, PaneID: "%6"},
		{Name: "codex-starting", State: agentsview.CodexStarting, PaneID: "%7"},
		{Name: "hosts-claude", State: agentsview.CodexWorking, PaneID: "%8"},
	}
	got := agentsview.QuietTargets(nil, map[string]string{"i1": "hosts-claude"}, nil, "", "", panes)
	want := []agentsview.QuietTarget{{Name: "codex-working", PaneID: "%4"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

func TestCodexAgentGoesQuietAndSortsUnderNeedsYou(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one", "codex-two")
	e.setPanes(
		codexPaneLine("codex-one", e.a.Path),
		"codex-two\t%2\tcodex\t"+e.a.Path+"\t1700000000\t/usr/bin/env -u CODEX_API_KEY codex",
	)
	e.listing()
	setCapture(t, workingScreen)
	now := time.Now()
	e.m.agents.Inner().Now = func() time.Time { return now }
	e.m.agents.Inner().QuietAfter = quietThreshold

	poll := func(gap time.Duration) {
		now = now.Add(gap)
		e.m.agents.Inner().PollCount = 1
		e.poll(t)
	}
	poll(0)
	poll(quietThreshold)
	for _, name := range []string{"codex-one", "codex-two"} {
		row := codexRowNamed(t, e.m, name)
		if row.State != "quiet 20m" || !row.Warn || row.Rank != agentsview.RankQuiet {
			t.Errorf("%s row = %+v rank %d", name, row.AgentRow, row.Rank)
		}
	}
	var byID []string
	for _, c := range e.tmuxCallsNamed(t, "capture-pane") {
		byID = append(byID, strings.Join(c, " "))
	}
	if len(byID) == 0 || !strings.Contains(byID[len(byID)-1], "-J") || !strings.Contains(strings.Join(byID, "\n"), "-J -t %1 -S -60") {
		t.Errorf("the quiet read should name the pane id: %q", byID)
	}
	// New output clears it.
	setCapture(t, workingScreen+"\n• Edited main.go\n")
	poll(time.Minute)
	if row := codexRowNamed(t, e.m, "codex-one"); row.State != "working" {
		t.Errorf("after new output: %q", row.State)
	}
}

// ---- the fan-out ----

func TestEventsGoToEveryListenerInOrder(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	var first, second [][]common.AgentEvent
	var order []string
	d.m.agents.AddListener(func(ev []common.AgentEvent) { first = append(first, ev); order = append(order, "first") })
	d.m.agents.AddListener(func(ev []common.AgentEvent) { second = append(second, ev); order = append(order, "second") })
	d.pollAndSend(t) // nothing to compare with
	if len(first) != 0 || len(second) != 0 {
		t.Fatalf("listeners heard of the first poll: %v %v", first, second)
	}
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(first) != 1 || len(second) != 1 || !reflect.DeepEqual(first[0], second[0]) {
		t.Fatalf("listeners heard %v and %v", first, second)
	}
	if ev := first[0]; len(ev) != 1 || ev[0].Kind != common.EventNeedsYou || ev[0].Text != "arbor-live-one needs you" || ev[0].Tmux != "arbor-live-one" {
		t.Errorf("event = %+v", ev)
	}
	if !reflect.DeepEqual(order, []string{"first", "second"}) {
		t.Errorf("order = %v", order)
	}
	// The notifications are the first listener and still did their part.
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("arbor-live-one needs you")}) {
		t.Errorf("notifications = %v", got)
	}
}

func TestEventKindsSayWhatHappened(t *testing.T) {
	snap := func(state claudecode.State) common.AgentSnap {
		return common.AgentSnap{Name: "a", Tmux: "a", State: state}
	}
	codex := func(state claudecode.State) common.AgentSnap { s := snap(state); s.Codex = true; return s }
	kind := func(prev, next common.AgentSnap) common.EventKind {
		evs := agentsview.DiffAgents(common.AgentSet{"a": prev}, common.AgentSet{"a": next})
		if len(evs) != 1 {
			t.Fatalf("events = %v", evs)
		}
		return evs[0].Kind
	}
	for name, c := range map[string]struct {
		got  common.EventKind
		want common.EventKind
	}{
		"needs you":       {kind(snap(claudecode.StateWorking), snap(claudecode.StateNeedsYou)), common.EventNeedsYou},
		"done":            {kind(snap(claudecode.StateWorking), snap(claudecode.StateDone)), common.EventFinished},
		"stopped":         {kind(snap(claudecode.StateWorking), snap(claudecode.StateStopped)), common.EventEnded},
		"codex needs you": {kind(codex(claudecode.StateWorking), codex(claudecode.StateNeedsYou)), common.EventNeedsYou},
		"codex finished":  {kind(codex(claudecode.StateWorking), codex(claudecode.StateIdle)), common.EventFinished},
	} {
		if c.got != c.want {
			t.Errorf("%s: kind %d, want %d", name, c.got, c.want)
		}
	}
	gone := agentsview.DiffAgents(common.AgentSet{"a": snap(claudecode.StateWorking)}, common.AgentSet{})
	if len(gone) != 1 || gone[0].Kind != common.EventEnded {
		t.Errorf("a vanished agent = %v", gone)
	}
}

func TestListenersAreRegisteredAtConstruction(t *testing.T) {
	d := newDeskEnv(t)
	if len(d.m.agents.Listeners()) != 3 {
		t.Errorf("%d listeners at construction, want the notifications, the history and the hooks", len(d.m.agents.Listeners()))
	}
}

// ---- review fixes ----

func TestRaisingTheThresholdMidSpellClearsTheMarkAndNotifiesAgainLater(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	if got := d.state(t, "arbor-live-one"); got != "quiet 20m" {
		t.Fatalf("not quiet: %q", got)
	}
	d.m.agents.Inner().QuietAfter = 60 * time.Minute // the setting was raised
	d.quietPoll(t, time.Minute)
	if got := d.state(t, "arbor-live-one"); got != "working" {
		t.Errorf("after raising the threshold: %q, want working", got)
	}
	d.quietPoll(t, 39*time.Minute) // 60 minutes since the last change
	if got := d.state(t, "arbor-live-one"); got != "quiet 1h00m" {
		t.Errorf("at the new threshold: %q", got)
	}
	want := []string{
		script("arbor-live-one has been quiet for 20 min"), script("arbor-live-two has been quiet for 20 min"),
		script("arbor-live-one has been quiet for 60 min"), script("arbor-live-two has been quiet for 60 min"),
	}
	if got := d.alerts(t); !reflect.DeepEqual(got, want) {
		t.Errorf("notifications = %v, want %v", got, want)
	}
}

func TestEachListenerIsCalledOnceAPollWithAllItsEvents(t *testing.T) {
	d := newQuietDesk(t)
	var calls [][]common.AgentEvent
	d.m.agents.AddListener(func(ev []common.AgentEvent) { calls = append(calls, ev) })
	d.quietPoll(t, 0)
	d.working("blocked", "working") // agent one needs you in the same poll agent two goes quiet
	d.listing(
		blockedInteractive("i0000001", d.a.Path, 500),
		interactive("i0000002", "y", d.a.Path, 700, "working", "busy"),
	)
	d.quietPoll(t, quietThreshold)
	if len(calls) != 1 {
		t.Fatalf("the listener was called %d times in one poll: %v", len(calls), calls)
	}
	kinds := map[common.EventKind]int{}
	for _, ev := range calls[0] {
		kinds[ev.Kind]++
	}
	if kinds[common.EventNeedsYou] != 1 || kinds[common.EventQuiet] != 1 {
		t.Errorf("events = %+v", calls[0])
	}
}

func TestClaudeAgentsAreReadByPaneAndNeverArborsOwnPaneOrAnUnknownPane(t *testing.T) {
	sessions := []claudecode.Session{
		{ID: "a", Kind: "interactive", State: claudecode.StateWorking},
		{ID: "b", Kind: "interactive", State: claudecode.StateWorking},
		{ID: "c", Kind: "interactive", State: claudecode.StateWorking},
	}
	names := map[string]string{"a": "agent-a", "b": "arbor-own", "c": "agent-c"}
	panes := map[string]string{"a": "%3", "b": "%4"} // c has no known pane
	got := agentsview.QuietTargets(sessions, names, panes, "%4", "arbor-own", []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexWorking, PaneID: "%4"}})
	want := []agentsview.QuietTarget{{Name: "agent-a", PaneID: "%3"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
	// Arbor is its pane, not its session: with Arbor in pane %1 of the session
	// arbor-own, the agent in that session's pane %4 is read.
	got = agentsview.QuietTargets(sessions, names, panes, "%1", "arbor-own", nil)
	want = []agentsview.QuietTarget{{Name: "agent-a", PaneID: "%3"}, {Name: "arbor-own", PaneID: "%4"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
	// When tmux does not say which pane Arbor is, its whole session is left out.
	got = agentsview.QuietTargets(sessions, names, panes, "", "arbor-own", nil)
	want = []agentsview.QuietTarget{{Name: "agent-a", PaneID: "%3"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pane unknown: targets = %v, want %v", got, want)
	}
}

func TestACodexPaneInAClaudeSessionIsNotReadWhenTheClaudeListFails(t *testing.T) {
	d := newQuietDesk(t)
	d.setPanes(
		"400\tarbor-live-one\t%400", "600\tarbor-live-two\t%600",
		codexPaneLine("arbor-live-one", d.a.Path), // a codex pane in the session that hosts a Claude agent
	)
	d.quietPoll(t, 0) // learns which sessions host Claude agents
	before := d.captureCalls(t)
	d.set("agents.fail", "1")
	d.quietPoll(t, time.Minute)
	for _, c := range d.tmuxCallsNamed(t, "capture-pane")[before:] {
		if strings.Contains(strings.Join(c, " "), "-t %1 ") && strings.Contains(strings.Join(c, " "), "-J") {
			t.Errorf("the codex pane of a Claude host was read for the quiet check: %q", c)
		}
	}
}

func TestAWrappedStatusLineIsReadJoined(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	for _, c := range d.tmuxCallsNamed(t, "capture-pane") {
		if !strings.Contains(strings.Join(c, " "), " -J ") {
			t.Errorf("the quiet read does not join wrapped lines: %q", c)
		}
	}
	// Joined, the status line is one line and goes whole, so a narrow pane that
	// would have split it changes nothing.
	wide := "edited main.go\n✻ Cogitating the question of the day… (125s · esc to interrupt)\n"
	if agentsview.Fingerprint(wide) != agentsview.Fingerprint("edited main.go\n✻ Pondering the question of the day… (9s · esc to interrupt)\n") {
		t.Error("a joined status line with a different verb changed the agentsview.Fingerprint")
	}
}
