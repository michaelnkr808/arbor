package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :autopilot in the app (autopilot.go): which agent may be the target, the
// panel's y and n, the status panel and off, and what a round's report does
// (the log lines, the paused mark). The rules themselves are tested in
// internal/autopilot.

func TestAutopilotUsableTargets(t *testing.T) {
	good := agentsview.RestartRow{Key: "k", Name: "the lead", ProjectID: "p1", Runtime: tree.RuntimeClaude, State: "idle",
		ListID: "abc", SessionID: "conv", Cwd: "/w/p", TmuxName: "lead", Pane: "%4", PID: 77}
	tg, why := autopilotUsable(good, "")
	if why != "" || tg.Session != "lead" || tg.Pane != "%4" || tg.SessionID != "conv" || tg.Cwd != "/w/p" || tg.Outside {
		t.Fatalf("a running Claude lead: %+v %q", tg, why)
	}
	for name, change := range map[string]func(*agentsview.RestartRow){
		"grok":        func(r *agentsview.RestartRow) { r.Runtime = "grok" },
		"worker":      func(r *agentsview.RestartRow) { r.Worker = true },
		"paused":      func(r *agentsview.RestartRow) { r.NodeRow = true },
		"arbor's own": func(r *agentsview.RestartRow) { r.OwnHost = true },
		"no pane":     func(r *agentsview.RestartRow) { r.Pane = "" },
		"no tmux":     func(r *agentsview.RestartRow) { r.TmuxName = "" },
		"not listed":  func(r *agentsview.RestartRow) { r.ListID = "" },
		"startup":     func(r *agentsview.RestartRow) { r.Startup = true },
		"done":        func(r *agentsview.RestartRow) { r.State = "done" },
		"no state":    func(r *agentsview.RestartRow) { r.State = "" },
	} {
		r := good
		change(&r)
		if _, why := autopilotUsable(r, ""); why == "" {
			t.Errorf("%s: usable", name)
		}
	}
	// Arbor is its pane, not its session (a regression): an agent in
	// another pane of Arbor's session is a target; Arbor's own pane is not.
	r := good
	r.OwnHost = true
	if _, why := autopilotUsable(r, "%1"); why != "" {
		t.Errorf("an agent in another pane of Arbor's session: %q", why)
	}
	if _, why := autopilotUsable(good, "%4"); why == "" {
		t.Error("Arbor's own pane: usable")
	}
	r = good
	r.Outside, r.State = true, "needs-you"
	if tg, why := autopilotUsable(r, ""); why != "" || !tg.Outside {
		t.Errorf("an outside agent with a question: %+v %q", tg, why)
	}
}

// cursorOn puts the Agents cursor on the row whose label starts with name.
func cursorOn(t *testing.T, m *Model, name string) {
	t.Helper()
	rows := m.agents.SelectableRows()
	for i := range rows.Size {
		if strings.HasPrefix(rows.Label(i), name+" ") {
			rows.Jump(i)
			return
		}
	}
	t.Fatalf("no row %q", name)
}

// The target is the selected agent when it is a running Claude agent; on any
// other row it is the open project's lead; with neither, :autopilot says what
// to do and opens nothing. A time that can't be read is refused.
func TestAutopilotPicksTheSelectedAgentOrTheLead(t *testing.T) {
	m := sweepScene(t).m
	cursorOn(t, m, "bg-one")
	colon(m, "autopilot 8am finish the docs")
	p := m.autopilot.pending
	if m.one.overlay != ovAutopilot || p == nil || p.Target.Session != "bg-one" || p.Goal != "finish the docs" || p.Until.Hour() != 8 {
		t.Fatalf("selected agent: overlay %v pending %+v notice %q", m.one.overlay, p, m.notice)
	}
	if !strings.HasSuffix(p.Log, "-decisions.md") || !strings.Contains(p.Log, autopilot.LogDir) {
		t.Errorf("log path %q", p.Log)
	}
	press(m, "esc")

	m.agents.PointAgentsAt("head:" + m.project.ID) // the project's heading: no agent
	colon(m, "autopilot")
	if m.one.overlay == ovAutopilot || !strings.Contains(m.notice, "Select a running agent") {
		t.Errorf("no lead: overlay %v, notice %q", m.one.overlay, m.notice)
	}
	in := m.agents.Inner()
	proj := in.Projects[m.project.ID]
	proj.Lead = "needy"
	in.Projects[m.project.ID] = proj
	colon(m, "autopilot")
	if p := m.autopilot.pending; m.one.overlay != ovAutopilot || p == nil || p.Target.Session != "needy" || p.Goal != "" || !p.Until.IsZero() {
		t.Fatalf("the lead: overlay %v pending %+v notice %q", m.one.overlay, p, m.notice)
	}
	press(m, "esc")
	colon(m, "autopilot 13pm finish")
	if m.one.overlay == ovAutopilot || !strings.Contains(m.notice, "can't be read") {
		t.Errorf("bad time: overlay %v, notice %q", m.one.overlay, m.notice)
	}
}

