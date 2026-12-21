package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The tester's bug: an agent named "arb-97" was paused and brought back with
// w as "arb" (its tmux session, its row and its --name), because a start
// again cut "-97" off as if Arbor had added it for a name clash. The name the
// person gave an agent never changes: arb-97 stays arb-97 through w, :restart
// and R after the tmux server's agents ended, beside another agent (sage).
// (:restart comes first: right after a w it says "just restarted".)
func TestAnAgentKeepsDigitsInItsOwnName(t *testing.T) {
	d, pane := open(t)
	arb := startNamed(d, pane, "arb-97")
	reply(d, pane, arb, "first message for "+arb)
	sage := startNamed(d, pane, "sage")
	reply(d, pane, sage, "first message for "+sage)
	old, _, _ := agentIn(d, arb)

	// :restart of that one agent.
	selectRow(d, pane, arb)
	commandUntil(d, pane, "restart "+arb, "y/n")
	confirm(d, pane, "y/n")
	// The restart's end before rows are counted: until it, the restarted
	// agent can show twice for a moment (its new process is listed before
	// the restart has marked it as the same agent).
	d.WaitText(pane, "Restarted 1 agent")
	back := waitSameConversation(d, arb, old)
	waitRow(d, pane, arb, "idle")
	keepsItsName(d, pane, arb, back)

	// w, then w again.
	selectRow(d, pane, arb)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+arb+"?")
	d.Wait(arb+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, arb); return !ok })
	waitRow(d, pane, arb, "paused")
	selectRow(d, pane, arb)
	d.Keys(pane, "w")
	back = waitSameConversation(d, arb, back)
	d.WaitText(pane, "Resumed "+arb)
	waitRow(d, pane, arb, "idle")
	keepsItsName(d, pane, arb, back)

	// The tmux server's agents end (a reboot), Arbor opens again, R.
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, arb, "stopped")
	waitRow(d, pane, sage, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	d.WaitText(pane, "Restored 2 agents") // the end of R, as for :restart above
	back = waitSameConversation(d, arb, back)
	waitRow(d, pane, arb, "idle")
	waitRow(d, pane, sage, "idle")
	keepsItsName(d, pane, arb, back)
	noCopies(d, arb, sage)

	// The review's must-fix: while the paused arb-97 keeps its name, a new
	// agent asked "arb-97" starts as arb-97-2, never "arb-2" (which no later
	// start could bring back to the name it was asked for).
	selectRow(d, pane, arb)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+arb+"?")
	d.Wait(arb+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, arb); return !ok })
	waitRow(d, pane, arb, "paused")
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	d.Keys(pane, "C-u")
	d.Type(pane, arb)
	d.WaitText(pane, ": "+arb)
	d.Keys(pane, "C-f")
	d.Wait("the new "+arb+" to run in "+arb+"-2", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(arb+"-2") })
	for _, s := range d.Sessions() {
		if s == "arb-2" || s == "arb" {
			t.Errorf("a start asked %s runs in session %s\n%s", arb, s, d.Dump())
		}
	}
	d.Wait("the new agent saved as asked "+arb, Timeout, func() bool { return askedNames(d)[arb+"-2"] == arb })
}

// What Arbor added it keeps away again: an agent asked to start as "clash"
// while a tmux session of that name was there ran as clash-2; once that
// session is gone, w brings it back under the name it was asked for. Its
// rows and w's question name it as main does, by the session it runs as:
// clash-2 while it runs and while it is paused.
func TestAClashSuffixIsDroppedWhenTheNameIsFree(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "clash", "-c", d.Project)
	name := startNamedAs(d, pane, "clash", "clash-2")
	reply(d, pane, name, "first message for clash")
	old, _, _ := agentIn(d, name)
	d.Tmux("kill-session", "-t", "=clash")
	pauseNamed(d, pane, name)
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	back := waitSameConversation(d, "clash", old)
	waitRow(d, pane, "clash", "idle")
	if d.HasSession("clash-2") {
		t.Errorf("the session clash-2 is still there\n%s", d.Dump())
	}
	keepsItsName(d, pane, "clash", back)
}

// startNamed starts an agent with c in the project folder under the name
// typed on the name question, and returns it once it runs.
func startNamed(d *Desk, pane, name string) string {
	d.T.Helper()
	return startNamedAs(d, pane, name, name)
}

