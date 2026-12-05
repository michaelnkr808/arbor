package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// The sweep in the app (sweep.go): which names count as known, the automatic
// pass's pace and Settings row, the log line per close, and the :sweep panel.

func writeSession(t *testing.T, home, id, body string) {
	t.Helper()
	dir := filepath.Join(home, "projects", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneAgentSession = `{"root_id":"r","active_node_id":"r","nodes":{
"r":{"id":"r","children_ids":["a"]},
"a":{"id":"a","claude_name":"the planner","tmux_session":"agent-a","worktree_path":"/w/a","tmux_pid":42,"children_ids":[]}}}`

func TestReadSweepKnownReadsEveryProject(t *testing.T) {
	home := t.TempDir()
	writeSession(t, home, "p1", oneAgentSession)
	if err := os.MkdirAll(filepath.Join(home, "projects", "p2"), 0o755); err != nil { // no session yet
		t.Fatal(err)
	}
	k := readSweepKnown(home)
	if !k.Complete {
		t.Fatal("every file was readable, yet incomplete")
	}
	if a := k.Agents["agent-a"]; len(a) != 1 || a[0].Dir != "/w/a" || a[0].PID != 42 {
		t.Errorf("agent-a = %+v", a)
	}
	if len(k.Agents) != 1 {
		t.Errorf("only the recorded tmux name is known: %+v", k.Agents)
	}
	if k := readSweepKnown(t.TempDir()); !k.Complete || len(k.Agents) != 0 {
		t.Errorf("no projects at all: %+v", k)
	}
}

// An owner's shell whose name is only an agent's display name ("the planner"
// as the-planner), never a tmux name Arbor recorded, is not closed by
// itself; :sweep still offers it.
func TestSweepDisplayNameAloneIsOnlyOffered(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	writeSession(t, home, "p1", oneAgentSession)
	k := readSweepKnown(home)
	if _, ok := k.Agents["the-planner"]; ok {
		t.Fatalf("the display name counts as a recorded tmux name: %+v", k.Agents)
	}
	k.Agents["agent-a"] = []tmuxdesk.KnownAgent{{Dir: dir}} // the recorded name, in this test's folder
	line := func(id, name, pane, pid string) string {
		return id + "\t100\t100\t\t" + id + "/0/100/1/-/@1.100.1[" + pane + "." + pid + ".0.zsh.--_]\t" + name + "\t0\t1\t1\t0\t" + pane + "\t" + pid + "\tzsh\t" + dir + "\t"
	}
	items := tmuxdesk.PlanSweep(tmuxdesk.SweepFacts{
		List:    line("$1", "the-planner", "%3", "500") + "\n" + line("$2", "agent-a", "%4", "501") + "\n",
		Parents: map[int]int{500: 1, 501: 1}, Args: map[int]string{500: "-zsh", 501: "-zsh"},
		Now: time.Unix(100, 0).Add(time.Hour), Quiet: tmuxdesk.SweepQuiet,
	}, k)
	got := map[string]bool{}
	for _, it := range items {
		got[it.Name] = it.Auto
	}
	if auto, listed := got["the-planner"]; !listed || auto {
		t.Errorf("the-planner: listed %v, auto %v; want offered only", listed, auto)
	}
	if !got["agent-a"] {
		t.Errorf("the recorded name was not closed by itself: %+v", items)
	}
}

// An unreadable session.json means Arbor does not know which names it holds:
// the automatic pass closes nothing at all.
func TestReadSweepKnownUnreadableFileClosesNothing(t *testing.T) {
	home := t.TempDir()
	writeSession(t, home, "p1", oneAgentSession)
	writeSession(t, home, "p2", "{not json")
	k := readSweepKnown(home)
	if k.Complete {
		t.Fatal("a damaged session.json still counted as read")
	}
	dir := t.TempDir()
	line := "$1\t100\t100\t\t$1/0/100/1/-/@1.100.1[%3.500.0.zsh.--_]\tagent-a\t0\t1\t1\t0\t%3\t500\tzsh\t" + dir + "\t\n"
	k.Agents["agent-a"] = []tmuxdesk.KnownAgent{{Dir: dir}}
	items := tmuxdesk.PlanSweep(tmuxdesk.SweepFacts{List: line, Parents: map[int]int{500: 1}, Args: map[int]string{500: "-zsh"},
		Now: time.Unix(100, 0).Add(time.Hour), Quiet: tmuxdesk.SweepQuiet}, k)
	for _, it := range items {
		if it.Auto {
			t.Errorf("%s would close although a project's records could not be read", it.Name)
		}
	}
}

// sweepScene is the one screen with a desk on a private socket that has no
// server: nothing it does can reach the owner's tmux.
func sweepScene(t *testing.T) *keyScene {
	t.Helper()
	sc := oneSceneKeys(t, 120, 30)
	d := tmuxdesk.New()
	d.Socket = fmt.Sprintf("arbor-sweep-none-%d", rand.Intn(1_000_000))
	d.Getenv = func(string) string { return "" }
	sc.m.EnableDesk(d)
	return sc
}

func TestSweepTickPaceAndSetting(t *testing.T) {
	sc := sweepScene(t)
	m := sc.m
	now := time.Unix(1_000_000, 0)
	was := sweepNow
	sweepNow = func() time.Time { return now }
	t.Cleanup(func() { sweepNow = was })

	cmd := m.sweepTick()
	if cmd == nil {
		t.Fatal("the first pass did not start")
	}
	if m.sweepTick() != nil {
		t.Error("a second pass started while one runs")
	}
	m.handleSweep(cmd().(sweepMsg))
	now = now.Add(time.Minute)
	if m.sweepTick() != nil {
		t.Error("a pass a minute after the last one")
	}
	now = now.Add(sweepEvery)
	m.keys.settings.SweepOff = true
	if m.sweepTick() != nil {
		t.Error("a pass with the Settings row off")
	}
	m.keys.settings.SweepOff = false
	if m.sweepTick() == nil {
		t.Error("no pass after the pause with the row on")
	}
}

func TestSweepAutoClosesAreLoggedAndShown(t *testing.T) {
	sc := sweepScene(t)
	m := sc.m
	m.handleSweep(sweepMsg{kind: sweepAutoDone, closed: []string{"agent-a"}})
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "agent-a") || !strings.Contains(string(data), "automatic sweep") {
		t.Errorf("no log line for the close:\n%s", data)
	}
	colon(m, "sweep")
	if m.one.overlay != ovSweep {
		t.Fatalf("overlay = %v, want the sweep panel", m.one.overlay)
	}
	if text := m.sweepText(100, 30); !strings.Contains(text, "agent-a") {
		t.Errorf("the panel does not show the recent close:\n%s", text)
	}
}

// n and Esc close the panel and touch nothing; y is the only key that closes.
func TestSweepPanelNOrEscTouchesNothing(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		sc := sweepScene(t)
		m := sc.m
		colon(m, "sweep")
		m.handleSweep(sweepMsg{kind: sweepListDone, items: []tmuxdesk.SweepItem{{Name: "stranger", ID: "$9", Kind: tmuxdesk.SweepShell, Print: "x"}}})
		press(m, key)
		if m.one.overlay != ovNone {
			t.Errorf("%s: the panel is still open", key)
		}
		if m.sweep.busy || len(m.sweep.items) != 0 || strings.Contains(m.notice, "Closing") {
			t.Errorf("%s: something was started: %+v %q", key, m.sweep, m.notice)
		}
	}
	sc := sweepScene(t)
	m := sc.m
	colon(m, "sweep")
	m.handleSweep(sweepMsg{kind: sweepListDone, items: []tmuxdesk.SweepItem{{Name: "stranger", ID: "$9", Kind: tmuxdesk.SweepShell, Print: "x"}}})
	cmd, used := m.sweepKey(keyMsg("y"))
	if !used || cmd == nil {
		t.Fatal("y did not start the close")
	}
	msg := cmd().(sweepMsg) // no server: nothing is closed, the session is reported left alone
	m.handleSweep(msg)
	if len(msg.closed) != 0 || !strings.Contains(m.notice, "stranger") {
		t.Errorf("close with no server: %+v %q", msg, m.notice)
	}
}
