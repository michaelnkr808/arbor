package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
)

// Machines end to end: this computer's Arbor (built the way main builds it)
// watches a "remote" that is the real `arbor report` of a freshly built
// arbor, reached through a stand-in ssh. The stand-in drops the options and
// the destination and runs the rest with sh -c under a bare environment, as
// sshd would: PATH=/usr/bin:/bin:/usr/sbin:/sbin, its own home, a login shell
// that knows where tmux and claude are, and a private TMUX_TMPDIR passed by
// hand (env -i would drop it, and tmux would then reach the owner's server).
// The remote's agent is a stand-in in a tmux session on that private server.
func TestMachinesEndToEnd(t *testing.T) {
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arbm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	remoteHome, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, _ := filepath.EvalSymlinks(t.TempDir())
	bin := t.TempDir()

	// The stand-in agent, on the private tmux server.
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(realTmux, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + remoteHome, "TMUX_TMPDIR=" + sockDir}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "standin", "-c", project, "sleep", "600")
	t.Cleanup(func() {
		cmd := exec.Command(realTmux, "kill-server")
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TMUX_TMPDIR=" + sockDir}
		cmd.Run()
	})
	paneAndPID := strings.Fields(tmux("list-panes", "-t", "=standin:", "-F", "#{pane_id} #{pane_pid}"))
	if len(paneAndPID) != 2 {
		t.Fatalf("list-panes said %q", paneAndPID)
	}

	// The remote's programs: a claude that lists the stand-in, tmux, and a
	// login shell that puts them on PATH (the report asks it, pathfix.go).
	sessions := fmt.Sprintf(`[{"id":"ab12","sessionId":"00000000-1111","name":"standin","cwd":%q,"kind":"interactive","pid":%s,"state":"working","status":"busy","startedAt":%d}]`,
		project, paneAndPID[1], time.Now().Add(-5*time.Minute).UnixMilli())
	writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncase \"$1\" in\nagents) cat <<'EOF'\n"+sessions+"\nEOF\n;;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n")
	if err := os.Symlink(realTmux, filepath.Join(bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	loginShell := filepath.Join(bin, "loginsh")
	writeScript(t, loginShell, "#!/bin/sh\nPATH='"+bin+"':/usr/bin:/bin:/usr/sbin:/sbin; export PATH\nexec /bin/sh -c \"$2\"\n")

	// arbor itself, built from this tree into ~/go/bin of the remote's home,
	// where the remote command's finder looks (no path is saved).
	arbor := filepath.Join(remoteHome, "go", "bin", "arbor")
	build := exec.Command("go", "build", "-o", arbor, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	// The laptop side, twice: with the bare environment sshd gives when the
	// client sends no locale, and with LANG set (what macOS's ssh sends by
	// default, SendEnv LANG LC_*). The report asks tmux for UTF-8 output
	// whatever the locale (tmux -u), so both find the agent in its pane and
	// list it with its real state: never as a terminal session.
	for _, c := range []struct{ lang, word string }{{"", "work"}, {"en_US.UTF-8", "work"}} {
		t.Run("LANG="+c.lang, func(t *testing.T) {
			lang := ""
			if c.lang != "" {
				lang = "LANG=" + c.lang + " "
			}
			// The stand-in ssh.
			ssh := filepath.Join(t.TempDir(), "ssh")
			writeScript(t, ssh, "#!/bin/sh\n"+
				"while [ $# -gt 0 ]; do a=$1; shift; if [ \"$a\" = -- ]; then shift; break; fi; done\n"+
				"cd '"+remoteHome+"' || exit 255\n"+
				"exec /usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME='"+remoteHome+"' SHELL='"+loginShell+"' TMUX_TMPDIR='"+sockDir+"' "+lang+"/bin/sh -c \"$*\"\n")
			t.Setenv("ARBOR_SSH", ssh)
			lines, head, agent := laptopShows(t)
			row, _, _ := strings.Cut(lines[agent], "││") // the list's part of the line
			if !strings.Contains(lines[head], "1 agent") || !strings.Contains(row, c.word) || strings.Contains(row, "term") {
				t.Fatalf("heading %q, agent %q (want it to say %q)", lines[head], lines[agent], c.word)
			}
			// What the laptop reads, one line of it: the agent with its real
			// state and the pane it runs in on the remote.
			once := exec.Command(ssh, "-T", "--", "studio.local", machines.RemoteCommand(machines.Machine{Name: "studio", Dest: "studio.local"}, "report", "--once"))
			out, err := once.Output()
			if err != nil {
				t.Fatalf("report --once through the stand-in ssh: %v", err)
			}
			snap, err := machines.Decode(out)
			if err != nil {
				t.Fatalf("decode %q: %v", out, err)
			}
			found := false
			for _, r := range snap.Rows {
				if r.Name == "standin" {
					found = true
					if r.Pane != paneAndPID[0] || !strings.HasPrefix(r.State, "work") || r.Dim {
						t.Fatalf("the stand-in comes as pane %q, state %q, faint %v; want pane %s, working", r.Pane, r.State, r.Dim, paneAndPID[0])
					}
				}
			}
			if !found {
				t.Fatalf("the report has no stand-in: %+v", snap.Rows)
			}
			t.Logf("\n%s\n%s", lines[head], strings.Join(lines[head+1:agent+1], "\n"))
		})
	}
	// Every report has stopped: no process of the remote's arbor is left.
	gone := time.Now().Add(10 * time.Second)
	for {
		out, _ := exec.Command("ps", "-axo", "command=").Output()
		if !strings.Contains(string(out), arbor) {
			break
		}
		if time.Now().After(gone) {
			t.Fatalf("the remote's arbor still runs after StopMachines:\n%s", out)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// laptopShows builds this computer's Arbor as main builds it, in a temp home
// with studio saved (so the fleet comes from buildModel and ARBOR_SSH), waits
// until studio's stand-in agent is drawn under studio's heading, and stops the
// machines. It returns the screen's lines and where the heading and the agent are.
func laptopShows(t *testing.T) (lines []string, head, agent int) {
	t.Helper()
	laptopHome, userHome := t.TempDir(), t.TempDir()
	if err := machines.Save(filepath.Join(laptopHome, machines.FileName), []machines.Machine{{Name: "studio", Dest: "studio.local"}}); err != nil {
		t.Fatal(err)
	}
	model, err := buildModel(startOptions{configDir: laptopHome, root: userHome, userHome: userHome})
	if err != nil {
		t.Fatal(err)
	}
	defer model.StopMachines()
	deadline := time.Now().Add(90 * time.Second)
	model.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	model.View()
	model.Update(tea.KeyMsg{Type: tea.KeyEsc}) // Arbor starts on Home; Esc goes to the list
	for {
		model.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
		lines = strings.Split(ansi.Strip(model.View()), "\n")
		head, agent = -1, -1
		for i, l := range lines {
			s := strings.TrimLeft(strings.TrimPrefix(l, "│"), " ")
			if head < 0 && strings.HasPrefix(s, "studio ") {
				head = i
			}
			if head >= 0 && i > head && strings.Contains(l, "standin") {
				agent = i
				break
			}
		}
		if head >= 0 && agent >= 0 {
			return lines, head, agent
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in agent never showed under studio:\n%s", strings.Join(lines, "\n"))
		}
		time.Sleep(200 * time.Millisecond)
	}
}
