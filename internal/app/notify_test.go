package app

import (
	"bytes"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
)

// These tests never run the real osascript. A small fake script records what
// it was asked to show, and the bell goes into a buffer.

// fakeNotifier returns a Notifier wired to a fake osascript, the file that
// records its calls (one "-e" line and one script line per call) and the
// buffer the bell is written to.
func fakeNotifier(t *testing.T) (*notify.Notifier, string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "osascript.log")
	bin := filepath.Join(dir, "osascript")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> \"" + log + "\"; done\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	var bell bytes.Buffer
	return &notify.Notifier{Bin: bin, Timeout: 5 * time.Second, Out: &bell}, log, &bell
}

// scriptsSeen returns the notification scripts the fake saw, in order.
func scriptsSeen(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line != "" && line != "-e" {
			out = append(out, line)
		}
	}
	return out
}

// runAll runs a Cmd and every Cmd inside a batch, the way Bubbletea would.
func runAll(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			runAll(c)
		}
	}
}

// notifyDesk is a desk environment with notifications on, long past startup.
type notifyDesk struct {
	*deskEnv
	log  string
	bell *bytes.Buffer
	now  time.Time
}

func newNotifyDesk(t *testing.T) *notifyDesk {
	t.Helper()
	d := &notifyDesk{deskEnv: newDeskEnv(t), now: time.Now()}
	n, log, bell := fakeNotifier(t)
	d.log, d.bell = log, bell
	d.m.EnableNotify(n)
	d.m.agents.Notify().Now = func() time.Time { return d.now }
	d.m.agents.Notify().StartedAt = d.now.Add(-time.Hour)
	return d
}

// pollAndSend runs one poll and the notification commands it produced.
func (d *notifyDesk) pollAndSend(t *testing.T) {
	t.Helper()
	runAll(d.poll(t))
}

func (d *notifyDesk) alerts(t *testing.T) []string { return scriptsSeen(t, d.log) }

func script(text string) string {
	return `display notification "` + text + `" with title "Arbor"`
}

// ---- the diff ----

func TestDiffAgents(t *testing.T) {
	snap := func(name, tmux string, state claudecode.State) common.AgentSnap {
		return common.AgentSnap{Name: name, Tmux: tmux, State: state}
	}
	const (
		work = claudecode.StateWorking
		need = claudecode.StateNeedsYou
		done = claudecode.StateDone
		stop = claudecode.StateStopped
		fail = claudecode.StateFailed
	)
	cases := []struct {
		name       string
		prev, next common.AgentSet
		want       []string
	}{
		{"became needs-you (tmux)", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{"a": snap("alpha", "alpha", need)}, []string{"alpha needs you"}},
		{"became needs-you (background)", common.AgentSet{"a": snap("bg", "", work)}, common.AgentSet{"a": snap("bg", "", need)}, []string{"bg needs you"}},
		{"stayed needs-you", common.AgentSet{"a": snap("alpha", "alpha", need)}, common.AgentSet{"a": snap("alpha", "alpha", need)}, nil},
		{"tmux agent done", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{"a": snap("alpha", "alpha", done)}, []string{"alpha finished"}},
		{"tmux agent stopped", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{"a": snap("alpha", "alpha", stop)}, []string{"alpha finished"}},
		{"done then stopped is one ending", common.AgentSet{"a": snap("alpha", "alpha", done)}, common.AgentSet{"a": snap("alpha", "alpha", stop)}, nil},
		{"tmux agent failed", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{"a": snap("alpha", "alpha", fail)}, []string{"alpha failed"}},
		{"failed then stopped is one ending", common.AgentSet{"a": snap("alpha", "alpha", fail)}, common.AgentSet{"a": snap("alpha", "alpha", stop)}, nil},
		{"mapping lost on failure", common.AgentSet{"a": snap("alpha", "alpha", need)}, common.AgentSet{"a": snap("alpha", "", fail)}, []string{"alpha failed"}},
		{"background agent failed is quiet", common.AgentSet{"a": snap("bg", "", work)}, common.AgentSet{"a": snap("bg", "", fail)}, nil},
		{"failed tmux agent disappearing is not a second ending", common.AgentSet{"a": snap("alpha", "alpha", fail)}, common.AgentSet{}, nil},
		{"mapping lost on finish", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{"a": snap("alpha", "", done)}, []string{"alpha finished"}},
		{"background agent done is quiet", common.AgentSet{"a": snap("bg", "", work)}, common.AgentSet{"a": snap("bg", "", done)}, nil},
		{"tmux agent disappeared", common.AgentSet{"a": snap("alpha", "alpha", work)}, common.AgentSet{}, []string{"alpha finished"}},
		{"ended tmux agent disappearing is not a second finish", common.AgentSet{"a": snap("alpha", "alpha", done)}, common.AgentSet{}, nil},
		{"stopped tmux agent disappearing is quiet", common.AgentSet{"a": snap("alpha", "alpha", stop)}, common.AgentSet{}, nil},
		{"background agent disappeared is quiet", common.AgentSet{"a": snap("bg", "", work)}, common.AgentSet{}, nil},
		{"brand new agent is quiet", common.AgentSet{}, common.AgentSet{"a": snap("alpha", "alpha", need)}, nil},
		{"order is steady", common.AgentSet{"b": snap("beta", "", work), "a": snap("alpha", "", work)},
			common.AgentSet{"b": snap("beta", "", need), "a": snap("alpha", "", need)}, []string{"alpha needs you", "beta needs you"}},
	}
	for _, c := range cases {
		var got []string
		for _, ev := range agentsview.DiffAgents(c.prev, c.next) {
			got = append(got, ev.Text)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// ---- the rules, through real polls ----

func TestNeedsYouSendsOneBellAndOneNotification(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t) // the first poll: nothing to compare with
	if len(d.alerts(t)) != 0 || d.bell.Len() != 0 {
		t.Fatalf("the first poll made noise: %v %q", d.alerts(t), d.bell.String())
	}
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("arbor-live-one needs you")}) {
		t.Fatalf("notifications = %v", got)
	}
	if got := strings.Count(d.bell.String(), "\a"); got != 1 {
		t.Errorf("bell rang %d times, want 1", got)
	}
	d.pollAndSend(t) // still waiting: no repeat
	if len(d.alerts(t)) != 1 || d.bell.Len() != 1 {
		t.Errorf("repeated for the same wait: %v", d.alerts(t))
	}
	if d.m.agents.Notify().Pending != nil {
		t.Error("events were left queued")
	}
}