func pendingRun(m *Model) autopilot.State {
	return autopilot.State{Target: autopilot.Target{Name: "the lead", Session: "lead", Pane: "%4", Cwd: "/w/p", ProjectID: m.project.ID},
		ProjectID: m.project.ID, Project: "proj", Goal: "finish the docs", Log: "/w/p/.arbor-autopilot/x.md",
		Until: time.Date(2026, 11, 25, 8, 0, 0, 0, time.Local)}
}

// n or Esc on the confirm starts nothing and writes nothing; y starts (here
// the private socket has no tmux server, so the pane can't be found and the
// start is refused with a notice).
func TestAutopilotPanelNOrEscStartsNothing(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		m := sweepScene(t).m
		st := pendingRun(m)
		m.autopilot.pending = &st
		m.openOverlay(ovAutopilot)
		text := m.autopilotText(100, 30)
		if flat := strings.Join(strings.Fields(text), " "); !strings.Contains(flat, "nudges it to decide and go on (after ") || strings.Contains(flat, "ago idle") || strings.Contains(flat, "ago, at most") {
			t.Errorf("a span reads as a point in the past:\n%s", text)
		}
		for _, want := range []string{"the lead", "finish the docs", "Wed 08:00", "/w/p/.arbor-autopilot/x.md", "y starts"} {
			if !strings.Contains(text, want) {
				t.Errorf("the confirm lacks %q:\n%s", want, text)
			}
		}
		m.View()
		press(m, key)
		if m.one.overlay != ovNone || m.autopilot.pending != nil {
			t.Errorf("%s: still open", key)
		}
		if _, err := os.Stat(filepath.Join(m.ws.Home(), "autopilot.json")); err == nil {
			t.Errorf("%s: a run was saved", key)
		}
	}
	m := sweepScene(t).m
	st := pendingRun(m)
	m.autopilot.pending = &st
	m.openOverlay(ovAutopilot)
	cmd, used := m.autopilotKey(keyMsg("y"))
	if !used || cmd == nil {
		t.Fatal("y did not start")
	}
	msg := cmd().(autopilotMsg)
	m.handleAutopilot(msg)
	if msg.err == nil || !strings.Contains(m.notice, "did not start") {
		t.Errorf("start with no tmux server: %+v %q", msg, m.notice)
	}
}

