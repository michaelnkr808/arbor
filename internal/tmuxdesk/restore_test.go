package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The leftover checks: every check on its own must
// stop a reuse, and a real private tmux server shows the reuse and the name-2
// fallback.

// cleanShell is a session's list-panes line for the bare shell a restart
// leaves: one window, one pane, alive, zsh in dir, no start command.
func cleanShell(dir string) LeftoverFacts {
	return LeftoverFacts{
		Panes:   "0\t1\t1\t0\t%3\t500\tzsh\t" + dir + "\t\n",
		Dir:     dir,
		Parents: map[int]int{500: 1, 600: 1},
		Args:    map[int]string{500: "-zsh"},
	}
}

func TestCheckLeftoverAcceptsOnlyTheBareShell(t *testing.T) {
	dir := t.TempDir()
	if lp, why := CheckLeftover(cleanShell(dir)); why != "" || lp.Pane != "%3" || lp.PID != 500 {
		t.Fatalf("clean shell: %+v %q", lp, why)
	}
	cases := map[string]func(f *LeftoverFacts){
		"marked":            func(f *LeftoverFacts) { f.Marked = true },
		"someone attached":  func(f *LeftoverFacts) { f.Panes = "1" + strings.TrimPrefix(f.Panes, "0") },
		"two panes":         func(f *LeftoverFacts) { f.Panes += "0\t1\t2\t0\t%4\t501\tzsh\t" + dir + "\t\n" },
		"two windows":       func(f *LeftoverFacts) { f.Panes = strings.Replace(f.Panes, "0\t1\t1", "0\t2\t1", 1) },
		"dead pane":         func(f *LeftoverFacts) { f.Panes = strings.Replace(f.Panes, "\t0\t%3", "\t1\t%3", 1) },
		"start command":     func(f *LeftoverFacts) { f.Panes = strings.TrimSuffix(f.Panes, "\n") + "claude --resume x\n" },
		"not a shell":       func(f *LeftoverFacts) { f.Panes = strings.Replace(f.Panes, "zsh", "vim", 1) },
		"process not shell": func(f *LeftoverFacts) { f.Args[500] = "/usr/bin/python3 x.py" },
		"a child runs":      func(f *LeftoverFacts) { f.Parents[700] = 500 },
		"another folder":    func(f *LeftoverFacts) { f.Dir = t.TempDir() },
		"recorded process":  func(f *LeftoverFacts) { f.Recorded = 500 },
		"nothing listed":    func(f *LeftoverFacts) { f.Panes = "" },
	}
	for name, change := range cases {
		f := cleanShell(dir)
		change(&f)
		if lp, why := CheckLeftover(f); why == "" {
			t.Errorf("%s: reused pane %+v", name, lp)
		}
	}
	// "/bin/zsh" and a symlinked folder are still the same.
	f := cleanShell(dir)
	f.Args[500] = "/bin/zsh -l"
	if _, why := CheckLeftover(f); why != "" {
		t.Errorf("/bin/zsh: %q", why)
	}
}

