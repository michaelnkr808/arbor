package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The viewer live (agentsview/agents_viewer.go, tmuxdesk/viewer.go): this
// computer's Arbor runs in a terminal pane on one private tmux server, and the
// "remote" is a second private tmux server (its own TMUX_TMPDIR) reached
// through a stand-in ssh. The stand-in drops the options and the destination
// and runs the rest with sh -c in a minimal environment, as sshd would: TMUX
// and TMUX_PANE are not there at all (an empty TMUX would hide a locale bug),
// TERM is (ssh -t sends it). Nothing here reaches the owner's tmux, Arbor home
// or ~/.claude: both homes are temp folders and no real claude is on PATH.
//
// It runs only with ARBOR_LIVE_TMUX=1 (it drives a real terminal for about
// half a minute):
//
//	ARBOR_LIVE_TMUX=1 go test ./cmd/arbor -run TestViewerLive -count=3 -v
//
// onHome says whether a screen is Arbor's Home (the menu it starts on); onList
// whether it is the agents list (the one-screen frame with its title).
func onHome(s string) bool { return strings.Contains(s, "> agents") && strings.Contains(s, "guide") }
func onList(s string) bool { return strings.Contains(s, "╭ arbor · ") && !onHome(s) }

func TestViewerLive(t *testing.T) {
	if os.Getenv("ARBOR_LIVE_TMUX") != "1" {
		t.Skip("set ARBOR_LIVE_TMUX=1 to drive Arbor in a private tmux")
	}
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arbv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	tmp := func() string {
		d, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	remoteHome, project, bin, laptopBin, laptopHome, laptopUser := tmp(), tmp(), tmp(), tmp(), tmp(), tmp()
	basePath := "/usr/bin:/bin:/usr/sbin:/sbin"

	// The remote's tmux server, with the stand-in agent: it prints a marker
	// and then every line it is given.
	remote := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(realTmux, args...)
		cmd.Env = []string{"PATH=" + basePath, "HOME=" + remoteHome, "TMUX_TMPDIR=" + sockDir}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("remote tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() {
		cmd := exec.Command(realTmux, "kill-server")
		cmd.Env = []string{"PATH=" + basePath, "TMUX_TMPDIR=" + sockDir}
		cmd.Run()
	})
	standin := filepath.Join(bin, "standin.sh")
	writeScript(t, standin, "#!/bin/sh\necho STANDIN-READY\nwhile read l; do echo \"got:$l\"; done\n")

	// The remote's programs: a claude that lists the stand-in, tmux, and a
	// login shell that puts them on PATH (the report asks it, pathfix.go).
	if err := os.Symlink(realTmux, filepath.Join(bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	loginShell := filepath.Join(bin, "loginsh")
	writeScript(t, loginShell, "#!/bin/sh\nPATH='"+bin+"':"+basePath+"; export PATH\nexec /bin/sh -c \"$2\"\n")
	arbor := filepath.Join(remoteHome, "go", "bin", "arbor")
	if out, err := exec.Command("go", "build", "-o", arbor, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	// The stand-in runs under a shell copied to a name of its own: Arbor shows
	// beside itself only a pane whose program is not a shell (tmuxdesk
	// checkTarget), and studio's own Arbor shows it below.
	standinAgent := filepath.Join(bin, "standin-agent")
	standinSrc := filepath.Join(tmp(), "standin.go")
	if err := os.WriteFile(standinSrc, []byte("package main\n\nimport (\n\t\"bufio\"\n\t\"fmt\"\n\t\"os\"\n)\n\n"+
		"func main() {\n\tfmt.Println(\"STANDIN-READY\")\n\tin := bufio.NewScanner(os.Stdin)\n\tfor in.Scan() {\n\t\tfmt.Println(\"got:\" + in.Text())\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", standinAgent, standinSrc).CombinedOutput(); err != nil {
		t.Fatalf("go build the stand-in: %v\n%s", err, out)
	}
	startStandin := func() string {
		t.Helper()
		remote("-f", "/dev/null", "new-session", "-d", "-s", "standin", "-x", "120", "-y", "30", "-c", project, "exec "+standinAgent) // exec: under dash the shell would stay in front, and the pane would run "sh"
		f := strings.Fields(remote("list-panes", "-t", "=standin:", "-F", "#{pane_id} #{pane_pid}"))
		sessions := fmt.Sprintf(`[{"id":"ab12","sessionId":"00000000-1111","name":"standin","cwd":%q,"kind":"interactive","pid":%s,"state":"working","status":"busy","startedAt":%d}]`,
			project, f[1], time.Now().Add(-5*time.Minute).UnixMilli())
		writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncase \"$1\" in\nagents) cat <<'EOF'\n"+sessions+"\nEOF\n;;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n")
		return f[0]
	}
	standinPane := startStandin()

	// The stand-in ssh.
	ssh := filepath.Join(bin, "ssh")
	writeScript(t, ssh, "#!/bin/sh\n"+
		"while [ $# -gt 0 ]; do a=$1; shift; if [ \"$a\" = -- ]; then shift; break; fi; done\n"+
		"cd '"+remoteHome+"' || exit 255\n"+
		"exec /usr/bin/env -i PATH="+basePath+" HOME='"+remoteHome+"' SHELL='"+loginShell+"' TMUX_TMPDIR='"+sockDir+"' TERM=\"$TERM\" /bin/sh -c \"$*\"\n")

	// This computer: tmux only on its PATH (no claude), its own homes.
	if err := os.Symlink(realTmux, filepath.Join(laptopBin, "tmux")); err != nil {
		t.Fatal(err)
	}
	socket := fmt.Sprintf("arbor-viewer-live-%d", rand.Intn(1_000_000))
	laptopEnv := []string{"PATH=" + laptopBin + ":" + basePath, "HOME=" + laptopUser, "TERM=xterm-256color", "LANG=en_US.UTF-8", "ARBOR_SSH=" + ssh}
	laptop := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(realTmux, append([]string{"-L", socket}, args...)...)
		cmd.Env = laptopEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("laptop tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() {
		cmd := exec.Command(realTmux, "-L", socket, "kill-server")
		cmd.Env = laptopEnv
		cmd.Run()
		os.Remove(filepath.Join("/tmp", fmt.Sprintf("tmux-%d", os.Getuid()), socket)) // the dead server's socket file
	})
	// The first-run offer would scan this computer's real processes: say no
	// to it up front, as a person who answered n.
	if err := saveOfferAnswer(laptopHome, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	arborPane := laptop("-f", "/dev/null", "new-session", "-d", "-s", "desk", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "-c", laptopUser,
		"--", arbor, "--config-dir", laptopHome)
	screen := func(pane string) string { return laptop("capture-pane", "-p", "-t", pane) }
	keys := func(k ...string) { laptop(append([]string{"send-keys", "-t", arborPane}, k...)...) }
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(45 * time.Second); !ok(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				right := ""
				for _, p := range strings.Fields(laptop("list-panes", "-t", arborPane, "-F", "#{pane_id}")) {
					if p != arborPane {
						right = screen(p)
					}
				}
				t.Fatalf("timed out waiting for %s; Arbor's screen:\n%s\nthe right pane:\n%s\npanes:\n%s", what, screen(arborPane), right, laptop("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_current_command} #{pane_dead}"))
			}
		}
	}
	panesIn := func() []string {
		return strings.Fields(laptop("list-panes", "-t", arborPane, "-F", "#{pane_id}"))
	}
	viewerSessions := func() string {
		var names []string
		for _, s := range strings.Fields(laptop("list-sessions", "-F", "#{session_name}")) {
			if strings.HasPrefix(s, "arbor-viewer") {
				names = append(names, s)
			}
		}
		return strings.Join(names, " ")
	}
	// leftovers are the processes of a viewer still running: the stand-in ssh,
	// the remote's arbor attach, or the tmux client it runs.
	leftovers := func() string {
		out, _ := exec.Command("ps", "-axo", "pid=,command=").Output()
		var left []string
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, ssh) || strings.Contains(l, arbor+" attach") || strings.Contains(l, "tmux -u attach-session -t $") {
				left = append(left, strings.TrimSpace(l))
			}
		}
		return strings.Join(left, "\n")
	}
	shownPane := func() string {
		for _, p := range panesIn() {
			if p != arborPane {
				return p
			}
		}
		return ""
	}

	// Arbor is up (Arbor starts on Home: Esc goes to the list); save studio.
	waitFor("Arbor to draw", func() bool {
		s := screen(arborPane)
		if onList(s) {
			return true
		}
		if strings.TrimSpace(s) != "" {
			keys("Escape")
		}
		return false
	})
	time.Sleep(500 * time.Millisecond) // an Esc right before a key reads as Alt and that key
	keys(":")
	time.Sleep(300 * time.Millisecond) // the palette opens
	keys("machine add studio studio.local", "Enter")
	waitFor("studio's stand-in agent in the list", func() bool { return strings.Contains(screen(arborPane), "standin") })

	// Enter on the stand-in (the last row: G) opens it in the right pane.
	keys("G")
	time.Sleep(300 * time.Millisecond)
	keys("Enter")
	waitFor("the stand-in's screen beside Arbor", func() bool {
		p := shownPane()
		return p != "" && strings.Contains(screen(p), "STANDIN-READY")
	})
	viewer := shownPane()
	laptop("send-keys", "-t", viewer, "hello-from-the-laptop", "Enter")
	waitFor("the typed line at the stand-in", func() bool {
		return strings.Contains(remote("capture-pane", "-p", "-t", standinPane), "got:hello-from-the-laptop")
	})

	// Esc (in Arbor's pane) closes it: no viewer session, no ssh, no remote arbor left.
	keys("Escape")
	waitFor("the viewer to close", func() bool {
		return len(panesIn()) == 1 && viewerSessions() == "" && leftovers() == ""
	})
	if !strings.Contains(screen(arborPane), "Closed standin on studio") {
		t.Errorf("after Esc Arbor says:\n%s", screen(arborPane))
	}

	// Again, and then the remote pane goes away: the notice says so and the
	// layout is whole (only Arbor's pane, no stand-in or viewer left).
	keys("Enter")
	waitFor("the stand-in beside Arbor again", func() bool {
		p := shownPane()
		return p != "" && strings.Contains(screen(p), "STANDIN-READY")
	})
	remote("kill-pane", "-t", standinPane)
	writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncase \"$1\" in\nagents) echo '[]';;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n")
	waitFor("the notice that the pane is gone", func() bool {
		return strings.Contains(screen(arborPane), "That agent's pane is gone on studio")
	})
	waitFor("the layout to be whole", func() bool {
		return len(panesIn()) == 1 && viewerSessions() == "" && leftovers() == "" &&
			strings.Count(laptop("list-panes", "-a", "-F", "#{pane_id}"), "%") == 1
	})

	// Enter on studio's heading (now the last row: its only agent is gone)
	// runs arbor desk there. No desk runs on studio yet, so it starts one in
	// the home folder, drawn in UTF-8 although the stand-in ssh sends no LANG.
	waitFor("studio's list to drop the stand-in", func() bool { return !strings.Contains(screen(arborPane), "standin") })
	keys("G")
	time.Sleep(300 * time.Millisecond)
	openDesk := func(what string) {
		t.Helper()
		keys("Enter")
		waitFor(what, func() bool {
			p := shownPane()
			if p == "" {
				return false
			}
			s := screen(p)
			if onHome(s) {
				laptop("send-keys", "-t", p, "Escape") // studio starts on Home
				return false
			}
			return onList(s)
		})
	}
	openDesk("studio's own Arbor beside this one")
	keys("Escape")
	waitFor("the desk's viewer to close", func() bool {
		return len(panesIn()) == 1 && viewerSessions() == "" && !strings.Contains(leftovers(), ssh)
	})
	if !hasRemoteDesk(remote) {
		t.Fatal("no desk session on studio after the first open")
	}
	// The desk keeps running there; say it was opened for a project folder.
	// Enter on the heading attaches to it all the same.
	remote("set-option", "-t", "=arbor:", "@arbor-desk-root", project)
	openDesk("studio's running desk, opened for another folder")
	t.Logf("studio's own Arbor:\n%s", screen(shownPane()))
	keys("Escape")
	waitFor("the desk's viewer to close again", func() bool {
		return len(panesIn()) == 1 && viewerSessions() == "" && !strings.Contains(leftovers(), ssh)
	})

	// A remote agent that studio's own Arbor shows beside itself: its pane sits
	// in that Arbor's window then. Opened from here, the viewer shows only the
	// agent (studio's Arbor puts it back when arbor attach asks, attach.go), and
	// studio's list is whole again.
	// studio's desk Arbor is started again with claude on its PATH (studio's
	// tmux server was started with the bare PATH, so the desk's Arbor lists no
	// agents), in the same pane of the same desk session.
	standinPane = startStandin()
	remoteArbor := remote("list-panes", "-t", "=arbor:", "-F", "#{pane_id}")
	// The desk's Arbor quits and its pane stays for the new one.
	remote("set-option", "-p", "-t", remoteArbor, "remain-on-exit", "on")
	remote("send-keys", "-t", remoteArbor, ":")
	time.Sleep(300 * time.Millisecond)
	remote("send-keys", "-t", remoteArbor, "quit", "Enter")
	for deadline := time.Now().Add(20 * time.Second); remote("display-message", "-p", "-t", remoteArbor, "#{pane_dead}") != "1"; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("studio's desk Arbor did not quit:\n%s", remote("capture-pane", "-p", "-t", remoteArbor))
		}
	}
	remote("respawn-pane", "-t", remoteArbor, "-e", "PATH="+bin+":"+basePath, "-c", remoteHome, arbor)
	remote("set-option", "-p", "-u", "-t", remoteArbor, "remain-on-exit")
	remoteScreen := func() string { return remote("capture-pane", "-p", "-t", remoteArbor) }
	remoteKeys := func(k ...string) { remote(append([]string{"send-keys", "-t", remoteArbor}, k...)...) }
	waitRemote := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(45 * time.Second); !ok(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s; studio's Arbor:\n%s\nstudio's panes:\n%s", what, remoteScreen(),
					remote("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_current_command} #{pane_dead}"))
			}
		}
	}
	sessionOf := func(pane string) string { return remote("display-message", "-p", "-t", pane, "#{session_name}") }
	remoteWindowPanes := func() int { return len(strings.Fields(remote("list-panes", "-t", remoteArbor, "-F", "#{pane_id}"))) }
	waitRemote("studio's Arbor to list the new stand-in", func() bool {
		s := remoteScreen()
		if onHome(s) {
			remoteKeys("Escape")
			return false
		}
		return strings.Contains(s, "other · 1 agent")
	})
	time.Sleep(500 * time.Millisecond) // an Esc right before a key reads as Alt and that key
	remoteKeys("G")                    // the folded "other" line: Space opens it
	time.Sleep(300 * time.Millisecond)
	remoteKeys("Space")
	waitRemote("the stand-in on studio's list", func() bool { return strings.Contains(remoteScreen(), "standin") })
	remoteKeys("G")
	time.Sleep(300 * time.Millisecond)
	remoteKeys("Enter")
	waitRemote("the stand-in beside studio's Arbor", func() bool { return sessionOf(standinPane) == "arbor" && remoteWindowPanes() == 2 })
	// Its row here keeps the agent's own name while it sits in studio's Arbor
	// session (arbor report reads the pane's mark), not "arbor".
	namedRight := func() bool {
		s := screen(arborPane)
		return strings.Contains(s, "● standin") && !strings.Contains(s, "● arbor")
	}
	waitFor("studio's stand-in in this list again, under its own name", namedRight)
	keys("G")
	time.Sleep(300 * time.Millisecond)
	keys("Enter")
	waitFor("only the stand-in in the viewer, back in its own session on studio", func() bool {
		p := shownPane()
		if p == "" {
			return false
		}
		s := screen(p)
		return strings.Contains(s, "STANDIN-READY") && !strings.Contains(s, "arbor · ") &&
			sessionOf(standinPane) == "standin" && remoteWindowPanes() == 1
	})
	viewer = shownPane()
	if s := remoteScreen(); !strings.Contains(s, "another computer") {
		t.Errorf("studio's Arbor does not say why the agent went back:\n%s", s)
	}
	laptop("send-keys", "-t", viewer, "typed-after-put-back", "Enter")
	waitFor("the typed line at the stand-in", func() bool {
		return strings.Contains(remote("capture-pane", "-p", "-t", standinPane), "got:typed-after-put-back")
	})

	// While the viewer is open, studio's Arbor shows the agent again: the
	// viewer then shows the stand-in note Arbor leaves in the agent's place,
	// and the agent again once studio's Arbor puts it back.
	remoteKeys("Enter")
	waitFor("the stand-in note in the viewer", func() bool {
		return sessionOf(standinPane) == "arbor" && strings.Contains(screen(viewer), "Arbor is showing the agent that lives here")
	})
	time.Sleep(4 * time.Second) // more than one report: the row's name as studio reports it now
	if !namedRight() {
		t.Errorf("while studio's Arbor shows it, the row here is not named standin:\n%s", screen(arborPane))
	}
	remoteKeys("Escape")
	waitFor("the stand-in in the viewer again", func() bool {
		s := screen(viewer)
		return sessionOf(standinPane) == "standin" && remoteWindowPanes() == 1 &&
			strings.Contains(s, "STANDIN-READY") && !strings.Contains(s, "Arbor is showing the agent")
	})

	// Esc closes it: nothing is left behind here or on studio (no viewer, no
	// ssh, no attach, no stand-in note, no request file in studio's home).
	keys("Escape")
	waitFor("the viewer to close after the put-back", func() bool {
		return len(panesIn()) == 1 && viewerSessions() == "" && leftovers() == ""
	})

	// While studio's Arbor opens something that takes the whole window (its
	// Settings here), it puts the agent back.
	remoteKeys("Enter")
	waitRemote("the stand-in beside studio's Arbor once more", func() bool { return sessionOf(standinPane) == "arbor" && remoteWindowPanes() == 2 })
	time.Sleep(300 * time.Millisecond)
	before := remoteScreen()
	remoteKeys(",")
	waitRemote("studio's Settings to open", func() bool { s := remoteScreen(); return s != before && strings.Contains(s, "arbor › Settings") })
	// Settings takes the whole window now, so studio's Arbor puts the agent
	// back first (the notice says so) and the agent is in its own session
	// again, with only Arbor in the window.
	waitRemote("the agent put back for Settings", func() bool {
		return sessionOf(standinPane) == "standin" && remoteWindowPanes() == 1 && strings.Contains(remoteScreen(), "so Settings can take the whole window")
	})
	remoteKeys("Escape") // Settings closes
	time.Sleep(500 * time.Millisecond)
	if sessionOf(standinPane) == "arbor" { // closing Settings showed the agent again
		remoteKeys("Escape") // the agent goes back
	}
	waitRemote("the stand-in back in its own session", func() bool { return sessionOf(standinPane) == "standin" && remoteWindowPanes() == 1 })
	if n := len(strings.Fields(remote("list-panes", "-a", "-F", "#{pane_id}"))); n != 2 {
		t.Errorf("studio has %d panes, want Arbor's and the stand-in's:\n%s", n, remote("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_current_command}"))
	}
	// Every status line studio's sessions had is back: no status note is left
	// (arbor attach turns a viewed session's status off, tmuxdesk/statusnote.go).
	if notes := remote("list-sessions", "-F", "#{session_name} [#{@arbor-status-prev}#{@arbor-status-viewers}] #{status}"); strings.Contains(notes, "[-") || strings.Contains(notes, "[.") || strings.Contains(notes, " off") {
		t.Errorf("studio's sessions after the viewers closed:\n%s", notes)
	}
	var requests []string
	filepath.WalkDir(remoteHome, func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "putback-request") {
			requests = append(requests, path)
		}
		return nil
	})
	if len(requests) != 0 {
		t.Errorf("request files left on studio: %v", requests)
	}
}

// hasRemoteDesk reports whether studio's tmux has Arbor's desk session.
func hasRemoteDesk(remote func(...string) string) bool {
	return strings.TrimSpace(remote("show-options", "-t", "=arbor:", "-qv", "@arbor-desk")) == "1"
}