// A saved active run: :autopilot shows it (another window may run it), and
// :autopilot off moves it to stopping, so the window that runs it types the
// wrap-up. Off with nothing running says so.
func TestAutopilotStatusAndOff(t *testing.T) {
	m := sweepScene(t).m
	store := autopilot.Store{Home: m.ws.Home()}
	now := time.Now()
	st := pendingRun(m)
	saved, err := store.Start(st, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Change(func(s *autopilot.State) error { s.Phase, s.Briefed, s.Nudges = autopilot.PhaseOn, now, 2; return nil }); err != nil {
		t.Fatal(err)
	}
	colon(m, "autopilot")
	if m.one.overlay != ovAutopilot || m.autopilot.pending != nil {
		t.Fatalf("overlay %v pending %v", m.one.overlay, m.autopilot.pending)
	}
	text := m.autopilotText(100, 30)
	for _, want := range []string{"is on", "the lead", "2 of 12", ":autopilot off"} {
		if !strings.Contains(text, want) {
			t.Errorf("status lacks %q:\n%s", want, text)
		}
	}
	press(m, "esc")
	cmd := m.autopilotCommand("off")
	m.handleAutopilot(cmd().(autopilotMsg))
	got, _ := store.Load()
	if got.Run != saved.Run || got.Phase != autopilot.PhaseStopping || !strings.Contains(m.notice, "wrap-up") {
		t.Errorf("after off: %+v %q", got, m.notice)
	}
	cmd = m.autopilotCommand("off")
	m.handleAutopilot(cmd().(autopilotMsg))
	if got2, _ := store.Load(); got2.Phase != autopilot.PhaseStopping {
		t.Errorf("a second off changed the run: %+v", got2)
	}
}

// A round's events are daily-log lines; the agent the hard stop paused gets
// the paused mark and its conversation on its node, so w resumes it.
func TestAutopilotRoundLogsAndMarksPaused(t *testing.T) {
	m := sweepScene(t).m
	n, err := m.tree.AddAgentNode(tree.RootID, "the lead", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "lead", "%4", 77
	other, _ := m.tree.AddAgentNode(tree.RootID, "another", tree.NodeAgent, "")
	other.Process.TmuxSession, other.Process.TmuxPane, other.Process.TmuxPID = "other", "%5", 78
	m.autopilot.busy = true
	m.handleAutopilot(autopilotMsg{kind: autopilotRound, rep: autopilot.Report{
		Events: []string{"Autopilot nudged the lead to decide for itself and keep going (1 of 12)", "Autopilot stopped for the lead: the weekly usage is 92%"},
		Paused: &autopilot.Paused{Session: "lead", Pane: "%4", PID: 77, Resume: "conv-9"},
	}})
	if m.autopilot.busy {
		t.Error("still busy after the round")
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "Autopilot nudged the lead") || !strings.Contains(string(data), "Autopilot stopped for the lead") {
		t.Errorf("log:\n%s", data)
	}
	if !n.Paused || n.ResumeID != "conv-9" {
		t.Errorf("the lead's node: paused %v resume %q", n.Paused, n.ResumeID)
	}
	if other.Paused {
		t.Error("another agent's node was marked paused")
	}
}

// Without a desk that may type there is no runner and no round.
func TestAutopilotTickNeedsADesk(t *testing.T) {
	m := newTestModel(t)
	if m.autopilotTick() != nil {
		t.Error("a round without a desk")
	}
	m = sweepScene(t).m
	m.autopilot.busy = false // the scene's own poll started a round nobody ran
	cmd := m.autopilotTick()
	if cmd == nil {
		t.Fatal("no round with a desk")
	}
	if m.autopilotTick() != nil {
		t.Error("a second round while one runs")
	}
	m.handleAutopilot(cmd().(autopilotMsg)) // nothing saved: nothing to do
	if m.autopilot.busy || m.autopilot.last.Active {
		t.Errorf("after an empty round: %+v", m.autopilot)
	}
}

// autopilotDesk is a desk on the fake tmux (internal/tmuxdesk/testdata): pane
// %7 in session "lead" runs claude (pid 4242, a child of the pane's process
// 100); screens are what successive captures of %7 show, the last repeating.
func autopilotDesk(t *testing.T, screens ...string) (*tmuxdesk.Desk, string) {
	t.Helper()
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "calls.log")
	dir := t.TempDir()
	for i, s := range screens {
		if err := os.WriteFile(filepath.Join(dir, "_7."+strconv.Itoa(i+1)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_TMUX_LOG", log)
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
	t.Setenv("FAKE_TMUX_PANEINFO", "lead\tclaude\t100\tclaude")
	d := tmuxdesk.New()
	d.TmuxBin, d.Timeout, d.EnterDelay = bin, 5*time.Second, 0
	d.Getenv = func(string) string { return "" }
	d.ReadProcessTable = func(context.Context) (map[int]int, error) { return map[int]int{4242: 100, 100: 1}, nil }
	return d, log
}

// autopilotTyped is every call of the fake tmux that types: keys, buffers,
// pastes.
func autopilotTyped(t *testing.T, log string) []string {
	t.Helper()
	data, _ := os.ReadFile(log)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		verb, _, _ := strings.Cut(line, "\x1f")
		switch verb {
		case "send-keys", "set-buffer", "paste-buffer", "delete-buffer":
			out = append(out, strings.ReplaceAll(line, "\x1f", " "))
		}
	}
	return out
}

const (
	claudeRule  = "────────────────────────────────"
	claudeEmpty = "\n" + claudeRule + "\n❯ \n" + claudeRule + "\n  ? for shortcuts\n"
)

func claudeTyped(text string) string {
	return "\n" + claudeRule + "\n❯ " + text + "\n" + claudeRule + "\n  ? for shortcuts\n"
}

var autopilotTestTarget = autopilot.Target{Name: "the lead", Session: "lead", Pane: "%7", PanePID: 100, ClaudePID: 4242}

// The brief, a nudge and the wrap-up go in as one checked paste (Desk.Reply):
// Enter comes only after the text is seen in the input line, and nothing is
// typed key by key. Text the owner left in the box, or a busy screen, stops
// everything before a single key.
func TestAutopilotTypesThroughACheckedPaste(t *testing.T) {
	text := "[Autopilot, typed by Arbor] keep going"
	d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
	if err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, text); err != nil {
		t.Fatal(err)
	}
	got := autopilotTyped(t, log)
	if len(got) != 2 || !strings.HasPrefix(got[0], "set-buffer") || !strings.Contains(got[0], "paste-buffer -p") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q, want one bracketed paste and then Enter", got)
	}
	for name, screen := range map[string]string{
		"half-typed text in the box": claudeTyped("let me think about"),
		"working":                    claudeEmpty + "✻ Working (3s · esc to interrupt)\n",
	} {
		d, log := autopilotDesk(t, screen)
		if err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, text); err == nil {
			t.Errorf("%s: typed", name)
		}
		if got := autopilotTyped(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", name, got)
		}
	}
	// The text did not land in the box: no Enter.
	d, log = autopilotDesk(t, claudeEmpty, claudeEmpty, claudeEmpty)
	if err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, text); err == nil {
		t.Error("no error when the paste did not land")
	}
	for _, c := range autopilotTyped(t, log) {
		if strings.HasPrefix(c, "send-keys") {
			t.Errorf("a key was sent: %q", c)
		}
	}
}