// bareShellSession makes a session the way tmux-resurrect does: new-session
// with a folder and no command, so the default shell runs.
func bareShellSession(t *testing.T, run func(...string) string, name, dir string) (pane string) {
	t.Helper()
	run("new-session", "-d", "-s", name, "-c", dir)
	// Wait until the shell itself is in front (it starts in a moment).
	for i := 0; i < 50; i++ {
		out := strings.TrimSpace(run("list-panes", "-t", "="+name, "-F", "#{pane_id} #{pane_current_command}"))
		if id, cmd, _ := strings.Cut(out, " "); cmd == "sh" || cmd == "bash" {
			waitShellSettled(t, run, id)
			return id
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the shell of %s never started", name)
	return ""
}

// waitShellSettled waits until the pane's shell has no child process for two
// looks in a row. A login shell on Linux reads /etc/profile and the files in
// /etc/profile.d, which start short-lived children right after the shell
// appears; the leftover check (rightly) refuses a shell that has a child.
func waitShellSettled(t *testing.T, run func(...string) string, pane string) {
	t.Helper()
	pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}"))
	quiet := 0
	for i := 0; i < 100 && quiet < 2; i++ {
		out, _ := exec.Command("ps", "-A", "-o", "ppid=").Output()
		kids := false
		for _, l := range strings.Fields(string(out)) {
			if l == pid {
				kids = true
				break
			}
		}
		if kids {
			quiet = 0
		} else {
			quiet++
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The conversation is named after the session the agent really lands in: with
// the plain name busy it starts as kc-2 and its command line says --name kc-2.
func TestRestoreRecordedNamesTheConversationAfterTheSessionItLandsIn(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	other := t.TempDir()
	busy := bareShellSession(t, run, "kc", other)
	run("send-keys", "-t", busy, "sleep 600", "Enter")
	for i := 0; i < 50 && !strings.Contains(run("list-panes", "-t", "=kc", "-F", "#{pane_current_command}"), "sleep"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	st, _, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "kc", Dir: other, Resume: "conv-2", NameAsSession: true}, 0)
	if err != nil || st.Name != "kc-2" {
		t.Fatalf("restore = %+v err %v", st, err)
	}
	if start := run("display-message", "-p", "-t", st.Pane, "#{pane_start_command}"); !strings.Contains(start, "--name kc-2") || strings.Contains(start, "--name kc ") {
		t.Errorf("the pane runs %q", start)
	}
}

func TestRestoreRecordedReusesTheLeftoverShellAndOtherwiseStartsNameTwo(t *testing.T) {
	d, run := privateDesk(t)
	// A plain sh with no profile, so nothing the owner's shell setup runs can
	// show up as a child of the leftover shell.
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "bm", dir)

	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "bm", Dir: dir, Resume: "conv-1"}, 4242)
	if err != nil || !reused || st.Name != "bm" || st.Pane != pane || st.PID <= 1 {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	start := run("display-message", "-p", "-t", pane, "#{pane_start_command}")
	if !strings.Contains(start, "--resume conv-1") {
		t.Errorf("the pane now runs %q", start)
	}

	// A leftover in which something runs is left alone: the agent gets name-2.
	other := t.TempDir()
	busy := bareShellSession(t, run, "kc", other)
	run("send-keys", "-t", busy, "sleep 600", "Enter")
	for i := 0; i < 50 && !strings.Contains(run("list-panes", "-t", "=kc", "-F", "#{pane_current_command}"), "sleep"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "kc", Dir: other, Resume: "conv-2"}, 0)
	if err != nil || reused || st.Name != "kc-2" {
		t.Fatalf("busy shell: %+v reused %v err %v", st, reused, err)
	}
	if got := strings.TrimSpace(run("list-panes", "-t", "=kc", "-F", "#{pane_id} #{pane_current_command}")); got != busy+" sleep" {
		t.Errorf("the busy session was touched: %q", got)
	}

	// A leftover in another folder is not the agent's either.
	elsewhere := bareShellSession(t, run, "zz", t.TempDir())
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "zz", Dir: dir, Resume: "conv-3"}, 0)
	if err != nil || reused || st.Name != "zz-2" {
		t.Fatalf("other folder: %+v reused %v err %v", st, reused, err)
	}
	if !strings.Contains(run("list-panes", "-a", "-F", "#{pane_id}"), elsewhere) {
		t.Error("the other folder's shell was killed")
	}

	// No session with the name: an ordinary start.
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "fresh", Dir: dir, Resume: "conv-4"}, 0)
	if err != nil || reused || st.Name != "fresh" {
		t.Fatalf("fresh: %+v reused %v err %v", st, reused, err)
	}
}

// A shell sitting at its prompt with a job in the background is not empty:
// the job is the shell's child, so the leftover check refuses it and the agent
// starts as name-2 (real tmux, private server).
func TestALeftoverShellWithABackgroundJobIsNotReused(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "bg", dir)
	run("send-keys", "-t", pane, "sleep 60 &", "Enter")
	// Wait for the job to start, with the shell back at its prompt in front.
	var why string
	for i := 0; i < 50; i++ {
		_, why, _ = d.Leftover(ctx, "bg", dir, 0)
		if why != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if why != "something runs in its shell" {
		t.Fatalf("why = %q", why)
	}
	if cmd := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}")); cmd != "sh" && cmd != "bash" {
		t.Fatalf("the shell is not in front (%q): the test would not show a background job", cmd)
	}
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "bg", Dir: dir, Resume: "conv-5"}, 0)
	if err != nil || reused || st.Name != "bg-2" {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if !strings.Contains(run("list-panes", "-a", "-F", "#{pane_id}"), pane) {
		t.Error("the shell with the background job was killed")
	}
}

// A leftover shell in the home folder is the agent's too: tmux-resurrect often
// brings the shell back there instead of the agent's folder. Every other check
// still holds, and a shell in some third folder is still refused.
func TestCheckLeftoverAcceptsTheHomeFolder(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	f := cleanShell(home)
	f.Dir, f.Home = dir, home
	if lp, why := CheckLeftover(f); why != "" || lp.Pane != "%3" {
		t.Fatalf("shell in the home folder: %+v %q", lp, why)
	}
	f.Home = ""
	if _, why := CheckLeftover(f); why != "its shell is in another folder" {
		t.Errorf("no home given: why = %q", why)
	}
	f = cleanShell(t.TempDir())
	f.Dir, f.Home = dir, home
	if _, why := CheckLeftover(f); why != "its shell is in another folder" {
		t.Errorf("a third folder: why = %q", why)
	}
	f = cleanShell(home)
	f.Dir, f.Home = dir, home
	f.Parents[700] = 500
	if _, why := CheckLeftover(f); why == "" {
		t.Error("a busy shell in the home folder was taken")
	}
}