// An agent in tmux that ends with an error rings once: "<agent> failed".
func TestAFailureSendsOneBell(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t) // the first poll: nothing to compare with
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "failed", "idle"))
	d.pollAndSend(t)
	d.pollAndSend(t) // still failed: no repeat
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("arbor-live-one failed")}) {
		t.Fatalf("notifications = %v", got)
	}
	if got := strings.Count(d.bell.String(), "\a"); got != 1 {
		t.Errorf("bell rang %d times, want 1", got)
	}
}

// blockedInteractive is a tmux agent that is waiting for permission. The
// reason text is there to prove it never reaches a notification.
func blockedInteractive(id, cwd string, pid int) fakeSession {
	s := interactive(id, "x", cwd, pid, "blocked", "waiting")
	s.Waiting = "permission prompt SECRET-REASON"
	return s
}

func TestFinishedAndGoneTmuxAgentsNotify(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.hostInTmux("arbor-live-two", 600, 700)
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, "working", "busy"),
		interactive("i0000002", "y", d.a.Path, 700, "working", "busy"),
	)
	d.pollAndSend(t)
	d.listing(
		interactive("i0000001", "x", d.a.Path, 500, "done", "idle"),
		working("bg000001", "other", d.a.Path), // keeps the list from being empty
	)
	d.pollAndSend(t)
	want := []string{script("arbor-live-one finished"), script("arbor-live-two finished")}
	if got := d.alerts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v, want %v", got, want)
	}
	if got := strings.Count(d.bell.String(), "\a"); got != 2 {
		t.Errorf("bell rang %d times for 2 events", got)
	}
}

func TestNotificationsHaveNamesOnly(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	data, _ := os.ReadFile(d.log)
	if strings.Contains(string(data), "SECRET-REASON") || strings.Contains(string(data), "permission") {
		t.Errorf("a reason leaked into the notification: %s", data)
	}
}

func TestNoLogLineForNotifications(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 1 {
		t.Fatal("no notification to check the log against")
	}
	// Other things may log (a project being opened); the notification must not.
	entries, _ := filepath.Glob(filepath.Join(d.ws.Home(), "log", "*"))
	for _, file := range entries {
		data, _ := os.ReadFile(file)
		if strings.Contains(string(data), "needs you") || strings.Contains(string(data), "arbor-live-one") {
			t.Errorf("the log mentions the notification:\n%s", data)
		}
	}
}

func TestQuietFirstTenSeconds(t *testing.T) {
	d := newNotifyDesk(t)
	d.m.agents.Notify().StartedAt = d.now.Add(-9 * time.Second)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 || d.bell.Len() != 0 {
		t.Fatalf("noise inside the first 10 seconds: %v", d.alerts(t))
	}
	// Ten seconds in, the next change speaks (the earlier one is not replayed).
	d.now = d.now.Add(2 * time.Second)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 1 {
		t.Errorf("after the quiet time: %v", d.alerts(t))
	}
}

