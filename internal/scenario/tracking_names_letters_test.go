package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Tracking scenarios: unknown identity, names and letters.

// cantTell is Arbor's word for a record or row whose process it can't tell
// yet (tracking.UnknownIdentityWords).
const cantTell = "can't tell yet which process"

// A record Arbor writes while ps gives no answer is "identity unknown"
// (agent-tracking.md, "Records are whole when written"): w, d and :close on its agent do
// nothing and say Arbor can't tell yet which process it is. Once ps answers
// again, the next poll reads the identity and w asks to pause it as usual.
func TestNoStopKeyActsOnAnAgentArborCantTellYet(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FailingPS()
	pane := d.StartArbor("main")
	toList(d, pane)
	d.PSOff(true)
	name := startAgent(d, pane) // a worktree agent: its record is written at the start, while ps fails
	for _, k := range []struct{ key, what string }{{"w", "w"}, {"d", "d"}} {
		s := act(d, pane, name, k.key, k.what+"'s refusal", func(s string) bool {
			return strings.Contains(s, cantTell) || strings.Contains(s, "Pause "+name) || strings.Contains(s, "Delete ")
		})
		if !strings.Contains(s, cantTell) {
			t.Fatalf("%s on an agent of unknown identity did not refuse\n%s", k.what, d.Dump())
		}
		t.Logf("%s while ps gives no answer: %s", k.what, bottomAndCursor(s))
	}
	selectRow(d, pane, name)
	command(d, pane, "close")
	if s := d.WaitText(pane, cantTell); !strings.Contains(s, "Not closed") {
		t.Fatalf(":close on an agent of unknown identity did not refuse\n%s", d.Dump())
	} else {
		t.Logf(":close while ps gives no answer: %s", bottomAndCursor(s))
	}
	if len(d.Agents()) != 1 {
		t.Fatalf("a refused key stopped something: %d agents run\n%s", len(d.Agents()), d.Dump())
	}
	// ps answers again: a poll reads the identity, and w works. The owner
	// tries again in a moment, as the refusal says, until it does.
	d.PSOff(false)
	asked := false
	d.Wait("w to ask once a poll read the agent's identity", Timeout, func() bool {
		selectRow(d, pane, name)
		d.Keys(pane, "w")
		s := d.WaitScreen(pane, "w's answer", func(s string) bool {
			return strings.Contains(s, "Pause "+name) || strings.Contains(s, cantTell)
		})
		asked = strings.Contains(s, "Pause "+name)
		if asked {
			t.Logf("w once ps answers again: %s", bottomAndCursor(s))
		}
		return asked
	})
	d.Keys(pane, "n")
}

