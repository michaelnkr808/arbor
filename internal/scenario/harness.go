// Package scenario drives the real Arbor program in a private tmux server, the
// way a person uses it, with the stand-in claude of internal/testkit/fakeagent.
// It is the scenario suite of rule 7 in docs/reference/development.md: every
// everyday flow (and every bug found in use) is one test in
// this package, run by scripts/check.sh.
//
// The idea in plain words: each test gets a desk of its own, a throwaway
// world with its own tmux server (its socket in the desk's own folder, never
// your real one), its own HOME (so ~/.claude is a temp folder too), its own
// Arbor home and a git repository as the project. Arbor runs in a pane of that
// server; the test presses keys with send-keys, waits until the screen or
// tmux shows what it expects (never a fixed sleep), and reads the end state.
// When the test ends, the server is killed, every process started from the
// desk's folder is stopped and the folder is removed, whether the test passed
// or not.
package scenario

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Bins are the programs a desk runs: Arbor itself and the stand-in claude.
// Build them once per test binary (Build) and hand them to every New.
type Bins struct {
	Dir    string // holds "arbor" and "claude"
	tmux   string
	gitDir string
}

// Build compiles Arbor and the stand-in claude into a new temp folder and
// returns it with a function that removes it. repo is the module root.
func Build(repo string) (Bins, func(), error) {
	dir, err := os.MkdirTemp("", "arbor-scenario-bin")
	if err != nil {
		return Bins{}, nil, err
	}
	done := func() { os.RemoveAll(dir) }
	for _, b := range []struct{ out, pkg string }{{"arbor", "./cmd/arbor"}, {"claude", "./internal/testkit/fakeagent"}} {
		args := []string{"build", "-o", filepath.Join(dir, b.out)}
		if b.out == "arbor" {
			// Its scenario hooks (a ps that fails on request: FailingPS);
			// they do nothing unless a desk turns them on.
			args = append(args, "-tags", "arbor_scenario")
			if raceEnabled {
				args = append(args, "-race") // the real flows run under the race detector too
			}
		}
		cmd := exec.Command("go", append(args, b.pkg)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			done()
			return Bins{}, nil, fmt.Errorf("go build %s: %v\n%s", b.pkg, err, out)
		}
	}
	// Stand-ins for the desktop notifiers, first on every desk's PATH, so the
	// real Arbor never posts a real notification while the suite runs. Each
	// appends its arguments to notifications.log in the desk's TMPDIR.
	for _, name := range []string{"osascript", "notify-send"} {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> \"$TMPDIR/notifications.log\"\nexit 0\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			done()
			return Bins{}, nil, err
		}
	}
	b, err := BinsIn(dir)
	if err != nil {
		done()
		return Bins{}, nil, err
	}
	return b, done, nil
}

func BinsIn(dir string) (Bins, error) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		return Bins{}, fmt.Errorf("tmux is not installed: %w", err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return Bins{}, fmt.Errorf("git is not installed: %w", err)
	}
	return Bins{Dir: dir, tmux: tmux, gitDir: filepath.Dir(git)}, nil
}

func (b Bins) Tmux() string { return b.tmux }

// Desk is one test's private world.
type Desk struct {
	T         testing.TB
	Root      string // everything below lives here
	Home      string // HOME of every program on the desk
	ArborHome string // Arbor's --config-dir
	Project   string // a git repository, the folder Arbor starts in
	bins      Bins
	socket    string
	env       []string
	watch     *watchdog
	// Arbor is the pane Arbor runs in (StartArbor sets it).
	Arbor string
}

var deskCount struct {
	sync.Mutex
	n int
}

