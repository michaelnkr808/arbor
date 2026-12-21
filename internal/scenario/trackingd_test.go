package scenario

import (
	"encoding/json"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Tracking follow-ups: a user's notes and the polish sweep.

// lastCall is the stand-in's last start whose arguments contain all of words.
func lastCall(d *Desk, words ...string) string {
	last := ""
	for _, l := range strings.Split(d.Calls(), "\n") {
		all := true
		for _, w := range words {
			all = all && strings.Contains(l, w)
		}
		if all {
			last = l
		}
	}
	return last
}

// Regression: an agent the owner started by hand as "claude --name hd"
// in a tmux session of another name came back from R with --name <its tmux
// session>, and its row took the session's name (:restart had kept hd).
func TestAHandAgentKeepsItsOwnNameThroughRestartAndR(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "hand", "-c", d.Project, "--", "claude", "--name", "hd")
	waitRow(d, pane, "hd", "idle")
	tellAgent(d, "hand", "first message for hd") // its transcript, for :restart and R
	old, p, _ := agentIn(d, "hand")
	d.WaitText(p.ID, "ok: first message for hd")
	waitRow(d, pane, "hd", "idle")
	// The reply box names the row too.
	act(d, pane, "hd", "r", "the reply box for hd", func(s string) bool { return strings.Contains(s, "Reply to hd ") })
	d.Keys(pane, "Escape")
	selectRow(d, pane, "hd")
	commandUntil(d, pane, "restart hd", "y/n")
	confirm(d, pane, "y/n")
	d.WaitText(pane, "Restarted")
	old = waitSameConversation(d, "hand", old)
	waitRow(d, pane, "hd", "idle")
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, "hd", "stopped") // its row, not the heading's hint (": close/restart whole project")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	now := waitSameConversation(d, "hand", old)
	waitRow(d, pane, "hd", "idle")
	if call := lastCall(d, "--resume "+now.SessionID); !strings.Contains(call, "--name hd") || strings.Contains(call, "--name hand") {
		t.Errorf("R did not start the agent under its own --name: %s\n%s", call, d.Calls())
	}
	if row := rowOf(d.Screen(pane), "hand"); row != "" {
		t.Errorf("the row took the tmux session's name: %q", row)
	}
}

// Regression: A on a hand-started agent said "Answered <its tmux
// session>" while its row said its own name.
func TestTheAnswerNoticeNamesTheRow(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "hand", "-c", d.Project, "--", "claude", "--name", "hd")
	waitRow(d, pane, "hd", "idle")
	tellAgent(d, "hand", "please ask permission to write hello.txt")
	waitRow(d, pane, "hd", "asks")
	selectRow(d, pane, "hd")
	answer(d, pane, "1-3", "1")
	s := d.WaitText(pane, "Answered ")
	if !strings.Contains(s, "Answered hd") {
		t.Errorf("the notice does not name the row:\n%s", s)
	}
}

// argsOf is a process's command line, one word each (ps prints it whole; the
// stand-in's words have no spaces but the settings JSON, which ps keeps in
// one piece only when quoted, so the line is split by the flags Arbor passes).
func argsOf(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps %d: %v", pid, err)
	}
	return strings.TrimSpace(string(out))
}