var nbsp = string(rune(0xa0))

// claudePlaceholder is an empty input box as Claude draws it, captured with
// its styling: a no-break space, the cursor as an inverse first letter, then
// the dimmed placeholder.
func claudePlaceholder() string {
	return "\n" + claudeRule + "\n❯" + nbsp + "\x1b[7mT\x1b[0m\x1b[2mry \"fix lint errors\"\x1b[0m\n" + claudeRule + "\n  ? for shortcuts\n"
}

// Claude's dimmed placeholder (or prompt suggestion) is an empty box: the
// message goes in. Plain text after the mark is typed text and blocks.
func TestAutopilotPlaceholderIsAnEmptyBox(t *testing.T) {
	cases := map[string]struct {
		screen, typed string
		found         bool
	}{
		"empty":             {claudeEmpty, "", true},
		"placeholder":       {claudePlaceholder(), "", true},
		"all dim":           {"\n" + claudeRule + "\n❯ \x1b[2mTry this\x1b[0m\n" + claudeRule + "\n", "", true},
		"cursor only":       {"\n" + claudeRule + "\n❯ \x1b[7m \x1b[0m\n" + claudeRule + "\n", "", true},
		"typed":             {claudeTyped("fix the build"), "fix the build", true},
		"typed with cursor": {"\n" + claudeRule + "\n❯ fix\x1b[7m \x1b[0m\n" + claudeRule + "\n", "fix", true},
		"typed and a ghost": {"\n" + claudeRule + "\n❯ fix\x1b[2m the build\x1b[0m\n" + claudeRule + "\n", "fix", true},
		"no input line":     {"just a shell\n$ \n", "", false},
		// Colour numbers are not styles: palette colour 2 is not dim, 7 not inverse.
		"typed in colour 2":   {"\n" + claudeRule + "\n❯ \x1b[38;5;2mfix\x1b[0m\n" + claudeRule + "\n", "fix", true},
		"typed in colour 7":   {"\n" + claudeRule + "\n❯ \x1b[38;5;7mf\x1b[38;5;2mix\x1b[0m\n" + claudeRule + "\n", "fix", true},
		"typed in truecolour": {"\n" + claudeRule + "\n❯ \x1b[38;2;0;2;7mfix\x1b[48;2;2;2;2m it\x1b[0m\n" + claudeRule + "\n", "fix it", true},
		// The style carries over to the next row, as tmux captures it.
		"wrapped placeholder": {"\n" + claudeRule + "\n❯ \x1b[2mTry a long suggestion that\nwraps onto a second row\x1b[0m\n" + claudeRule + "\n", "", true},
	}
	for name, c := range cases {
		typed, found := tmuxdesk.ClaudeInputText(c.screen)
		if typed != c.typed || found != c.found {
			t.Errorf("%s: typed %q found %v, want %q %v", name, typed, found, c.typed, c.found)
		}
	}
	text := "[Autopilot, typed by Arbor] keep going"
	d, log := autopilotDesk(t, claudePlaceholder(), claudePlaceholder(), claudeTyped(text))
	if err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, text); err != nil {
		t.Fatalf("a placeholder blocked the message: %v", err)
	}
	if got := autopilotTyped(t, log); len(got) != 2 {
		t.Errorf("typed %q", got)
	}
}