// New makes a desk and registers its cleanup. It does not start Arbor.
func New(t testing.TB, bins Bins) *Desk {
	t.Helper()
	// A short folder in /tmp: a tmux socket path must stay under about 100
	// bytes, and the folders Go makes for tests are long on macOS.
	root, err := os.MkdirTemp(rootParent(), "arbsc")
	if err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	deskCount.Lock()
	deskCount.n++
	n := deskCount.n
	deskCount.Unlock()
	d := &Desk{T: t, Root: root, Home: filepath.Join(root, "home"), ArborHome: filepath.Join(root, "arbor"),
		Project: filepath.Join(root, "proj"), bins: bins, socket: "sc" + strconv.Itoa(n)}
	for _, dir := range []string{d.Home, d.ArborHome, d.Project, filepath.Join(root, "sock"), filepath.Join(root, "tmp"), filepath.Join(d.Home, ".fakeclaude")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(d.cleanup)
	if d.watch, err = startWatchdog(root, bins.tmux); err != nil {
		t.Fatalf("the desk's watchdog did not start: %v", err)
	}
	lang := "C.UTF-8"
	if runtime.GOOS == "darwin" {
		lang = "en_US.UTF-8"
	}
	d.env = []string{
		"PATH=" + strings.Join([]string{bins.Dir, filepath.Dir(bins.tmux), bins.gitDir, "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, ":"),
		"HOME=" + d.Home,
		"USER=scenario", "LOGNAME=scenario",
		"SHELL=/bin/sh",
		"TERM=xterm-256color",
		"LANG=" + lang,
		"TMPDIR=" + filepath.Join(root, "tmp"),
		"TMUX_TMPDIR=" + filepath.Join(root, "sock"),
		"XDG_CONFIG_HOME=" + filepath.Join(d.Home, ".config"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=scenario", "GIT_AUTHOR_EMAIL=scenario@example.invalid",
		"GIT_COMMITTER_NAME=scenario", "GIT_COMMITTER_EMAIL=scenario@example.invalid",
	}
	// Claude Code's /close is the user's own skill; :close refuses without
	// one, so every desk has one (NoCloseCommand takes it away).
	closeSkill := filepath.Join(d.Home, ".claude", "skills", "close", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(closeSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(closeSkill, []byte("---\nname: close\ndescription: end the session\n---\nSave notes, commit, end with a summary.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The first-run offer (cmd/arbor firstrun.go) would ask before every
	// desk's first Arbor, from a scan that sees every process on the
	// computer: the desk says no to it up front, by writing the answer a
	// person who said n leaves in Arbor's home. FreshHome takes it away.
	if err := os.WriteFile(filepath.Join(d.ArborHome, OfferFile), []byte("{\"answer\": \"no\", \"at\": \"2026-01-01T00:00:00Z\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Git(d.Project, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(d.Project, "README.md"), []byte("scenario project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Git(d.Project, "add", "README.md")
	d.Git(d.Project, "commit", "-q", "-m", "init")
	return d
}

// OfferFile is where Arbor remembers the answer to its first-run offer, in
// its home (cmd/arbor firstrun.go, docs/reference/data-files.md).
const OfferFile = "setup-offer.json"

// FreshHome makes the desk's Arbor home an unused one again: it removes the
// "no" New gave to the first-run offer, so the next Arbor may make it. Call
// it before the desk's first Arbor starts.
func (d *Desk) FreshHome() {
	d.T.Helper()
	if err := os.Remove(filepath.Join(d.ArborHome, OfferFile)); err != nil {
		d.T.Fatal(err)
	}
}

// Notifications is what the stand-in osascript and notify-send were asked to
// post on this desk, one line per call (empty when none).
func (d *Desk) Notifications() string {
	b, _ := os.ReadFile(filepath.Join(d.Root, "tmp", "notifications.log"))
	return string(b)
}

// Git runs git in dir with the desk's environment.
func (d *Desk) Git(dir string, args ...string) string {
	d.T.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = d.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		d.T.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TmuxErr runs tmux on the desk's server.
func (d *Desk) TmuxErr(args ...string) (string, error) {
	return runTmux(d.bins.tmux, d.env, append([]string{"-u", "-L", d.socket, "-f", "/dev/null"}, args...)...)
}

// Tmux runs tmux on the desk's server and fails the test when it fails.
func (d *Desk) Tmux(args ...string) string {
	d.T.Helper()
	out, err := d.TmuxErr(args...)
	if err != nil {
		d.T.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return out
}

// StartArbor starts Arbor in a new session of the desk's server, in the
// project folder, and returns its pane. The first Arbor starts the server.
func (d *Desk) StartArbor(session string) string {
	d.T.Helper()
	args := []string{"new-session", "-d", "-s", session, "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "-c", d.Project}
	args = append(args, "--", filepath.Join(d.bins.Dir, "arbor"), "--config-dir", d.ArborHome)
	pane := d.Tmux(args...)
	if d.Arbor == "" {
		d.Arbor = pane
	}
	return pane
}

// StartArborWindow starts another Arbor in a new window of an existing
// session (two Arbor windows in one tmux session) and returns its pane.
func (d *Desk) StartArborWindow(session string) string {
	d.T.Helper()
	return d.Tmux("new-window", "-d", "-t", "="+session+":", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", filepath.Join(d.bins.Dir, "arbor"), "--config-dir", d.ArborHome)
}

// Screen is what pane shows now.
func (d *Desk) Screen(pane string) string {
	d.T.Helper()
	out, err := d.TmuxErr("capture-pane", "-p", "-t", pane)
	if err != nil {
		return ""
	}
	return out
}

// escGap is the pause after an Esc: a key that follows an Esc too closely
// reads as Alt and that key.
const escGap = 250 * time.Millisecond

// Keys presses keys in pane, one send-keys each (tmux key names: "Enter",
// "Escape", "Down", or plain characters).
func (d *Desk) Keys(pane string, keys ...string) {
	d.T.Helper()
	for _, k := range keys {
		d.Tmux("send-keys", "-t", pane, k)
		if k == "Escape" {
			time.Sleep(escGap)
		}
	}
}

// Burst sends keys to pane in ONE tmux call, so they reach Arbor together in
// one read, the way a paste or a laggy ssh link delivers them.
func (d *Desk) Burst(pane string, keys ...string) {
	d.T.Helper()
	d.Tmux(append([]string{"send-keys", "-t", pane}, keys...)...)
}

// Press presses key in pane once and waits until ok holds for the screen. A
// key Arbor loses fails the test: it is never pressed again.
func (d *Desk) Press(pane, key, what string, ok func(string) bool) string {
	d.T.Helper()
	d.Keys(pane, key)
	return d.WaitScreen(pane, what+" after "+key, ok)
}

// Type types text into pane literally.
func (d *Desk) Type(pane, text string) {
	d.T.Helper()
	d.Tmux("send-keys", "-t", pane, "-l", "--", text)
}

// Wait polls ok until it holds, or fails the test after within, with the
// desk's state in the message.
func (d *Desk) Wait(what string, within time.Duration, ok func() bool) {
	d.T.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			d.T.Fatalf("timed out after %s waiting for %s\n%s", within, what, d.Dump())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// WaitScreen waits until pane's screen satisfies ok and returns that screen.
func (d *Desk) WaitScreen(pane, what string, ok func(string) bool) string {
	d.T.Helper()
	var s string
	d.Wait(what, Timeout, func() bool { s = d.Screen(pane); return ok(s) })
	return s
}

// WaitText waits until pane shows every one of texts.
func (d *Desk) WaitText(pane string, texts ...string) string {
	d.T.Helper()
	return d.WaitScreen(pane, fmt.Sprintf("%q on screen", texts), func(s string) bool {
		for _, t := range texts {
			if !strings.Contains(s, t) {
				return false
			}
		}
		return true
	})
}

// Timeout is how long a wait lasts by default.
var Timeout = 30 * time.Second

const baseTimeout = 30 * time.Second

const (
	quietPS     = 250 * time.Millisecond
	quietTmux   = 25 * time.Millisecond
	budgetLimit = 4.0
)

var budgetFactor = 1.0

func Budget(d time.Duration) time.Duration { return time.Duration(float64(d) * budgetFactor) }

type Machine struct {
	PS        time.Duration
	Processes int
	Tmux      time.Duration
	Load      float64
	Cores     int
}

func (m Machine) Factor(limit float64) float64 {
	f := 1.0
	for _, x := range []float64{float64(m.PS) / float64(quietPS), float64(m.Tmux) / float64(quietTmux), m.Load / float64(max(m.Cores, 1))} {
		f = max(f, x)
	}
	return min(f, max(limit, 1))
}

func SetBudget(factor float64) {
	budgetFactor = factor
	Timeout = Budget(baseTimeout)
}

func BudgetLimit(testTimeout time.Duration) float64 {
	if testTimeout <= 0 {
		return budgetLimit
	}
	return min(budgetLimit, float64(testTimeout)/float64(4*baseTimeout))
}

func LookAtMachine(tmux string) (Machine, error) {
	m := Machine{Cores: runtime.NumCPU()}
	var err error
	if m.PS, m.Processes, err = timePS(); err != nil {
		return m, err
	}
	if m.Tmux, err = timeTmux(tmux); err != nil {
		return m, err
	}
	m.Load, err = loadAverage()
	return m, err
}

func median(ds []time.Duration) time.Duration {
	slices.Sort(ds)
	return ds[len(ds)/2]
}

func timePS() (time.Duration, int, error) {
	var took []time.Duration
	n := 0
	for range 3 {
		start := time.Now()
		out, err := exec.Command("ps", "-axww", "-o", "uid=,pid=,ppid=,tty=,lstart=,command=").Output()
		if err != nil {
			return 0, 0, fmt.Errorf("ps: %w", err)
		}
		took = append(took, time.Since(start))
		n = strings.Count(string(out), "\n")
	}
	return median(took), n, nil
}

func timeTmux(tmux string) (time.Duration, error) {
	dir, err := os.MkdirTemp(rootParent(), "arbprobe")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	wd, err := startWatchdog(dir, tmux)
	if err != nil {
		return 0, err
	}
	defer wd.stop(Budget(10 * time.Second))
	if err := os.MkdirAll(filepath.Join(dir, "sock"), 0o700); err != nil {
		return 0, err
	}
	socket := filepath.Join(dir, "sock", "s")
	conf := filepath.Join(dir, "tmux.conf")
	if err := os.WriteFile(conf, []byte("set -s exit-empty off\n"), 0o600); err != nil {
		return 0, err
	}
	env := tmuxEnv(dir)
	if out, err := runTmux(tmux, env, "-S", socket, "-f", conf, "start-server"); err != nil {
		return 0, fmt.Errorf("tmux start-server: %v: %s", err, out)
	}
	defer func() { _, _ = runTmux(tmux, env, "-S", socket, "kill-server") }()
	var took []time.Duration
	for range 3 {
		start := time.Now()
		if out, err := runTmux(tmux, env, "-S", socket, "show-options", "-s", "exit-empty"); err != nil {
			return 0, fmt.Errorf("tmux show-options: %v: %s", err, out)
		}
		took = append(took, time.Since(start))
	}
	return median(took), nil
}

func loadAverage() (float64, error) {
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(data))
		if len(f) > 0 {
			return strconv.ParseFloat(f[0], 64)
		}
	}
	out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return 0, fmt.Errorf("load average: %w", err)
	}
	f := strings.Fields(strings.Trim(strings.TrimSpace(string(out)), "{}"))
	if len(f) == 0 {
		return 0, fmt.Errorf("load average: %q", out)
	}
	return strconv.ParseFloat(f[0], 64)
}

// Pane is one tmux pane.
type Pane struct {
	ID, Session, Command string
	PID                  int
	Window               string
}

// Panes lists every pane on the server.
func (d *Desk) Panes() []Pane {
	d.T.Helper()
	out, err := d.TmuxErr("list-panes", "-a", "-F", "#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{window_id}")
	if err != nil {
		return nil
	}
	var panes []Pane
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 5 {
			continue
		}
		pid, _ := strconv.Atoi(f[3])
		panes = append(panes, Pane{ID: f[0], Session: f[1], Command: f[2], PID: pid, Window: f[4]})
	}
	return panes
}

// WindowPanes lists the panes in the window of pane.
func (d *Desk) WindowPanes(pane string) []string {
	out, err := d.TmuxErr("list-panes", "-t", pane, "-F", "#{pane_id}")
	if err != nil {
		return nil
	}
	return strings.Fields(out)
}

// Sessions lists the tmux sessions by name.
func (d *Desk) Sessions() []string {
	out, err := d.TmuxErr("list-sessions", "-F", "#{session_name}")
	if err != nil {
		return nil
	}
	names := strings.Fields(out)
	sort.Strings(names)
	return names
}

// HasSession reports whether a tmux session of that exact name exists.
func (d *Desk) HasSession(name string) bool {
	_, err := d.TmuxErr("has-session", "-t", "="+name)
	return err == nil
}

// Agent is one live stand-in claude, as the "claude agents" list has it.
type Agent struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Cwd       string `json:"cwd"`
	Status    string `json:"status"`
}

// Agents lists the stand-in claudes that are running, by name.
func (d *Desk) Agents() []Agent {
	files, _ := filepath.Glob(filepath.Join(d.Home, ".fakeclaude", "live", "*.json"))
	var out []Agent
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var a Agent
		if json.Unmarshal(data, &a) != nil || a.PID <= 1 || syscall.Kill(a.PID, 0) != nil {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PaneOf is the pane whose process is pid (the stand-in runs as the pane's
// own process, through env), or "".
func (d *Desk) PaneOf(pid int) (Pane, bool) {
	for _, p := range d.Panes() {
		if p.PID == pid {
			return p, true
		}
	}
	return Pane{}, false
}

// NoShortIDs makes the stand-in list its sessions as Claude Code 2.1.336
// does: with no short id (Arbor lists them as term-<conversation>).
func (d *Desk) NoShortIDs() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "no-ids"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// NoSessionIDFlag makes the stand-in act as a Claude Code too old to know
// --session-id: its --help leaves the flag out, and a start given it stops
// at once with an error.
func (d *Desk) NoSessionIDFlag() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "no-session-id"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// LaggingList makes the stand-in's list keep an ended process for a few
// seconds after it exits, as Claude Code's list lags a stop.
func (d *Desk) LaggingList() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "lagging-list"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// SlowToList makes the stand-in's list show a new process only a few
// seconds after it started, as Claude Code's list does: until then Arbor
// shows the agent it started by its tmux session alone ("starting").
func (d *Desk) SlowToList() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "slow-list"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// HideFromList keeps the stand-in agent called name off the list until
// ShowInList, as a list that has not caught up with its new process yet:
// Arbor shows an agent it started meanwhile by its tmux session alone
// ("starting").
func (d *Desk) HideFromList(name string) {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "hide-list"), []byte(name+"\n"), 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// ShowInList ends HideFromList.
func (d *Desk) ShowInList() {
	d.T.Helper()
	if err := os.Remove(filepath.Join(d.Home, ".fakeclaude", "hide-list")); err != nil && !os.IsNotExist(err) {
		d.T.Fatal(err)
	}
}

// FailingPS gives the Arbor of this desk a ps that fails while PSOff is on
// (agentsview psfail_scenario.go): its reads of process start times give no
// answer, as when ps fails. Call it before StartArbor: the tmux server keeps
// the environment it was started with.
func (d *Desk) FailingPS() {
	d.T.Helper()
	if d.Arbor != "" {
		d.T.Fatal("FailingPS after Arbor started")
	}
	d.env = append(d.env, "ARBOR_SCENARIO_PS_FAIL="+filepath.Join(d.Root, "ps-off"))
}

// PSOff turns the failing ps of FailingPS on (true) or off.
func (d *Desk) PSOff(off bool) {
	d.T.Helper()
	path := filepath.Join(d.Root, "ps-off")
	var err error
	if off {
		err = os.WriteFile(path, nil, 0o644)
	} else if err = os.Remove(path); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		d.T.Fatal(err)
	}
}

// AskTrust makes every new stand-in in a folder it has not trusted yet ask
// Claude's folder-trust question first.
func (d *Desk) AskTrust() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "ask-trust"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// AskTrust2335 is AskTrust with the question drawn as Claude Code 2.1.335 does:
// no numbers, "No, exit" first and under the cursor, "Yes, I trust this folder
// and its repository" second (the question for a folder inside a repository).
func (d *Desk) AskTrust2335() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "ask-trust"), []byte("2.1.335\n"), 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// NoCloseCommand takes away the desk's /close skill (New gives every desk
// one in its HOME's .claude), as on a new user's machine.
func (d *Desk) NoCloseCommand() {
	d.T.Helper()
	if err := os.RemoveAll(filepath.Join(d.Home, ".claude", "skills", "close")); err != nil {
		d.T.Fatal(err)
	}
}

// AskAddDir makes every new stand-in started with --add-dir ask Claude's
// "Adding a new directory" question first (until it is answered yes for that folder).
func (d *Desk) AskAddDir() {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "ask-adddir"), nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// Calls is the stand-in claude's call log: one line per call.
func (d *Desk) Calls() string {
	data, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "calls.log"))
	return string(data)
}

// Dump is the desk's state for a failure message: every pane's screen and
// the end of the stand-in's call log.
func (d *Desk) Dump() string {
	var b strings.Builder
	for _, p := range d.Panes() {
		fmt.Fprintf(&b, "---- pane %s (session %s, %s, pid %d, window %s) ----\n%s\n", p.ID, p.Session, p.Command, p.PID, p.Window, d.Screen(p.ID))
	}
	calls := strings.Split(strings.TrimSpace(d.Calls()), "\n")
	var keep []string
	for _, c := range calls {
		if !strings.Contains(c, ":: agents") {
			keep = append(keep, c)
		}
	}
	if len(keep) > 15 {
		keep = keep[len(keep)-15:]
	}
	fmt.Fprintf(&b, "---- claude calls (not agents) ----\n%s\n", strings.Join(keep, "\n"))
	fmt.Fprintf(&b, "---- saved records ----\n%s", d.savedRecords())
	fmt.Fprintf(&b, "---- daily log ----\n%s", d.dayLog(80))
	return b.String()
}

func (d *Desk) dayLog(last int) string {
	files, _ := filepath.Glob(filepath.Join(d.ArborHome, "log", "*.md"))
	sort.Strings(files)
	var lines []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines = append(lines, strings.Split(strings.TrimRight(string(data), "\n"), "\n")...)
	}
	if len(lines) > last {
		lines = lines[len(lines)-last:]
	}
	return strings.Join(lines, "\n") + "\n"
}

func (d *Desk) savedRecords() string {
	files, _ := filepath.Glob(filepath.Join(d.ArborHome, "projects", "*", "session.json"))
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var saved struct {
			Nodes map[string]map[string]any `json:"nodes"`
		}
		if json.Unmarshal(data, &saved) != nil {
			fmt.Fprintf(&b, "%s: unreadable\n", f)
			continue
		}
		ids := make([]string, 0, len(saved.Nodes))
		for id := range saved.Nodes {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			n := saved.Nodes[id]
			if n["tmux_session"] == nil && n["resume_id"] == nil {
				continue
			}
			var parts []string
			for _, k := range []string{"title", "status", "tmux_session", "asked_name", "resume_id", "agent_pid", "outside", "paused", "stopped_by_restart", "ended_by_you"} {
				if v, ok := n[k]; ok {
					parts = append(parts, fmt.Sprintf("%s=%v", k, v))
				}
			}
			fmt.Fprintf(&b, "%s %s %s\n", filepath.Base(filepath.Dir(f)), id, strings.Join(parts, " "))
		}
	}
	return b.String()
}

// rootParent is the folder the desks' folders are made in: $ARBOR_SCENARIO_ROOT
// when set (scripts/check.sh sets it to a folder of its own, which it removes,
// with every tmux server in it, even when a test hangs or the run is stopped),
// else /tmp. A short path: a tmux socket path must stay under about 100
// bytes, and the folders Go makes for tests are long on macOS.
func rootParent() string {
	if p := os.Getenv("ARBOR_SCENARIO_ROOT"); p != "" {
		return p
	}
	return "/tmp"
}

// cleanup kills the desk's tmux servers and every process the desk started,
// stops the desk's watchdog, and removes the desk's folder (with its
// sockets). The processes are each server and all its descendants (Arbor,
// the agents, a shell an agent was wrapped in and what runs below it) and
// every process in their process groups (one that left its pane keeps its
// group), read before the servers are killed (sweep). One still running a
// while after the servers are gone, and still the same process (its start
// time), is killed outright and reported.
func (d *Desk) cleanup() {
	grace := Budget(5 * time.Second)
	left, err := sweep(d.Root, d.bins.tmux, grace)
	if err != nil {
		d.T.Errorf("cleanup could not list the desk's processes: %v", err)
	}
	if len(left) > 0 {
		d.T.Errorf("processes still running %s after the desk's servers were killed (now killed): %s", grace, strings.Join(left, "; "))
	}
	if os.Getenv("ARBOR_SCENARIO_KEEP") != "" {
		d.T.Logf("kept the desk's folder %s (ARBOR_SCENARIO_KEEP)", d.Root)
	} else {
		_ = os.RemoveAll(d.Root)
	}
	if d.watch != nil && !d.watch.stop(Budget(10*time.Second)) {
		d.T.Errorf("the desk's watchdog (pid %d) did not end after the desk did", d.watch.pid)
	}
}

// parentTable maps every process to its parent.
func parentTable() (map[int]int, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	up := map[int]int{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 {
			p, _ := strconv.Atoi(f[0])
			pp, _ := strconv.Atoi(f[1])
			up[p] = pp
		}
	}
	return up, nil
}

// below reports whether pid runs below ancestor in table.
func below(table map[int]int, pid, ancestor int) bool {
	for i := 0; i < 64 && pid > 1; i++ {
		pid = table[pid]
		if pid == ancestor {
			return true
		}
	}
	return false
}

// running reports whether pid is a live process: not gone, not a zombie
// waiting to be reaped, and not one on its way out (ps no longer shows its
// command line).
func running(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=,command=", "-p", strconv.Itoa(pid)).Output()
	f := strings.Fields(string(out))
	return err == nil && len(f) >= 2 && !strings.HasPrefix(f[0], "Z")
}

// describe is each pid with its command line, for a failure message.
func describe(pids []int) string {
	var parts []string
	for _, pid := range pids {
		out, _ := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
		parts = append(parts, fmt.Sprintf("%d %s", pid, strings.TrimSpace(string(out))))
	}
	return strings.Join(parts, "; ")
}

// childOf reports whether process pid runs below process parent.
func childOf(pid, parent int) bool {
	table, err := parentTable()
	return err == nil && below(table, pid, parent)
}