// startNamedAs is startNamed for a start that tmux gives another session
// name (session, name-2 when name is taken); it returns that session, the
// name its row shows.
func startNamedAs(d *Desk, pane, name, session string) string {
	d.T.Helper()
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	d.Keys(pane, "C-u")
	d.Type(pane, name)
	d.WaitText(pane, ": "+name)
	d.Keys(pane, "C-f")
	d.Wait("agent "+name+" to run in "+session, Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(session) })
	waitRow(d, pane, session, "idle")
	return session
}

// keepsItsName fails unless the agent a runs in tmux session name, the list
// has its row under name, no session has another form of the name, and the
// last start of its conversation passed --name name.
func keepsItsName(d *Desk, pane, name string, a Agent) {
	d.T.Helper()
	if got, _, ok := agentIn(d, name); !ok || got.PID != a.PID {
		d.T.Errorf("session %s does not run the agent (%+v)\n%s", name, got, d.Dump())
	}
	if rows := rowsOf(d.Screen(pane), name); len(rows) != 1 {
		d.T.Errorf("rows of %s: %q, want one\n%s", name, rows, d.Dump())
	}
	for _, s := range d.Sessions() {
		if s != name && (strings.HasPrefix(name, s+"-") || strings.HasPrefix(s, name+"-")) {
			d.T.Errorf("session %s runs beside %s\n%s", s, name, d.Dump())
		}
	}
	last := ""
	for _, l := range strings.Split(d.Calls(), "\n") {
		if _, args, ok := strings.Cut(l, " :: "); ok && strings.Contains(" "+args+" ", " --resume "+a.SessionID+" ") {
			last = " " + args + " "
		}
	}
	if !strings.Contains(last, " --name "+name+" ") {
		d.T.Errorf("the last start of %s did not pass --name %s: %q", name, name, last)
	}
}

// An agent started by hand in tmux session "exp" and taken over by :restart
// is asked as "exp" (the session it ran in). A later w that finds "exp"
// taken starts it as exp-2 (its row says exp, as on main: an adopted agent's
// row keeps its title), and once "exp" is free
// again the next w brings it back to "exp" (adopted agents went back to their
// plain name before the asked name was kept, and must still).
func TestAnAdoptedAgentGoesBackToTheSessionItRanIn(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "exp", "-c", d.Project, "--", "claude")
	waitRow(d, pane, "exp", "idle")
	reply(d, pane, "exp", "first message for exp")
	old, _, _ := agentIn(d, "exp")
	selectRow(d, pane, "exp")
	commandUntil(d, pane, "restart exp", "y/n")
	confirm(d, pane, "y/n")
	old = waitSameConversation(d, "exp", old)
	waitRow(d, pane, "exp", "idle")
	d.Wait("the adopted agent saved with asked name exp", Timeout, func() bool { return askedNames(d)["exp"] == "exp" })

	pauseNamed(d, pane, "exp")
	if !d.HasSession("exp") {
		d.Tmux("new-session", "-d", "-s", "exp", "-c", d.Project) // the owner's shell takes the name meanwhile
	}
	selectRow(d, pane, "exp")
	d.Keys(pane, "w")
	old = waitSameConversation(d, "exp-2", old)
	waitRow(d, pane, "exp", "idle")

	d.Tmux("kill-session", "-t", "=exp")
	selectRow(d, pane, "exp")
	d.Keys(pane, "w")
	confirm(d, pane, "Pause exp?")
	d.Wait("exp-2 to stop", Timeout, func() bool { _, _, ok := agentIn(d, "exp-2"); return !ok })
	waitRow(d, pane, "exp", "paused")
	selectRow(d, pane, "exp")
	d.Keys(pane, "w")
	back := waitSameConversation(d, "exp", old)
	waitRow(d, pane, "exp", "idle")
	keepsItsName(d, pane, "exp", back)
}

// :close of an agent started by hand takes it over with the tmux session it
// ran in as its asked name.
func TestCloseOfAHandAgentRecordsTheSessionAsItsAskedName(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "lab-7", "-c", d.Project, "--", "claude")
	waitRow(d, pane, "lab-7", "idle")
	reply(d, pane, "lab-7", "first message for lab-7")
	old, _, _ := agentIn(d, "lab-7")
	selectRow(d, pane, "lab-7")
	closeAgent(d, pane, "lab-7")
	waitNewConversation(d, "lab-7", old)
	d.WaitText(pane, "Closed lab-7")
	d.Wait("the record of lab-7 saved with its asked name", Timeout, func() bool { return askedNames(d)["lab-7"] == "lab-7" })
}