// A paste whose tmux call failed may still have reached the box. When the
// box shows text after it, the pane is blocked as for a paste left without
// Enter, and nothing more is typed there until the box is empty.
func TestAutopilotFailedPasteWithTextInTheBoxIsLeft(t *testing.T) {
	text := "[Autopilot, typed by Arbor] keep going"
	d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text), claudeTyped(text))
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	s := newAutopilotSender(d)
	if err := s.Send(context.Background(), autopilotTestTarget, text); !errors.Is(err, errPasteLeft) || !errors.Is(err, autopilot.ErrMaybeSent) {
		t.Fatalf("a failed paste with the text in the box: %v, want errPasteLeft and may have been sent", err)
	}
	if err := s.Send(context.Background(), autopilotTestTarget, text); !errors.Is(err, errPasteLeft) {
		t.Errorf("the next send: %v, want errPasteLeft", err)
	}
	for _, c := range autopilotTyped(t, log) {
		if strings.HasPrefix(c, "send-keys") {
			t.Errorf("a key was sent: %q", c)
		}
	}
}

// Any failure at or after the paste step may have sent the message, whatever
// the box shows after it: the send says so (autopilot.ErrMaybeSent), so the
// run never types it again.
func TestAutopilotFailureAfterThePasteMayHaveSent(t *testing.T) {
	text := "[Autopilot, typed by Arbor] keep going"
	cases := map[string]struct {
		env     string
		screens []string
		timeout time.Duration
	}{
		"Enter fails after it was delivered": {"FAKE_TMUX_FAIL_ENTER", []string{claudeEmpty, claudeEmpty, claudeTyped(text), claudeEmpty}, 0},
		"Enter times out":                    {"FAKE_TMUX_SLOW_ENTER", []string{claudeEmpty, claudeEmpty, claudeTyped(text), claudeEmpty}, time.Second},
		"the paste fails, the box is empty":  {"FAKE_TMUX_FAIL_PASTE", []string{claudeEmpty, claudeEmpty, claudeEmpty}, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, _ := autopilotDesk(t, c.screens...)
			if c.timeout > 0 {
				d.Timeout = c.timeout
				t.Setenv(c.env, "30")
			} else {
				t.Setenv(c.env, "1")
			}
			err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, text)
			if !errors.Is(err, autopilot.ErrMaybeSent) || errors.Is(err, errPasteLeft) {
				t.Errorf("err %v, want may have been sent (and not left in the box)", err)
			}
		})
	}
}

