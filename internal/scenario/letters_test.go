package scenario

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Jump letters through the everyday stops and starts, as a user met them:
// Claude Code lists sessions with no short id, its list lags a
// stop, and two Arbor windows are open. A letter is the agent's record's for
// the record's whole life: no stop or start of the agent moves it, the
// shared letters file holds it under the record's key and under nothing
// else, and an agent Arbor did not start never gets it.

// letterDesk is a desk as a user ran it: no short ids, a lagging list,
// two Arbor windows in one session, and one agent started first (so the
// agent under test is not on the first letter).
func letterDesk(t *testing.T) (d *Desk, one, two string) {
	t.Helper()
	d = New(t, bins)
	d.NoShortIDs()
	d.LaggingList()
	d.SlowToList()
	one = d.StartArbor("main")
	toList(d, one)
	ready(d, one)
	two = d.StartArborWindow("main")
	toList(d, two)
	return d, one, two
}

// letterIn is the agent's letter in pane once it has one, the same in every
// row of it.
func letterIn(d *Desk, pane, name string) string {
	d.T.Helper()
	letter := ""
	d.Wait(name+"'s letter", Timeout, func() bool {
		letter = ""
		for _, r := range rowsOf(d.Screen(pane), name) {
			if l := letterOf(r); l != "" {
				letter = l
			}
		}
		return letter != ""
	})
	return letter
}

// lettered starts the check of one agent's letter: its letter in both
// windows (they agree) and its record's key in the letters file.
type lettered struct {
	d            *Desk
	panes        []string
	name, letter string
	key          string
}

func letterOfAgent(d *Desk, name string, panes ...string) *lettered {
	d.T.Helper()
	letter := letterIn(d, panes[0], name)
	for _, p := range panes[1:] {
		d.Wait(name+"'s letter "+letter+" in the other window", Timeout, func() bool {
			for _, r := range rowsOf(d.Screen(p), name) {
				if letterOf(r) == letter {
					return true
				}
			}
			return false
		})
	}
	return &lettered{d: d, panes: panes, name: name, letter: letter, key: recordKeyOf(d.T.(*testing.T), d, name)}
}

// same checks, after a step, that the agent still has its letter: in the
// letters file only its record's key holds it, and no key of a passing
// listing (tmux:<session>, claude:<id>) is left there; on the screen of each
// window none of its rows shows another letter for some polls, and a row
// shows its letter.
func (l *lettered) same(after string) {
	d := l.d
	d.T.Helper()
	var labels map[string]string
	d.Wait(after+": "+l.key+" to keep "+l.letter+" in labels.json, and no listing's key there", Timeout, func() bool {
		labels = labelsFile(d.T.(*testing.T), d)
		if labels[l.key] != l.letter {
			return false
		}
		for k, v := range labels {
			if v == l.letter && k != l.key || !strings.HasPrefix(k, "record:") && !strings.HasPrefix(k, "outside:") {
				return false
			}
		}
		return true
	})
	for _, p := range l.panes {
		watchFor(d, p, 6*time.Second, after+": "+l.name+"'s letter changed from "+l.letter, func(s string) bool {
			for _, r := range rowsOf(s, l.name) {
				if x := letterOf(r); x != "" && x != l.letter {
					return true
				}
			}
			return false
		})
		d.Wait(after+": "+l.name+"'s row with "+l.letter, Timeout, func() bool {
			for _, r := range rowsOf(d.Screen(p), l.name) {
				if letterOf(r) == l.letter {
					return true
				}
			}
			return false
		})
	}
}

// kept checks, while the agent's row shows no letter (paused), that its
// record's key keeps the letter in the letters file, and nothing else holds it.
func (l *lettered) kept(after string) {
	d := l.d
	d.T.Helper()
	d.Wait(after+": "+l.key+" to keep "+l.letter+" in labels.json", Timeout, func() bool {
		labels := labelsFile(d.T.(*testing.T), d)
		if labels[l.key] != l.letter {
			return false
		}
		for k, v := range labels {
			if v == l.letter && k != l.key {
				return false
			}
		}
		return true
	})
}

// listRow waits until a list row of name (never the bottom line, which
// names the agent too) says word.
func listRow(d *Desk, pane, name, word string) {
	d.T.Helper()
	d.Wait("a list row of "+name+" to say "+word, Timeout, func() bool {
		for _, r := range rowsOf(d.Screen(pane), name) {
			if strings.Contains(r, word) {
				return true
			}
		}
		return false
	})
}

// say types text into the agent's own pane and waits for its answer there
// and for its row to be idle again.
func say(d *Desk, pane, name, text string) {
	d.T.Helper()
	tellAgent(d, name, text)
	d.Wait(name+"'s answer to "+text, Timeout, func() bool {
		_, p, ok := agentIn(d, name)
		return ok && strings.Contains(d.Screen(p.ID), "ok: "+text)
	})
	listRow(d, pane, name, "idle")
}