// The case "busy agent not recognised" as it showed up: an agent Arbor started has its tmux
// session killed, and a script starts it again with Arbor's own flags (its
// prompt file, --settings, --name) in a new session of the same name,
// continuing its conversation. It was never taken for Arbor's own again: w
// said it was started outside Arbor.
func TestAScriptRelaunchAfterTheSessionWasKilledIsArborsOwn(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	line := argsOf(t, old.PID)
	i := strings.Index(line, "claude ")
	if i < 0 {
		t.Fatalf("no claude in %q", line)
	}
	args := line[i+len("claude "):]
	// The settings are JSON with spaces and quotes: one word for the shell.
	settings := regexp.MustCompile(`--settings (\{.*\}\})`)
	args = settings.ReplaceAllStringFunc(args, func(m string) string {
		v := strings.TrimPrefix(m, "--settings ")
		return "--settings '" + strings.ReplaceAll(v, "'", `'\''`) + "'"
	})
	if !strings.Contains(args, "--resume") {
		args += " --resume " + old.SessionID
	}
	launch := filepath.Join(d.Root, "relaunch.sh")
	// In the agent's own folder (its worktree), as a user's script did.
	if err := os.WriteFile(launch, []byte("cd '"+old.Cwd+"'\nexec claude "+args+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := d.TmuxErr("kill-session", "-t", "="+name); err != nil && d.HasSession(name) {
		t.Fatalf("kill-session: %v", err)
	}
	d.Wait("the session to end", Timeout, func() bool { return !d.HasSession(name) })
	waitRecordEnded(t, d, name)
	shell := d.Tmux("new-session", "-d", "-s", name, "-c", d.Project, "-P", "-F", "#{pane_id}", "exec bash --norc --noprofile -i")
	d.WaitScreen(shell, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(shell, "sh "+launch)
	d.Keys(shell, "Enter")
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	var s string
	d.Wait("w to ask about "+name+" as Arbor's own", Timeout, func() bool {
		selectRow(d, pane, name)
		d.Keys(pane, "w")
		s = d.WaitScreen(pane, "w's answer", func(s string) bool {
			return strings.Contains(s, "Pause "+name+"?") || strings.Contains(s, "started outside Arbor") || strings.Contains(s, notMapped)
		})
		d.Keys(pane, "n")
		return strings.Contains(s, "Pause "+name+"?")
	})
	// The record that ended with the session comes back, with its worktree:
	// one record of the agent, not a second one beside the ended one.
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		t.Fatalf("no project for %s: %v", d.Project, err)
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects", p.ID, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Nodes map[string]struct {
			Title        string `json:"title"`
			Status       string `json:"status"`
			WorktreePath string `json:"worktree_path"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var recs []string
	for _, n := range saved.Nodes {
		if n.Title == name {
			recs = append(recs, n.Status+" "+n.WorktreePath)
		}
	}
	if len(recs) != 1 || strings.HasPrefix(recs[0], "killed") || strings.HasSuffix(recs[0], " ") {
		t.Errorf("records of %s after the relaunch: %q, want the one it had, running, with its worktree", name, recs)
	}
}

// The owner: R and w offered an agent that was never spoken to (no
// transcript), then failed; its row stayed "restart" for good, and with two
// windows the failure was logged twice. It starts fresh, under its own name,
// as R does for "nothing to continue"; one window does it, once.
func TestRStartsAnAgentNeverSpokenToFresh(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	reboot(d)
	one := d.StartArbor("main")
	two := d.StartArbor("second")
	toList(d, one)
	toList(d, two)
	_ = pane
	waitRow(d, one, name, "stopped")
	waitRow(d, two, name, "stopped")
	d.Keys(one, "R")
	d.Keys(two, "R")
	confirm(d, one, "y/n")
	confirm(d, two, "y/n")
	d.Wait(name+" to run again", Timeout, func() bool { _, _, ok := agentIn(d, name); return ok })
	waitRow(d, one, name, "idle")
	waitRow(d, two, name, "idle")
	time.Sleep(3 * time.Second)
	noCopies(d, name)
	data, _ := os.ReadFile(filepath.Join(d.ArborHome, "log", time.Now().Format("2006-01-02")+".md"))
	if n := strings.Count(string(data), "restore failed"); n > 0 {
		t.Errorf("a failed restore was logged %d times:\n%s", n, data)
	}
	if n := strings.Count(string(data), common.Quoted(name)+" started fresh"); n != 1 {
		t.Errorf("the fresh start was logged %d times, want once:\n%s", n, data)
	}
}

// lettersOn is each agent's letter on an Arbor screen, by name.
func lettersOn(s string, names ...string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		f := strings.Fields(strings.NewReplacer("│", " ", "▎", " ").Replace(rowOf(s, n)))
		if len(f) >= 3 && f[2] == n && len(f[0]) <= 2 && strings.ToUpper(f[0]) == f[0] {
			out[n] = f[0]
		}
	}
	return out
}

// The polish sweep: two windows gave one agent different jump letters (lm F
// in one, K in the other), so a letter learned in one window shows another
// agent in the other. Letters are the agent's, the same in every window.
func TestTwoWindowsGiveAnAgentTheSameLetter(t *testing.T) {
	d, one := open(t)
	a := startAgent(d, one)
	b := startAgent(d, one)
	tellAgent(d, a, "/exit") // a's letter goes; b keeps the one it has
	d.Wait(a+" to quit", Timeout, func() bool { return !d.HasSession(a) })
	d.WaitScreen(one, a+"'s row to go", func(s string) bool { return rowOf(s, a) == "" })
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, b, "idle")
	var l1, l2 map[string]string
	d.Wait("both windows to letter "+b, Timeout, func() bool {
		l1, l2 = lettersOn(d.Screen(one), b), lettersOn(d.Screen(two), b)
		return l1[b] != "" && l2[b] != ""
	})
	time.Sleep(2 * time.Second) // a sync or two in each
	l1, l2 = lettersOn(d.Screen(one), b), lettersOn(d.Screen(two), b)
	if l1[b] != l2[b] {
		t.Errorf("%s is %q in one window and %q in the other\n%s\n%s", b, l1[b], l2[b], d.Screen(one), d.Screen(two))
	}
}

// waitRecordEnded waits until the project has one record of name and it
// ended ("killed"); a timeout names the records seen last.
func waitRecordEnded(t *testing.T, d *Desk, name string) {
	t.Helper()
	var last []string
	defer func() {
		if t.Failed() {
			t.Logf("records of %s seen last: %q", name, last)
		}
	}()
	d.Wait("its record to end", Timeout, func() bool {
		last = recordsNamed(t, d, name)
		return len(last) == 1 && strings.HasPrefix(last[0], "killed")
	})
}

// recordsNamed is each saved record of the project titled name, as
// "status worktree".
func recordsNamed(t *testing.T, d *Desk, name string) []string {
	t.Helper()
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		t.Fatalf("no project for %s: %v", d.Project, err)
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects", p.ID, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Nodes map[string]struct {
			Title        string `json:"title"`
			Status       string `json:"status"`
			Outside      bool   `json:"outside"`
			WorktreePath string `json:"worktree_path"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range saved.Nodes {
		if n.Title == name {
			s := n.Status
			if n.Outside {
				s += " outside"
			}
			out = append(out, s)
		}
	}
	return out
}

// Review: the agent's claude ends, its pane is kept (here a
// shell takes it over), its record ends, and the owner starts the same
// conversation again by hand in that pane, without Arbor's flags. This
// window's record of the start in that pane is of the process that ended: it
// must not make the owner's claude Arbor's, nor bring the ended record back.
func TestAHandRelaunchInAKeptPaneIsNotArborsStart(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	_, p, _ := agentIn(d, name)
	d.Tmux("respawn-pane", "-k", "-t", p.ID, "exec bash --norc --noprofile -i")
	d.Wait("the agent to end", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok })
	waitRecordEnded(t, d, name)
	d.WaitScreen(p.ID, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(p.ID, "claude --resume "+old.SessionID+" --name "+name)
	d.Keys(p.ID, "Enter")
	waitSameConversation(d, name, old)
	var s string
	d.Wait("w to ask about "+name, Timeout, func() bool {
		selectRow(d, pane, name)
		d.Keys(pane, "w")
		s = d.WaitScreen(pane, "w's answer", func(s string) bool {
			return strings.Contains(s, "Pause "+name+"?") || strings.Contains(s, "started outside Arbor") || strings.Contains(s, notMapped)
		})
		d.Keys(pane, "n")
		return !strings.Contains(s, notMapped)
	})
	if !strings.Contains(s, "started outside Arbor") {
		t.Errorf("w took the owner's own claude for Arbor's start:\n%s", s)
	}
	for _, r := range recordsNamed(t, d, name) {
		if !strings.HasPrefix(r, "killed") && !strings.Contains(r, "outside") {
			t.Errorf("records of %s: %q: the ended record came back, or one of Arbor's was made", name, recordsNamed(t, d, name))
		}
	}
}

// Regression: :restart gave every agent a new jump letter (its new process
// lists under a new row key). The letter stays with the agent's record.
func TestAnAgentKeepsItsLetterThroughRestart(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	c, oldC := ready(d, pane)
	var before map[string]string
	d.Wait("letters for all three", Timeout, func() bool {
		before = lettersOn(d.Screen(pane), a, b, c)
		return before[a] != "" && before[b] != "" && before[c] != ""
	})
	command(d, pane, "restart") // all three, as a user did
	confirm(d, pane, "y/n")
	waitSameConversation(d, a, oldA)
	waitSameConversation(d, b, oldB)
	waitSameConversation(d, c, oldC)
	d.WaitText(pane, "Restarted")
	for _, n := range []string{a, b, c} {
		waitRow(d, pane, n, "idle")
	}
	time.Sleep(3 * time.Second) // a few polls under the new processes
	after := lettersOn(d.Screen(pane), a, b, c)
	if !maps.Equal(after, before) {
		t.Errorf("letters before :restart %v, after %v\n%s", before, after, d.Screen(pane))
	}
}