// pauseNamed pauses the agent running in tmux session name and waits for
// its paused row. As on main, w's question, its running row and its paused
// row all name it by that session, and no row has another form of the name.
func pauseNamed(d *Desk, pane, name string) {
	d.T.Helper()
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok })
	waitRow(d, pane, name, "paused")
	if p := tmuxPlain(name); p != name {
		if rows := rowsOf(d.Screen(pane), p); len(rows) != 0 {
			d.T.Errorf("the paused %s shows as %s: %q\n%s", name, p, rows, d.Dump())
		}
	}
}

// tmuxPlain is name without a last "-digits", or name.
func tmuxPlain(name string) string {
	i := strings.LastIndex(name, "-")
	if i <= 0 || i == len(name)-1 || strings.Trim(name[i+1:], "0123456789") != "" {
		return name
	}
	return name[:i]
}

// askedNames is the asked name of each saved agent record of the project,
// by its tmux session.
func askedNames(d *Desk) map[string]string {
	d.T.Helper()
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		d.T.Fatalf("no project for %s: %v", d.Project, err)
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects", p.ID, "session.json"))
	if err != nil {
		return nil
	}
	var saved struct {
		Nodes map[string]struct {
			TmuxSession string `json:"tmux_session"`
			AskedName   string `json:"asked_name"`
		} `json:"nodes"`
	}
	if json.Unmarshal(data, &saved) != nil {
		return nil
	}
	out := map[string]string{}
	for _, n := range saved.Nodes {
		if n.TmuxSession != "" {
			out[n.TmuxSession] = n.AskedName
		}
	}
	return out
}

// The tester's copies on PR #190 (a race on main, fixed by #187's
// startingRecord in tracking.Reconcile): with two Arbor windows open on one
// home, a w in one window brought the agent back while the other window's
// poll made a record of its own for the new process, which the conflict rule
// then ended: a "killed" copy of the record (the same conversation, pane and
// pid) in session.json on nearly every w. Pause and w in alternate windows,
// as the tester did, then a :restart: one record of the agent, never more.
func TestTwoWindowsWAddsNoCopiesOfTheRecord(t *testing.T) {
	d, one := open(t)
	name := startNamed(d, one, "x")
	tellAgent(d, name, "hello")
	time.Sleep(2500 * time.Millisecond)
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, name, "idle")
	for i := 0; i < 6; i++ {
		w := []string{one, two}[i%2]
		selectRow(d, w, name)
		d.Keys(w, "w")
		confirm(d, w, "Pause "+name+"?")
		waitRow(d, w, name, "paused")
		time.Sleep(2500 * time.Millisecond)
		selectRow(d, w, name)
		d.Keys(w, "w")
		d.WaitText(w, "Resumed "+name)
		oneRecord(d, name, "after w "+strconv.Itoa(i+1))
	}
	old, _, _ := agentIn(d, name)
	selectRow(d, one, name)
	commandUntil(d, one, "restart "+name, "y/n")
	confirm(d, one, "y/n")
	waitSameConversation(d, name, old)
	waitRow(d, two, name, "idle")
	oneRecord(d, name, "after :restart")
}

// oneRecord waits a few of Arbor's polls and fails unless the project's
// session file holds exactly one record of the agent's conversation.
func oneRecord(d *Desk, name, when string) {
	d.T.Helper()
	time.Sleep(4 * time.Second) // a few polls of both windows
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		d.T.Fatalf("no project for %s: %v", d.Project, err)
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects", p.ID, "session.json"))
	if err != nil {
		d.T.Fatal(err)
	}
	var saved struct {
		Nodes map[string]struct {
			Type        string `json:"type"`
			Status      string `json:"status"`
			TmuxSession string `json:"tmux_session"`
			ResumeID    string `json:"resume_id"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		d.T.Fatal(err)
	}
	var recs []string
	for id, n := range saved.Nodes {
		if n.Type != "root" {
			recs = append(recs, id+":"+n.Status+":"+n.TmuxSession)
		}
	}
	if len(recs) != 1 {
		d.T.Errorf("%s: %d records of %s, want 1: %q", when, len(recs), name, recs)
	}
}