// pause pauses the agent with w and waits for its paused row.
func pause(d *Desk, pane, name string) {
	d.T.Helper()
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok })
	listRow(d, pane, name, "paused")
}

// resume resumes a paused agent with w and waits until it runs and its row
// is idle; it returns the notice w gave.
func resume(d *Desk, pane, name string) (Agent, string) {
	d.T.Helper()
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	s := d.WaitText(pane, "Resumed "+name)
	var a Agent
	d.Wait(name+" to run again", Timeout, func() bool {
		var ok bool
		a, _, ok = agentIn(d, name)
		return ok
	})
	listRow(d, pane, name, "idle")
	return a, bottomAndCursor(s)
}

// closeAgent runs :close on the agent and waits for its new conversation.
func closeAndWait(d *Desk, pane, name string) Agent {
	d.T.Helper()
	old, _, _ := agentIn(d, name)
	commandUntil(d, pane, "close "+name, "Close "+name+"?")
	confirm(d, pane, "Close "+name+"?")
	now := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	listRow(d, pane, name, "idle")
	return now
}

// restartAgent runs :restart on the agent and waits for it to continue its
// conversation.
func restartAgent(d *Desk, pane, name string) {
	d.T.Helper()
	old, _, _ := agentIn(d, name)
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart "+name, "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	d.WaitText(pane, "Restarted")
	listRow(d, pane, name, "idle")
}

func TestALetterStaysThroughClose(t *testing.T) {
	t.Parallel()
	d, one, two := letterDesk(t)
	name := startInFolder(d, one, "")
	reply(d, one, name, "first message for "+name)
	l := letterOfAgent(d, name, one, two)
	closeAndWait(d, one, name)
	l.same(":close")
	say(d, one, name, "after the close")
	closeAndWait(d, one, name)
	l.same("a second :close")
}

func TestALetterStaysThroughPauseAndAFreshW(t *testing.T) {
	t.Parallel()
	d, one, two := letterDesk(t)
	name := startAgent(d, one) // never spoken to: w starts it fresh
	l := letterOfAgent(d, name, one, two)
	pause(d, one, name)
	l.kept("the pause")
	_, said := resume(d, one, name)
	if !strings.Contains(said, "fresh") {
		t.Logf("w said %q (want a fresh start)", said)
	}
	l.same("a fresh w")
	say(d, one, name, "something to close")
	closeAndWait(d, one, name) // then again after a :close, as a user did
	l.same(":close")
	pause(d, one, name)
	resume(d, one, name)
	l.same("a fresh w after :close")
}