// An agent in another pane of Arbor's session (Arbor is %1, the agent %400)
// notifies like any other now that it can be answered; only when tmux does not
// name Arbor's pane is Arbor's whole session left out.
func TestNotificationForAnAgentInArborsSession(t *testing.T) {
	for name, c := range map[string]struct {
		ownPane string
		want    []string
	}{
		"Arbor's pane known":   {"%1", []string{script("arbor-live-own needs you"), script("arbor-live-two needs you")}},
		"Arbor's pane unknown": {"", []string{script("arbor-live-two needs you")}},
	} {
		t.Run(name, func(t *testing.T) {
			d := newNotifyDesk(t)
			d.inTmux(t, "arbor-live-own")
			d.env["TMUX_PANE"] = c.ownPane
			d.hostInTmux("arbor-live-own", 400, 500)
			d.hostInTmux("arbor-live-two", 600, 700)
			d.listing(
				interactive("i0000001", "x", d.a.Path, 500, "working", "busy"),
				interactive("i0000002", "y", d.a.Path, 700, "working", "busy"),
			)
			d.pollAndSend(t)
			d.listing(
				blockedInteractive("i0000001", d.a.Path, 500),
				blockedInteractive("i0000002", d.a.Path, 700),
			)
			d.pollAndSend(t)
			got := d.alerts(t)
			sort.Strings(got)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("notifications = %v, want %v", got, c.want)
			}
		})
	}
}

func TestMutedAndDisabled(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)

	// Muted: the file is read again at each event, so an edit counts at once.
	if _, err := d.ws.SetMuted("arbor-live-one", true); err != nil {
		t.Fatal(err)
	}
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 {
		t.Fatalf("a muted agent notified: %v", d.alerts(t))
	}

	// Disabled in the file: nothing for anyone.
	if _, err := d.ws.SetMuted("arbor-live-one", false); err != nil {
		t.Fatal(err)
	}
	cfg, _ := d.ws.LoadNotify()
	cfg.Enabled = false
	if err := d.ws.SaveNotify(cfg); err != nil {
		t.Fatal(err)
	}
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 || d.bell.Len() != 0 {
		t.Fatalf("notified while disabled: %v", d.alerts(t))
	}

	// Switched back on: it speaks again.
	cfg.Enabled = true
	if err := d.ws.SaveNotify(cfg); err != nil {
		t.Fatal(err)
	}
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.pollAndSend(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.pollAndSend(t)
	if len(d.alerts(t)) != 1 {
		t.Errorf("after switching on: %v", d.alerts(t))
	}
}

func TestNotificationsOffWithoutANotifier(t *testing.T) {
	d := newDeskEnv(t) // EnableNotify never called
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.poll(t)
	d.listing(blockedInteractive("i0000001", d.a.Path, 500))
	d.poll(t)
	if len(d.m.agents.Notify().Pending) != 0 {
		t.Error("events were queued with no notifier")
	}
}

// ---- the m key ----

func TestMKeyMutesAndUnmutesAndPersists(t *testing.T) {
	d := newNotifyDesk(t)
	d.hostInTmux("arbor-live-one", 400, 500)
	d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
	d.poll(t)
	goView(d.m, common.ViewAgents)
	rows := d.m.agents.AgentRows()
	for i, r := range rows {
		if r.TmuxName == "arbor-live-one" {
			d.m.agents.Inner().Cursor, d.m.agents.Inner().CursorKey = i, r.Key
		}
	}
	command(d.m, "mute")
	if d.m.notice != "Muted arbor-live-one" {
		t.Fatalf("notice = %q", d.m.notice)
	}
	cfg, err := d.ws.LoadNotify() // read back from the file
	if err != nil || !cfg.IsMuted("arbor-live-one") {
		t.Fatalf("not saved: %+v %v", cfg, err)
	}
	command(d.m, "mute")
	if d.m.notice != "Unmuted arbor-live-one" {
		t.Fatalf("notice = %q", d.m.notice)
	}
	if cfg, _ := d.ws.LoadNotify(); cfg.IsMuted("arbor-live-one") {
		t.Error("unmute was not saved")
	}
}

func TestMKeyOnAHeadingOrNodeRowDoesNotMute(t *testing.T) {
	d := newNotifyDesk(t)
	d.listing()
	d.poll(t)
	goView(d.m, common.ViewAgents)
	command(d.m, "mute")
	if cfg, _ := d.ws.LoadNotify(); len(cfg.Muted) != 0 {
		t.Errorf("muted something: %+v", cfg)
	}
}