func TestPlainName(t *testing.T) {
	for in, want := range map[string]string{
		"web-art-2": "web-art", "web-art-13": "web-art", "web-art": "web-art",
		"cse115a-2": "cse115a", "x-1": "x-1", "x-02": "x-02", "x-": "x-", "-2": "-2", "x-100": "x-100",
		"web-app-planning-2": "web-app-planning", "abc": "abc",
	} {
		if got := PlainName(in); got != want {
			t.Errorf("PlainName(%q) = %q, want %q", in, got, want)
		}
	}
}

// ClashPlainName drops only a clash suffix on the name the agent was asked to
// start under: never digits that are part of that name, and nothing when no
// asked name is known.
func TestClashPlainName(t *testing.T) {
	for _, c := range []struct{ session, asked, want string }{
		{"arb-2", "arb", "arb"},
		{"arb-97", "arb-97", ""},
		{"arb-97", "arb", "arb"}, // asked as arb, the 97th clash
		{"arb-97-2", "arb-97", "arb-97"},
		{"zed-97", "", ""},
		{"arb", "arb", ""},
		{"arb-2", "zed", ""},
		{"my-agent-2", "my agent", "my-agent"}, // the asked name as typed, made a session name
		{"x-2-2", "x", "x"},                    // a second clash: still goes back
		{"arb-97-2-3", "arb-97", "arb-97"},
		{"arb-97-2", "arb-9", ""},
	} {
		if got := ClashPlainName(c.session, c.asked); got != c.want {
			t.Errorf("ClashPlainName(%q, %q) = %q, want %q", c.session, c.asked, got, c.want)
		}
	}
}

// Starting again goes back to the plain name only when no session has it,
// else tries the name the agent had (reusing its leftover, also one in the
// home folder), and only then picks a new name.
// Real tmux on a private server.
func TestRestoreRecordedGoesBackToThePlainNameAndReusesHomeShells(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	home := t.TempDir()
	was := leftoverHome
	leftoverHome = func() string { return home }
	defer func() { leftoverHome = was }()
	ctx := context.Background()
	dir := t.TempDir()
	busy := func(name string) string {
		pane := bareShellSession(t, run, name, dir)
		run("send-keys", "-t", pane, "sleep 600", "Enter")
		for i := 0; i < 50 && !strings.Contains(run("list-panes", "-t", "="+name, "-F", "#{pane_current_command}"), "sleep"); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		return pane
	}

	// The leftover sits in the home folder, not the agent's: still reused.
	homeShell := bareShellSession(t, run, "hm", home)
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "hm", Dir: dir, Resume: "conv-h"}, 0)
	if err != nil || !reused || st.Name != "hm" || st.Pane != homeShell {
		t.Fatalf("home shell: %+v reused %v err %v", st, reused, err)
	}

	// The plain name is free: the agent goes back to it; its old name is not touched.
	oldPane := busy("pl-2")
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "pl", Again: "pl-2", Dir: dir, Resume: "conv-p"}, 0)
	if err != nil || reused || st.Name != "pl" {
		t.Fatalf("free plain name: %+v reused %v err %v", st, reused, err)
	}
	if !strings.Contains(run("list-panes", "-a", "-F", "#{pane_id}"), oldPane) {
		t.Error("the session under the old name was touched")
	}

	// An idle shell holds the plain name (the owner's own "notes" in the home
	// folder, or one in the agent's folder): Arbor can't show the agent ever
	// held that name, so the shell is never taken; the agent keeps its name.
	for _, where := range []string{home, dir} {
		plainShell := bareShellSession(t, run, "pm", where)
		st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "pm", Again: "pm-2", Dir: dir, Resume: "conv-m"}, 0)
		if err != nil || reused || st.Name != "pm-2" {
			t.Fatalf("shell under the plain name in %s: %+v reused %v err %v", where, st, reused, err)
		}
		if got := strings.TrimSpace(run("list-panes", "-t", "=pm", "-F", "#{pane_id} #{pane_start_command}")); got != plainShell {
			t.Errorf("the shell under the plain name was touched: %q", got)
		}
		run("kill-session", "-t", "=pm")
		run("kill-session", "-t", "=pm-2")
	}

	// The plain name is busy, the old name is a leftover: the old one is reused.
	busy("pq")
	againShell := bareShellSession(t, run, "pq-2", dir)
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "pq", Again: "pq-2", Dir: dir, Resume: "conv-q"}, 0)
	if err != nil || !reused || st.Name != "pq-2" || st.Pane != againShell {
		t.Fatalf("leftover under the old name: %+v reused %v err %v", st, reused, err)
	}

	// Both busy: a new session under the next free name, never pr-2-2.
	busy("pr")
	busy("pr-2")
	st, reused, err = d.RestoreRecorded(ctx, StartOptions{Name: "pr", Again: "pr-2", Dir: dir, Resume: "conv-r"}, 0)
	if err != nil || reused || st.Name != "pr-3" {
		t.Fatalf("both busy: %+v reused %v err %v", st, reused, err)
	}
}

// The folder check sees through symbolic links (macOS's /tmp).
func TestSamePlaceFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	if !samePlace(dir, link) || samePlace(dir, t.TempDir()) || samePlace("", dir) {
		t.Error("samePlace is wrong")
	}
}