func TestALetterStaysThroughPauseAndAContinuingW(t *testing.T) {
	t.Parallel()
	d, one, two := letterDesk(t)
	name := startInFolder(d, one, "")
	reply(d, one, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	l := letterOfAgent(d, name, one, two)
	pause(d, one, name)
	resume(d, one, name)
	waitSameConversation(d, name, old)
	l.same("a continuing w")
	say(d, one, name, "after the resume")
	pause(d, one, name)
	resume(d, one, name)
	l.same("a second continuing w")
}

func TestALetterStaysThroughRestart(t *testing.T) {
	t.Parallel()
	d, one, two := letterDesk(t)
	name := startAgent(d, one)
	reply(d, one, name, "first message for "+name)
	l := letterOfAgent(d, name, one, two)
	restartAgent(d, one, name)
	l.same(":restart")
	say(d, one, name, "after the restart")
	restartAgent(d, one, name)
	l.same("a second :restart")
}

// Regression: a home an earlier build wrote (agents started
// and spoken to there) keeps each agent's letter when this build opens it,
// and through :restart, :close, a fresh w and a continuing w.
func TestALetterStaysOnAHomeCarriedOverFromMain(t *testing.T) {
	t.Parallel()
	old := oldArborBin(t)
	d := New(t, bins)
	d.NoShortIDs()
	d.LaggingList()
	d.SlowToList()
	pane := startArborBin(d, old, "before")
	toList(d, pane)
	folder := startInFolder(d, pane, "")
	reply(d, pane, folder, "first message for "+folder)
	wt := startAgent(d, pane)
	reply(d, pane, wt, "first message for "+wt)
	was := map[string]string{folder: letterIn(d, pane, folder), wt: letterIn(d, pane, wt)}
	d.Tmux("kill-session", "-t", "=before") // the owner quits the old build
	one := d.StartArbor("main")
	toList(d, one)
	two := d.StartArborWindow("main")
	toList(d, two)
	f := letterOfAgent(d, folder, one, two)
	w := letterOfAgent(d, wt, one, two)
	if f.letter != was[folder] || w.letter != was[wt] {
		t.Errorf("letters on the old build %v, on this one %s %s, %s %s", was, folder, f.letter, wt, w.letter)
	}
	f.same("opened")
	w.same("opened")
	restartAgent(d, one, wt)
	w.same(":restart")
	closeAndWait(d, one, wt)
	w.same(":close")
	pause(d, one, wt)
	resume(d, one, wt) // nothing said since the close: fresh
	w.same("a fresh w")
	closeAndWait(d, one, folder)
	f.same(":close")
	say(d, one, folder, "after the close")
	pause(d, one, folder)
	resume(d, one, folder) // continuing
	f.same("a continuing w")
	w.same("the end")
}

// Review: a claude the owner starts by hand in the session
// of a paused agent is an agent Arbor did not start, and never gets the
// paused agent's letter (two rows, one letter).
func TestAHandClaudeInAPausedAgentsSessionGetsNoLetterOfIts(t *testing.T) {
	t.Parallel()
	d, one, two := letterDesk(t)
	name, _ := ready(d, one)
	l := letterOfAgent(d, name, one, two)
	pause(d, one, name)
	if d.HasSession(name) {
		d.Tmux("new-window", "-d", "-t", "="+name+":", "-c", d.Project, "--", "claude")
	} else {
		d.Tmux("new-session", "-d", "-s", name, "-c", d.Project, "--", "claude")
	}
	for _, p := range []string{one, two} {
		d.Wait("the hand claude's row in "+p, Timeout, func() bool {
			for _, r := range rowsOf(d.Screen(p), name) {
				if strings.Contains(r, "idle") {
					return true
				}
			}
			return false
		})
		watchFor(d, p, 8*time.Second, "the hand claude got "+name+"'s letter "+l.letter, func(s string) bool {
			for _, r := range rowsOf(s, name) {
				if !strings.Contains(r, "paused") && letterOf(r) == l.letter {
					return true
				}
			}
			return false
		})
	}
	// In a moment it gets a letter of its own, in both windows.
	own := ""
	for _, p := range []string{one, two} {
		d.Wait("the hand claude's own letter in "+p, Timeout, func() bool {
			for _, r := range rowsOf(d.Screen(p), name) {
				if x := letterOf(r); !strings.Contains(r, "paused") && x != "" && (own == "" || x == own) {
					own = x
					return true
				}
			}
			return false
		})
	}
	if own == l.letter {
		t.Errorf("the hand claude has the paused agent's letter %s", own)
	}
	labels := labelsFile(t, d)
	if labels[l.key] != l.letter {
		t.Errorf("the paused agent's record lost its letter: %v", labels)
	}
	for k, v := range labels {
		if v == l.letter && k != l.key {
			t.Errorf("letter %s is held by %s too: %v", l.letter, k, labels)
		}
	}
}

// homeWriter is main just before the letters change: the build a carried-over home was
// written by.
const homeWriter = "a0481358"

var oldArbor struct {
	once sync.Once
	path string
	err  error
}

// oldArborBin builds Arbor as of homeWriter (once per test binary), next to
// the other programs.
func oldArborBin(t *testing.T) string {
	t.Helper()
	oldArbor.once.Do(func() {
		repo, err := filepath.Abs("../..")
		if err != nil {
			oldArbor.err = err
			return
		}
		if exec.Command("git", "-C", repo, "cat-file", "-e", homeWriter+"^{commit}").Run() != nil {
			oldArbor.err = fmt.Errorf("commit %s is not in this clone", homeWriter)
			return
		}
		src := filepath.Join(bins.Dir, "src-"+homeWriter)
		if err := os.MkdirAll(src, 0o755); err != nil {
			oldArbor.err = err
			return
		}
		if out, err := exec.Command("sh", "-c", "git -C \"$1\" archive "+homeWriter+" | tar -x -C \"$2\"", "sh", repo, src).CombinedOutput(); err != nil {
			oldArbor.err = fmt.Errorf("git archive: %v\n%s", err, out)
			return
		}
		out := filepath.Join(bins.Dir, "arbor-"+homeWriter)
		cmd := exec.Command("go", "build", "-o", out, "./cmd/arbor")
		cmd.Dir = src
		if b, err := cmd.CombinedOutput(); err != nil {
			oldArbor.err = fmt.Errorf("go build: %v\n%s", err, b)
			return
		}
		oldArbor.path = out
	})
	if oldArbor.err != nil {
		t.Skipf("no Arbor of %s to write the home: %v", homeWriter, oldArbor.err)
	}
	return oldArbor.path
}

// startArborBin is StartArbor with another build of Arbor.
func startArborBin(d *Desk, bin, session string) string {
	d.T.Helper()
	pane := d.Tmux("new-session", "-d", "-s", session, "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", bin, "--config-dir", d.ArborHome)
	if d.Arbor == "" {
		d.Arbor = pane
	}
	return pane
}
