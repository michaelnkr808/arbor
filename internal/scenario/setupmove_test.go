package scenario

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// "arbor setup" bringing running Claude sessions under Arbor: one in a pane
// on Arbor's own tmux server is taken over where it runs; one on another
// tmux server moves in when it is quit (Arbor continues the same
// conversation in its own tmux, once), unless it was continued somewhere
// else first.

// handClaude is the stand-in under a link in the desk's own folder: a
// session started by hand through it is the only claude this desk's setup
// sees (runSetupSeeing), so the sessions of whoever runs the suite and of
// the scenarios running beside it stay out.
func handClaude(d *Desk) string {
	d.T.Helper()
	link := filepath.Join(d.Root, "hand", "claude")
	if _, err := os.Lstat(link); err == nil {
		return link
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		d.T.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(d.bins.Dir, "claude"), link); err != nil {
		d.T.Fatal(err)
	}
	return link
}

// runSetupSeeing is runSetup with the scan seeing the running programs, but
// of the claude ones only those started through handClaude.
func runSetupSeeing(d *Desk, session string, args ...string) string {
	d.T.Helper()
	line := "trap : INT; /usr/bin/env ARBOR_SCENARIO_SETUP_CLAUDE_DIR=" + filepath.Dir(handClaude(d)) + " " + filepath.Join(d.bins.Dir, "arbor") + " --config-dir " + d.ArborHome + " setup"
	for _, a := range args {
		line += " " + a
	}
	line += "; echo setup-exit=$?; exec sleep 3600"
	return d.Tmux("new-session", "-d", "-s", session, "-x", "220", "-y", "70", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", "/bin/sh", "-c", line)
}

// repoAt makes a git repository in the desk's folder.
func repoAt(d *Desk, name string) string {
	d.T.Helper()
	dir := filepath.Join(d.Root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		d.T.Fatal(err)
	}
	d.Git(dir, "init", "-q", "-b", "main")
	return dir
}

// otherServer is a second private tmux server (its socket in the desk's
// folder), standing for the user's own tmux that is not Arbor's.
type otherServer struct {
	d      *Desk
	socket string
}

// newOtherServer is a second server; the test ends it (its server process,
// which takes its panes with it) before the desk's own cleanup runs.
func newOtherServer(d *Desk) *otherServer {
	o := &otherServer{d: d, socket: filepath.Join(d.Root, "sock", "other")}
	d.T.Cleanup(func() {
		out, err := o.tmuxErr("display-message", "-p", "#{pid}")
		if pid, _ := strconv.Atoi(strings.TrimSpace(out)); err == nil && pid > 1 {
			_ = syscall.Kill(pid, syscall.SIGTERM) // the server this test started
			deadline := time.Now().Add(Budget(5 * time.Second))
			for running(pid) && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
		}
	})
	return o
}

func (o *otherServer) tmuxErr(args ...string) (string, error) {
	cmd := exec.Command(o.d.bins.tmux, append([]string{"-u", "-S", o.socket, "-f", "/dev/null"}, args...)...)
	cmd.Env = o.d.env
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

func (o *otherServer) tmux(args ...string) string {
	o.d.T.Helper()
	out, err := o.tmuxErr(args...)
	if err != nil {
		o.d.T.Fatalf("tmux (other server) %v: %v\n%s", args, err, out)
	}
	return out
}

// claudeIn starts the stand-in by hand, by its full path, in a new session
// of the other server, and returns the pane.
func (o *otherServer) claudeIn(session, dir string, args ...string) string {
	o.d.T.Helper()
	full := append([]string{"new-session", "-d", "-s", session, "-x", "160", "-y", "40", "-P", "-F", "#{pane_id}", "-c", dir,
		"--", handClaude(o.d)}, args...)
	pane := o.tmux(full...)
	// The server stays when its last session ends (a hand session's /exit),
	// so the next claudeIn never meets a server that is still exiting
	// ("server exited unexpectedly" under load).
	o.tmux("set-option", "-s", "exit-empty", "off")
	return pane
}

func (o *otherServer) screen(pane string) string {
	out, _ := o.tmuxErr("capture-pane", "-p", "-t", pane)
	return out
}

// say types a line into a pane of the other server and presses Enter.
func (o *otherServer) say(pane, text string) {
	o.d.T.Helper()
	o.tmux("send-keys", "-t", pane, "-l", "--", text)
	o.tmux("send-keys", "-t", pane, "Enter")
}

// agentWith is the running stand-in whose folder is dir.
func agentWith(d *Desk, dir string) (Agent, bool) {
	for _, a := range d.Agents() {
		if a.Cwd == dir {
			return a, true
		}
	}
	return Agent{}, false
}

// callsWith is the stand-in's calls whose line has every word.
func callsWith(d *Desk, words ...string) []string {
	var out []string
	for _, l := range strings.Split(d.Calls(), "\n") {
		all := l != ""
		for _, w := range words {
			all = all && strings.Contains(l, w)
		}
		if all {
			out = append(out, l)
		}
	}
	return out
}

// savedNode is what the scenarios read of a record in a session file.
type savedNode struct {
	Title       string `json:"title"`
	Outside     bool   `json:"outside"`
	ResumeID    string `json:"resume_id"`
	ClaudePID   int    `json:"claude_pid"`
	TmuxSession string `json:"tmux_session"`
	AgentModel  string `json:"agent_model"`
}

// recordsIn is the records in the session file of the project of dir.
func recordsIn(d *Desk, dir string) []savedNode {
	d.T.Helper()
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(dir)
	if err != nil || !ok {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects", p.ID, "session.json"))
	if err != nil {
		return nil
	}
	var saved struct {
		Nodes map[string]savedNode `json:"nodes"`
	}
	if json.Unmarshal(data, &saved) != nil {
		return nil
	}
	var out []savedNode
	for _, n := range saved.Nodes {
		out = append(out, n)
	}
	return out
}

var sessionLine = regexp.MustCompile(`(\d+) \[ \] [^\n]*, running `)

// tickSessionAndYes ticks the one session line of the checklist in pane and
// says yes; it returns what setup printed.
func tickSessionAndYes(d *Desk, pane, action string) string {
	d.T.Helper()
	s := d.WaitText(pane, action, "Type a number")
	m := sessionLine.FindStringSubmatch(s)
	if m == nil {
		d.T.Fatalf("no session line to tick:\n%s", s)
	}
	d.Type(pane, m[1])
	d.Keys(pane, "Enter")
	d.WaitText(pane, m[1]+" [x] ")
	d.Type(pane, "y")
	d.Keys(pane, "Enter")
	return d.WaitText(pane, "setup-exit=0")
}

// movesFile is the desk's pending-moves.json.
func movesFile(d *Desk) string { return filepath.Join(d.ArborHome, "pending-moves.json") }

// A session in a pane on Arbor's own tmux server, ticked in setup, is taken
// over where it runs: its process stays, and it becomes an agent of the
// project its folder belongs to, with no new start.
func TestSetupTakesOverASessionOnArborsServer(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	shop := repoAt(d, "shop")
	hand := d.Tmux("new-session", "-d", "-s", "hand", "-x", "160", "-y", "40", "-P", "-F", "#{pane_id}", "-c", shop,
		"--", handClaude(d), "--model", "haiku")
	var a Agent
	d.Wait("the hand session to run", Timeout, func() bool { var ok bool; a, ok = agentWith(d, shop); return ok })
	starts := len(callsWith(d, ":: "))

	out := tickSessionAndYes(d, runSetupSeeing(d, "setup"), "takes it over where it runs")
	if !strings.Contains(out, "taken") {
		t.Fatalf("setup said:\n%s", out)
	}
	if _, err := os.Stat(movesFile(d)); !os.IsNotExist(err) {
		t.Errorf("a take-over wrote a pending move: %v", err)
	}

	arbor := d.StartArbor("main")
	toList(d, arbor)
	d.WaitScreen(arbor, "the session listed under shop's heading", func(s string) bool {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			if strings.Contains(l, "│ shop ") && i+1 < len(lines) && strings.Contains(lines[i+1], " hand ") {
				return true
			}
		}
		return false
	})
	// It is an agent Arbor did not start: w asks to stop it as such.
	act(d, arbor, "hand", "w", "w's question on the taken-over session", func(s string) bool { return strings.Contains(s, "started outside Arbor; stop it?") })
	d.Keys(arbor, "n")
	if p, ok := d.PaneOf(a.PID); !ok || p.ID != hand {
		t.Errorf("the session's process left its pane: %+v %v", p, ok)
	}
	for _, l := range callsWith(d, ":: ")[starts:] {
		if !strings.Contains(l, ":: agents") && !strings.Contains(l, ":: --version") {
			t.Errorf("Arbor started something for a take-over: %s", l)
		}
	}
}

// moveSetUp is a desk with a session on another tmux server, in its own
// repository, which has talked once, and which setup was told to move in.
func moveSetUp(t *testing.T) (d *Desk, o *otherServer, shop, pane string, a Agent) {
	d = New(t, bins)
	o = newOtherServer(d)
	shop = repoAt(d, "shop")
	pane = o.claudeIn("hand", shop, "--model", "haiku")
	d.Wait("the hand session to run", Timeout, func() bool { var ok bool; a, ok = agentWith(d, shop); return ok })
	o.say(pane, "hello")
	d.Wait("its answer", Timeout, func() bool { return strings.Contains(o.screen(pane), "ok: hello") })

	out := tickSessionAndYes(d, runSetupSeeing(d, "setup"), "moves in when you quit it")
	if !strings.Contains(out, "waiting") || !strings.Contains(out, "carries over: model haiku") {
		t.Fatalf("setup said:\n%s", out)
	}
	if _, err := os.Stat(movesFile(d)); err != nil {
		t.Fatalf("no pending move: %v", err)
	}
	return d, o, shop, pane, a
}

// A session on another tmux server, ticked, moves in once its process has
// ended: Arbor starts claude --resume on the same conversation once, in the
// same folder, in its own tmux, with --name and the carried-over model, and
// records it as its own agent in the folder's project.
func TestSetupMovesASessionInWhenItEnds(t *testing.T) {
	t.Parallel()
	d, o, shop, pane, a := moveSetUp(t)
	arbor := d.StartArbor("main")
	toList(d, arbor)

	// Nothing happens while it runs.
	time.Sleep(4 * time.Second)
	if got := callsWith(d, "--resume "+a.SessionID); len(got) != 0 {
		t.Fatalf("Arbor started the conversation while its session ran: %v", got)
	}

	o.say(pane, "/exit")
	d.Wait("Arbor to continue the conversation", Timeout, func() bool { return len(callsWith(d, "--resume "+a.SessionID)) > 0 })
	d.WaitText(arbor, "Moved in")
	time.Sleep(4 * time.Second) // more passes: still one start
	got := callsWith(d, "--resume "+a.SessionID)
	if len(got) != 1 {
		t.Fatalf("starts on the conversation: %v\n%s", got, d.Dump())
	}
	call := got[0]
	if !strings.Contains(call, " "+shop+" :: ") || !strings.Contains(call, "--name") || !strings.Contains(call, "--model haiku") {
		t.Errorf("the start was %q, want it in %s with --name and --model haiku", call, shop)
	}
	b, ok := agentWith(d, shop)
	if !ok || b.SessionID != a.SessionID {
		t.Fatalf("no stand-in runs the conversation in %s: %+v %v", shop, b, ok)
	}
	if _, ok := d.PaneOf(b.PID); !ok && !func() bool {
		for _, p := range d.Panes() {
			if childOf(b.PID, p.PID) {
				return true
			}
		}
		return false
	}() {
		t.Errorf("the moved session does not run in Arbor's tmux\n%s", d.Dump())
	}
	d.Wait("its record in shop's project", Timeout, func() bool {
		for _, n := range recordsIn(d, shop) {
			if !n.Outside && n.ResumeID == a.SessionID && n.TmuxSession != "" && n.AgentModel == "haiku" {
				return true
			}
		}
		return false
	})
	if _, err := os.Stat(movesFile(d)); !os.IsNotExist(err) {
		t.Errorf("the move stays after it was carried out: %v", err)
	}
}

// The main use: no Arbor window is open while the user keeps working in the
// ticked session and quits it; the Arbor window opened afterwards continues
// the conversation from where it was left, once.
func TestSetupMovesInAfterWorkWithNoArborOpen(t *testing.T) {
	t.Parallel()
	d, o, shop, pane, a := moveSetUp(t)
	o.say(pane, "more work")
	d.Wait("its answer", Timeout, func() bool { return strings.Contains(o.screen(pane), "ok: more work") })
	o.say(pane, "/exit")
	d.Wait("the hand session to end", Timeout, func() bool { _, ok := agentWith(d, shop); return !ok })

	arbor := d.StartArbor("main")
	toList(d, arbor)
	d.WaitText(arbor, "Moved in from where it was left")
	time.Sleep(4 * time.Second) // more passes: still one start
	got := callsWith(d, "--resume "+a.SessionID)
	if len(got) != 1 || !strings.Contains(got[0], " "+shop+" :: ") || !strings.Contains(got[0], "--model haiku") {
		t.Fatalf("starts on the conversation: %v\n%s", got, d.Dump())
	}
	b, ok := agentWith(d, shop)
	if !ok || b.SessionID != a.SessionID {
		t.Fatalf("no stand-in runs the conversation in %s: %+v %v", shop, b, ok)
	}
	if _, err := os.Stat(movesFile(d)); !os.IsNotExist(err) {
		t.Errorf("the move stays after it was carried out: %v", err)
	}
}

// The same, but the user resumed the conversation somewhere else before any
// Arbor window ran, and it still runs there: Arbor starts nothing, and says
// why.
func TestSetupMoveDroppedWhenResumedElsewhere(t *testing.T) {
	t.Parallel()
	d, o, shop, pane, a := moveSetUp(t)
	o.say(pane, "/exit")
	d.Wait("the hand session to end", Timeout, func() bool { _, ok := agentWith(d, shop); return !ok })
	o.claudeIn("again", shop, "--resume", a.SessionID)
	d.Wait("the resume elsewhere to run", Timeout, func() bool { b, ok := agentWith(d, shop); return ok && b.SessionID == a.SessionID })

	arbor := d.StartArbor("main")
	toList(d, arbor)
	s := d.WaitText(arbor, "Not moved in")
	if !strings.Contains(s, "resumed somewhere") {
		t.Errorf("the notice does not say why:\n%s", s)
	}
	d.Wait("the move to go", Timeout, func() bool { m, err := setupscan.LoadMoves(d.ArborHome); return err == nil && len(m) == 0 })
	// The notice points to "arbor setup", which shows the whole command
	// that continues it (the daily log hides conversation ids).
	if !strings.Contains(s, "Run \"arbor setup\" to see the command") {
		t.Errorf("the notice does not point to arbor setup:\n%s", s)
	}
	listed := d.WaitText(runSetupSeeing(d, "again", "--dry-run"), "setup-exit=")
	if !strings.Contains(listed, "Moves dropped lately: 1") || !strings.Contains(listed, "claude --resume "+a.SessionID) {
		t.Errorf("arbor setup does not list the dropped move with its command:\n%s", listed)
	}
	time.Sleep(3 * time.Second)
	if got := callsWith(d, "--resume "+a.SessionID); len(got) != 1 {
		t.Errorf("starts on the conversation: %v (want only the user's own)", got)
	}
	logged := false
	_ = filepath.Walk(d.ArborHome, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if data, rerr := os.ReadFile(path); rerr == nil && strings.Contains(string(data), "Setup move dropped") && strings.Contains(string(data), "resumed somewhere else") {
				logged = true
			}
		}
		return nil
	})
	if !logged {
		t.Errorf("no log line says why the move was dropped")
	}
}
