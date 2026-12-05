package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The viewer (viewer.go) on a real tmux, on a private server (privateDesk).

// namedSleep builds a small program that sleeps for its argument's seconds,
// called name, so a pane's program has that name (tmux's
// pane_current_command is the process's own name; a copy of /bin/sleep is
// killed by macOS, and a link or a script keeps the name "sleep" or "sh").
func namedSleep(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	code := "package main\n\nimport (\n\t\"os\"\n\t\"strconv\"\n\t\"time\"\n)\n\nfunc main() {\n\tn, _ := strconv.Atoi(os.Args[1])\n\ttime.Sleep(time.Duration(n) * time.Second)\n}\n"
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	build := exec.Command("go", "build", "-o", path, src)
	build.Env = append(os.Environ(), "GOFLAGS=", "GO111MODULE=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("can't build a stand-in %s: %v %s", name, err, out)
	}
	return path
}

func startTestViewer(t *testing.T, d *Desk, argv ...string) Viewer {
	t.Helper()
	if len(argv) == 0 {
		argv = []string{"/bin/sleep", "600"}
	}
	v, err := d.StartViewer(context.Background(), ViewerSpec{Owner: 4242, Machine: "studio", ID: "claude:a b", Argv: argv})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func paneListed(run func(...string) string, pane string) bool {
	return strings.Contains("\n"+run("list-panes", "-a", "-F", "#{pane_id}"), "\n"+pane+"\n")
}

func TestStartViewer(t *testing.T) {
	d, run := privateDesk(t)
	v := startTestViewer(t, d)
	if v.Session != "arbor-viewer" || !paneIDPattern.MatchString(v.Pane) || v.PID <= 0 || v.Tag != ViewerTag(4242, "studio", "claude:a b") || !strings.HasPrefix(v.Tag, "4242 studio row-") {
		t.Fatalf("viewer = %+v", v)
	}
	facts := run("display-message", "-p", "-t", v.Pane, "#{session_name}\t#{pane_pid}\t#{@arbor-viewer}\t#{remain-on-exit}\t#{pane_start_command}")
	f := strings.SplitN(strings.TrimRight(facts, "\n"), "\t", 5)
	if len(f) != 5 || f[0] != v.Session || f[1] != strconv.Itoa(v.PID) || f[2] != v.Tag || f[3] != "on" {
		t.Fatalf("the pane says %q", facts)
	}
	// The program runs through env with every key variable removed, like an agent.
	if !strings.Contains(f[4], envProgram+" -u ANTHROPIC_API_KEY") || !strings.HasSuffix(f[4], "/bin/sleep 600") {
		t.Fatalf("start command %q", f[4])
	}
	if w := startTestViewer(t, d); w.Session != "arbor-viewer-2" {
		t.Fatalf("a second viewer is in %q", w.Session)
	}
	if _, err := d.StartViewer(context.Background(), ViewerSpec{Owner: 4242, Machine: "two words", Argv: []string{"/bin/sleep", "1"}}); err == nil {
		t.Fatal("a machine name with a space was taken")
	}
}

// When ssh ends the pane stays (dead), so it never leaves a hole in Arbor's
// window; its exit status says why, and the close still has its proof.
func TestViewerKeepsItsPaneWhenSSHEnds(t *testing.T) {
	d, run := privateDesk(t)
	v := startTestViewer(t, d, "/bin/sh", "-c", "exit 255")
	ctx := context.Background()
	var st ViewerState
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var err error
		if st, err = d.ViewerState(ctx, v); err != nil {
			t.Fatal(err)
		}
		if st.Dead {
			break
		}
	}
	if !st.Dead || st.Status != SSHLost || st.Gone {
		t.Fatalf("state = %+v", st)
	}
	if !paneListed(run, v.Pane) {
		t.Fatal("the dead pane did not stay")
	}
	if closed, err := d.CloseViewer(ctx, v); !closed || err != nil {
		t.Fatalf("close = %v %v", closed, err)
	}
	if paneListed(run, v.Pane) || hasSessionNamed(run, v.Session) {
		t.Fatal("the viewer is still there")
	}
	if st, _ := d.ViewerState(ctx, v); !st.Gone {
		t.Fatalf("after the close the state is %+v", st)
	}
}