// A paste left in the box without its Enter (the agent woke as it landed) is
// never cleared: Arbor types nothing more into that box, saying why with one
// reason every time, until the box is seen empty again; then the checked
// paste goes in as ever. No key but that last Enter is ever sent.
func TestAutopilotNeverClearsALeftoverPaste(t *testing.T) {
	text := "[Autopilot, typed by Arbor] keep going"
	working := claudeTyped(text) + "✻ Working (1s · esc to interrupt)\n"
	d, log := autopilotDesk(t,
		claudeEmpty, claudeEmpty, working, claudeTyped(text), // 1: pasted, no Enter, left behind
		claudeTyped(text),                           // 2: still there: nothing typed
		claudeTyped("my own words"),                 // 3: the owner's text now: nothing typed
		claudeEmpty, claudeEmpty, claudeTyped(text)) // 4: empty again: typed
	s := newAutopilotSender(d)
	for i := 1; i <= 3; i++ {
		if err := s.Send(context.Background(), autopilotTestTarget, text); !errors.Is(err, errPasteLeft) {
			t.Fatalf("try %d: %v, want the left-paste reason", i, err)
		}
	}
	if err := s.Send(context.Background(), autopilotTestTarget, text); err != nil {
		t.Fatalf("once the box is empty: %v", err)
	}
	var keys []string
	for _, c := range autopilotTyped(t, log) {
		if strings.HasPrefix(c, "send-keys") {
			keys = append(keys, c)
		}
	}
	if len(keys) != 1 || keys[0] != "send-keys -t %7 Enter" {
		t.Errorf("keys %q, want only the last message's Enter", keys)
	}
}

// Off while the brief waits (or is going in) says a wrap-up may follow and
// writes no stop line itself: the window that ends the run writes the one.
func TestAutopilotOffDuringTheBriefNotice(t *testing.T) {
	m := sweepScene(t).m
	if _, err := (autopilot.Store{Home: m.ws.Home()}).Start(pendingRun(m), time.Now()); err != nil {
		t.Fatal(err)
	}
	m.autopilot.busy = true // no round runs here
	cmd := m.autopilotCommand("off")
	m.handleAutopilot(cmd().(autopilotMsg))
	if !strings.Contains(m.notice, "If the brief was already going in, one wrap-up message follows") {
		t.Errorf("notice %q", m.notice)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if strings.Contains(string(data), "Autopilot stopped") {
		t.Errorf("the off window wrote a stop line:\n%s", data)
	}
}

// A fresh weekly figure already at the hard stop: the panel says why and y
// starts nothing.
func TestAutopilotRefusesToStartOverTheHardStop(t *testing.T) {
	m := sweepScene(t).m
	if err := m.ws.SaveClaudeUsage(map[string]workspace.UsageFigure{
		"seven_day": {Label: "week", Used: 0.95, SeenAt: time.Now(), ResetsAt: time.Now().Add(48 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	cursorOn(t, m, "bg-one")
	colon(m, "autopilot 8am")
	if m.one.overlay != ovAutopilot || m.autopilot.refusal == "" {
		t.Fatalf("overlay %v refusal %q", m.one.overlay, m.autopilot.refusal)
	}
	text := m.autopilotText(100, 40)
	if !strings.Contains(text, "hard stop") || strings.Contains(text, "y starts") {
		t.Errorf("the panel does not refuse:\n%s", text)
	}
	if cmd, _ := m.autopilotKey(keyMsg("y")); cmd != nil {
		t.Error("y started a run over the hard stop")
	}
	if _, err := os.Stat(filepath.Join(m.ws.Home(), "autopilot.json")); err == nil {
		t.Error("a run was saved")
	}
}

// The confirm warns when the agent's command line puts it in Claude's
// default (or plan) permission mode, or sets none.
func TestAutopilotWarnsOnDefaultPermissionMode(t *testing.T) {
	for args, warn := range map[string]bool{
		"claude --model opus":                        true,
		"claude --permission-mode default":           true,
		"claude --permission-mode=plan":              true,
		"claude --permission-mode auto --model opus": false,
		"claude --permission-mode acceptEdits":       false,
		"claude --dangerously-skip-permissions --x":  false,
	} {
		d := tmuxdesk.New()
		a := args
		d.ReadArgs = func(context.Context, []int) (map[int]string, error) { return map[int]string{77: a}, nil }
		if got := autopilotPermissionWarning(d, 77) != ""; got != warn {
			t.Errorf("%q: warned %v, want %v", args, got, warn)
		}
	}
	m := sweepScene(t).m
	st := pendingRun(m)
	m.autopilot.pending, m.autopilot.warn = &st, "It runs in Claude's default permission mode; it may stall on permission prompts overnight."
	if text := m.autopilotText(100, 40); !strings.Contains(text, "may stall on permission prompts") || !strings.Contains(text, "y starts") {
		t.Errorf("the warning is not on the panel:\n%s", text)
	}
}