// The origin, project and name tables of the tracking design
// (tracking.OriginOf, ProjectOf, NameOf) decide every row: an agent Arbor
// started is its own, named as it started it, under its project; an agent
// the owner started by hand with --name is outside, named by that name,
// under the project of its folder; and an agent Arbor started whose session
// a script started again with Arbor's own launch is Arbor's again (its
// marks), under its own name and project, with one record.
func TestThreeKindsOfAgentKeepTheirNameProjectAndOrigin(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane) // Arbor's own
	d.Tmux("new-session", "-d", "-s", "hand", "-c", d.Project, "--", "claude", "--name", "hd")
	waitRow(d, pane, "hd")
	s := d.Screen(pane)
	t.Logf("the list with an Arbor agent and a hand agent:\n%s", s)
	if rowOf(s, name) == "" || len(rowsOf(s, "hand")) > 0 {
		t.Errorf("want rows %s and hd (the hand agent's --name, not its session's):\n%s", name, s)
	}
	// w asks to stop it as an agent Arbor did not start (its outside record).
	act(d, pane, "hd", "w", "w's question on the hand agent", func(s string) bool { return strings.Contains(s, "started outside Arbor; stop it?") })
	d.Keys(pane, "n")
	act(d, pane, name, "w", "w's question on Arbor's agent", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	d.Keys(pane, "n")

	// A script starts Arbor's agent again, with its own launch, in a new
	// session of the same name.
	line := argsOf(t, old.PID)
	i := strings.Index(line, "claude ")
	if i < 0 {
		t.Fatalf("no claude in %q", line)
	}
	args := regexp.MustCompile(`--settings (\{.*\}\})`).ReplaceAllStringFunc(line[i+len("claude "):], func(m string) string {
		v := strings.TrimPrefix(m, "--settings ")
		return "--settings '" + strings.ReplaceAll(v, "'", `'\''`) + "'"
	})
	if !strings.Contains(args, "--resume") {
		args += " --resume " + old.SessionID
	}
	launch := filepath.Join(d.Root, "relaunch.sh")
	if err := os.WriteFile(launch, []byte("cd '"+old.Cwd+"'\nexec claude "+args+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Tmux("kill-session", "-t", "="+name)
	d.Wait("its record to end", Timeout, func() bool {
		r := recordsNamed(t, d, name)
		return len(r) == 1 && strings.HasPrefix(r[0], "killed")
	})
	shell := d.Tmux("new-session", "-d", "-s", name, "-c", d.Project, "-P", "-F", "#{pane_id}", "exec sh")
	d.Type(shell, "sh "+launch)
	d.Keys(shell, "Enter")
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	t.Logf("after the script's relaunch:\n%s", d.Screen(pane))
	d.Wait("w to ask about "+name+" as Arbor's own", Timeout, func() bool {
		selectRow(d, pane, name)
		d.Keys(pane, "w")
		s = d.WaitScreen(pane, "w's answer", func(s string) bool {
			return strings.Contains(s, "Pause "+name+"?") || strings.Contains(s, "started outside Arbor") || strings.Contains(s, notMapped)
		})
		d.Keys(pane, "n")
		return strings.Contains(s, "Pause "+name+"?")
	})
	recs := recordsNamed(t, d, name)
	if len(recs) != 1 || strings.HasPrefix(recs[0], "killed") {
		t.Errorf("records of %s in the project after the relaunch: %q, want its one record, running", name, recs)
	}
}

// letterOf is the jump letter on an agent's list row ("" for none).
func letterOf(row string) string {
	f := strings.Fields(strings.NewReplacer("│", " ", "▎", " ").Replace(row))
	if len(f) >= 3 && len(f[0]) <= 2 && strings.ToUpper(f[0]) == f[0] {
		return f[0]
	}
	return ""
}

// Regression: :close gave the agent a new jump letter
// (F, then L, M, E; T then H), and so did w resuming a closed agent fresh.
// Seen with two Arbor windows and Claude Code listing sessions with no short
// id: the second window, whose copy of the record lags the first window's
// write, keyed the letter by the listing's conversation, and the record got a
// fresh one. The letter stays with the agent in both windows through :close,
// a pause and a fresh w, and :restart.
func TestAnAgentKeepsItsLetterThroughCloseAndRestart(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.NoShortIDs()
	d.LaggingList()
	pane := d.StartArbor("main")
	toList(d, pane)
	ready(d, pane) // another agent first: the one under test is not on the first letter
	two := d.StartArborWindow("main")
	toList(d, two)
	name := startInFolder(d, pane, "")
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	letter := letterOf(waitRow(d, pane, name, "idle"))
	if letter == "" || letterOf(waitRow(d, two, name)) != letter {
		t.Fatalf("no letter on %s's row, or the windows disagree:\n%s\n%s", name, d.Screen(pane), d.Screen(two))
	}
	key := recordKeyOf(t, d, name)
	same := func(after string) {
		t.Helper()
		// The shared letters file keeps the letter by the agent's record, and
		// by nothing else (regression: the letter sat on claude:term-<conversation>
		// and the record got a fresh one).
		var labels map[string]string
		d.Wait(after+": "+key+" to keep "+letter+" in labels.json", Timeout, func() bool {
			labels = labelsFile(t, d)
			if labels[key] != letter {
				return false
			}
			for k, l := range labels {
				if l == letter && k != key {
					return false
				}
			}
			return true
		})
		for _, p := range []string{pane, two} {
			// A few polls: the letter must not move once the new process is listed.
			// (A listing tmux has not mapped yet shows for a poll as a
			// terminal row, which has no letter at all.)
			watchFor(d, p, 6*time.Second, after+": the agent's letter changed", func(s string) bool {
				for _, r := range rowsOf(s, name) {
					if l := letterOf(r); l != "" && l != letter {
						return true
					}
				}
				return false
			})
			d.Wait(after+": its row with its letter", Timeout, func() bool {
				for _, r := range rowsOf(d.Screen(p), name) { // list rows only, never the bottom line
					if letterOf(r) == letter {
						return true
					}
				}
				return false
			})
		}
	}
	commandUntil(d, pane, "close "+name, "Close "+name+"?")
	confirm(d, pane, "Close "+name+"?")
	now := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	waitRow(d, pane, name, "idle")
	same(":close")
	// Paused with nothing said since the close, w starts it fresh.
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	d.Wait(name+" to run again", Timeout, func() bool { a, _, ok := agentIn(d, name); return ok && a.PID != now.PID })
	waitRow(d, pane, name, "idle")
	same("a fresh w")
	again, _, _ := agentIn(d, name)
	reply(d, pane, name, "after the fresh start")
	commandUntil(d, pane, "restart "+name, "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, again)
	d.WaitText(pane, "Restarted")
	waitRow(d, pane, name, "idle")
	same(":restart")
}

// recordKeyOf is the letters file's key of the record of the agent in tmux
// session name ("record:<project>:<node>").
func recordKeyOf(t *testing.T, d *Desk, name string) string {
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
			TmuxSession string `json:"tmux_session"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for id, n := range saved.Nodes {
		if n.TmuxSession == name {
			return "record:" + p.ID + ":" + id
		}
	}
	t.Fatalf("no record of %s", name)
	return ""
}

// labelsFile is the Arbor home's shared letters, by key.
func labelsFile(t *testing.T, d *Desk) map[string]string {
	t.Helper()
	var f struct {
		Labels map[string]string `json:"labels"`
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "labels.json"))
	if err == nil {
		_ = json.Unmarshal(data, &f)
	}
	return f.Labels
}