// Each failing part of the proof closes nothing.
func TestCloseViewerNeedsTheProof(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	refused := func(name string, v, rec Viewer) {
		t.Helper()
		closed, err := d.CloseViewer(ctx, rec)
		if closed || !errors.Is(err, ErrNotViewer) {
			t.Errorf("%s: close = %v %v, want a refusal", name, closed, err)
		}
		if !paneListed(run, v.Pane) {
			t.Fatalf("%s: the pane was closed", name)
		}
	}
	v := startTestViewer(t, d)
	other := v
	other.PID = v.PID + 1
	refused("another process", v, other)
	other = v
	other.Session = "arbor-viewer-9"
	refused("another session in the record", v, other)
	other = v
	other.Tag = "4242 studio claude:z"
	refused("another tag in the record", v, other)
	for _, bad := range []Viewer{{}, {Session: v.Session, Pane: v.Pane, PID: v.PID}, {Session: "a b", Pane: v.Pane, PID: v.PID, Tag: v.Tag}, {Session: v.Session, Pane: "12", PID: v.PID, Tag: v.Tag}} {
		refused("no record", v, bad)
	}
	// The tag is gone from the pane.
	run("set-option", "-p", "-u", "-t", v.Pane, ViewerOption)
	refused("no tag on the pane", v, v)
	run("set-option", "-p", "-t", v.Pane, ViewerOption, v.Tag)
	// The pane moved to another session (as while it is shown beside Arbor).
	run("new-session", "-d", "-s", "elsewhere", "sleep", "600")
	w := startTestViewer(t, d)
	run("join-pane", "-d", "-s", w.Pane, "-t", "=elsewhere:")
	refused("moved to another session", w, w)
	// A pane that is gone: nothing to close, and no error.
	run("kill-pane", "-t", w.Pane)
	if closed, err := d.CloseViewer(ctx, w); closed || err != nil {
		t.Fatalf("gone: close = %v %v", closed, err)
	}
	// And with the whole proof it closes.
	if closed, err := d.CloseViewer(ctx, v); !closed || err != nil {
		t.Fatalf("close = %v %v", closed, err)
	}
	if hasSessionNamed(run, v.Session) || !hasSessionNamed(run, "elsewhere") || !hasSessionNamed(run, "keeper") {
		t.Fatal("the close took the wrong sessions")
	}
}

// At start only a tagged ssh pane (or a dead tagged pane) of an Arbor that no
// longer runs is closed; everything else is left alone.
func TestCleanViewersClosesOnlyLeftovers(t *testing.T) {
	d, run := privateDesk(t)
	ssh := namedSleep(t, "ssh")
	pane := func(session string, argv ...string) string {
		return strings.TrimSpace(run(append([]string{"new-session", "-d", "-s", session, "-P", "-F", "#{pane_id}", "--"}, argv...)...))
	}
	tag := func(p, value string) { run("set-option", "-p", "-t", p, ViewerOption, value) }
	leftover := pane("v1", ssh, "600")
	tag(leftover, "999999 studio claude:a")
	notSSH := pane("v3", "/bin/sleep", "600")
	tag(notSSH, "999999 studio claude:a")
	untagged := pane("v4", ssh, "600")
	alive := pane("v5", ssh, "600")
	tag(alive, "5555 studio claude:a")
	shown := pane("v6", ssh, "600")
	tag(shown, "999999 studio claude:a")
	run("set-option", "-p", "-t", shown, originOption, "999999|%1|$1|x|@1|0|0|l|w")
	badTag := pane("v7", ssh, "600")
	tag(badTag, "studio claude:a")
	// The dead one: remain-on-exit kept it, and it is tagged.
	deadPane := pane("v8", "/bin/sh", "-c", "sleep 0.3; exit 255")
	run("set-option", "-p", "-t", deadPane, "remain-on-exit", "on")
	tag(deadPane, ViewerTag(999999, "studio", "")) // a machine's own desk
	time.Sleep(time.Second)
	d.ReadProcessTable = func(context.Context) (map[int]int, error) { return map[int]int{5555: 1}, nil }
	s := NewSidebar(d)
	s.OwnPID = func() int { return 4242 }
	s.ProcName = func(context.Context, int) string { return "arbor" }
	n, err := s.CleanViewers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || paneListed(run, leftover) || paneListed(run, deadPane) {
		t.Fatalf("closed %d; leftover there %v, dead there %v", n, paneListed(run, leftover), paneListed(run, deadPane))
	}
	for name, p := range map[string]string{"not ssh": notSSH, "untagged": untagged, "owner alive": alive, "shown": shown, "bad tag": badTag} {
		if !paneListed(run, p) {
			t.Errorf("%s: %s was closed", name, p)
		}
	}
}

// A viewer is never an agent: the pane list the poll (and arbor report)
// reads skips it, and so does the Codex list, whatever runs inside.
func TestViewersAreNotListed(t *testing.T) {
	d, run := privateDesk(t)
	codex := namedSleep(t, "codex")
	plain := strings.Fields(run("new-session", "-d", "-s", "agent", "-P", "-F", "#{pane_id} #{pane_pid}", "--", codex, "600"))
	v := startTestViewer(t, d, codex, "600")
	owners, err := d.PaneOwnerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, listed := owners[v.PID]; listed {
		t.Fatalf("the viewer's pane is listed: %+v", owners[v.PID])
	}
	if pid, _ := strconv.Atoi(plain[1]); owners[pid].PaneID != plain[0] {
		t.Fatalf("the plain pane is not listed: %+v", owners)
	}
	panes, err := d.CodexPanes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(panes) != 1 || panes[0].PaneID != plain[0] {
		t.Fatalf("codex panes = %+v, want only %s", panes, plain[0])
	}
}

// Showing a viewer is the usual swap, with the viewer's own check; while it is
// shown it sits in Arbor's session, so a close is refused until it is back.
func TestToggleViewer(t *testing.T) {
	d, run := privateDesk(t)
	arbor := strings.TrimSpace(run("new-session", "-d", "-s", "arbor", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600"))
	d.Getenv = func(name string) string {
		switch name {
		case "TMUX":
			return "/tmp/private,1,0"
		case "TMUX_PANE":
			return arbor
		}
		return ""
	}
	s := NewSidebar(d)
	ctx := context.Background()
	v := startTestViewer(t, d)
	session := func(p string) string {
		return strings.TrimSpace(run("display-message", "-p", "-t", p, "#{session_name}"))
	}
	// A viewer whose tag went is not shown.
	run("set-option", "-p", "-u", "-t", v.Pane, ViewerOption)
	if _, err := s.ToggleViewer(ctx, v); !errors.Is(err, ErrNotViewer) || session(v.Pane) != v.Session {
		t.Fatalf("an untagged viewer: %v, in %s", err, session(v.Pane))
	}
	run("set-option", "-p", "-t", v.Pane, ViewerOption, v.Tag)
	if out, err := s.ToggleViewer(ctx, v); err != nil || out != Shown {
		t.Fatalf("show = %v %v", out, err)
	}
	if session(v.Pane) != "arbor" || s.ShownPane() != v.Pane {
		t.Fatalf("the viewer is in %s, shown %q", session(v.Pane), s.ShownPane())
	}
	if closed, err := d.CloseViewer(ctx, v); closed || !errors.Is(err, ErrNotViewer) {
		t.Fatalf("a close while shown: %v %v", closed, err)
	}
	// Another viewer in its place: the first goes back to its own session,
	// where its close goes through.
	w := startTestViewer(t, d)
	if out, err := s.ToggleViewer(ctx, w); err != nil || out != Switched {
		t.Fatalf("switch = %v %v", out, err)
	}
	if session(v.Pane) != v.Session || session(w.Pane) != "arbor" {
		t.Fatalf("after the switch: %s in %s, %s in %s", v.Pane, session(v.Pane), w.Pane, session(w.Pane))
	}
	if closed, err := d.CloseViewer(ctx, v); !closed || err != nil {
		t.Fatalf("close = %v %v", closed, err)
	}
	if out, err := s.ToggleViewer(ctx, w); err != nil || out != PutBack {
		t.Fatalf("put back = %v %v", out, err)
	}
	if session(w.Pane) != w.Session {
		t.Fatalf("after the put-back the viewer is in %s", session(w.Pane))
	}
	if closed, err := d.CloseViewer(ctx, w); !closed || err != nil {
		t.Fatalf("close = %v %v", closed, err)
	}
	if n := strings.Count(run("list-panes", "-t", "=arbor:", "-F", "#{pane_id}"), "%"); n != 1 {
		t.Fatalf("Arbor's window has %d panes after it all", n)
	}
}

// The row's id is the other computer's text and never goes into the tag: an
// id that ends in ";" (a command separator to tmux) or holds non-ASCII opens
// a viewer whose tag on the pane is the record's, so it closes, and nothing is
// left. A program argument that ends in ";" reaches the program whole.
func TestViewerWithRemoteTextInItsID(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	for _, id := range []string{"codex:x;", "claude:plän-ü 計画", ";", "a;b;"} {
		v, err := d.StartViewer(ctx, ViewerSpec{Owner: 4242, Machine: "studio", ID: id, Argv: []string{"/bin/sh", "-c", "sleep 600;"}})
		if err != nil {
			t.Fatalf("%q: %v", id, err)
		}
		if strings.Contains(v.Tag, id) || strings.ContainsAny(v.Tag, ";ü") {
			t.Fatalf("%q: the tag holds the id: %q", id, v.Tag)
		}
		time.Sleep(300 * time.Millisecond) // a program that got a broken argument has ended by now (and its pane stays, dead)
		facts := strings.TrimRight(run("display-message", "-p", "-t", v.Pane, "#{@arbor-viewer}\t#{pane_dead}"), "\n")
		if facts != v.Tag+"\t0" {
			t.Fatalf("%q: the pane says %q, the record %q", id, facts, v.Tag)
		}
		if closed, err := d.CloseViewer(ctx, v); !closed || err != nil {
			t.Fatalf("%q: close = %v %v", id, closed, err)
		}
		if paneListed(run, v.Pane) || hasSessionNamed(run, v.Session) {
			t.Fatalf("%q: the viewer is still there", id)
		}
	}
	// A machine name that is not a saved machine's is refused before tmux.
	for _, bad := range []string{"two words", "Studio", "st;", "stüdio", ""} {
		if _, err := d.StartViewer(ctx, ViewerSpec{Owner: 4242, Machine: bad, Argv: []string{"/bin/sleep", "1"}}); err == nil {
			t.Errorf("machine %q was taken", bad)
		}
	}
}

// When new-session works but a later part of the same call fails (here the
// tag's set-option, which the fake can't aim at "=name:"), the pane tmux named
// is closed again even though it has no tag: nothing is left running.
func TestStartViewerClosesWhatAFailedStartMade(t *testing.T) {
	s := newFakeServer(t)
	s.addSession("keeper", "sleep", 100)
	d := s.deskFor("", nil)
	if _, err := d.StartViewer(context.Background(), ViewerSpec{Owner: 4242, Machine: "studio", ID: "claude:a", Argv: []string{"/bin/sleep", "600"}}); err == nil {
		t.Fatal("the start did not fail")
	}
	s.reload()
	if len(s.model.Panes) != 1 || s.model.Panes[0].Win == "" || s.model.hasSession("arbor-viewer") {
		t.Fatalf("left behind: %s", s.layout())
	}
	if !s.ranAny("kill-pane") {
		t.Fatalf("no kill: %q", s.calls())
	}
}
