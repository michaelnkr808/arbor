package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestActEndToEndOverTheStandinSSH(t *testing.T) {
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arba")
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
	socket := filepath.Join(sockDir, fmt.Sprintf("tmux-%d", os.Getuid()), "default")
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(realTmux, append([]string{"-S", socket}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + remoteHome, "TMUX_TMPDIR=" + sockDir}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "standin", "-c", project, "sleep", "600")
	t.Cleanup(func() {
		cmd := exec.Command(realTmux, "-S", socket, "kill-session", "-t", "=standin")
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TMUX_TMPDIR=" + sockDir}
		cmd.Run()
	})
	paneAndPID := strings.Fields(tmux("list-panes", "-t", "=standin:", "-F", "#{pane_id} #{pane_pid}"))
	if len(paneAndPID) != 2 {
		t.Fatalf("list-panes said %q", paneAndPID)
	}
	pane := paneAndPID[0]
	sessions := fmt.Sprintf(`[{"id":"ab12","sessionId":"00000000-1111","name":"standin","cwd":%q,"kind":"interactive","pid":%s,"state":"idle","status":"idle","startedAt":%d}]`,
		project, paneAndPID[1], time.Now().Add(-5*time.Minute).UnixMilli())
	writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncase \"$1\" in\nagents) cat <<'EOF'\n"+sessions+"\nEOF\n;;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n")
	if err := os.Symlink(realTmux, filepath.Join(bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	loginShell := filepath.Join(bin, "loginsh")
	writeScript(t, loginShell, "#!/bin/sh\nPATH='"+bin+"':/usr/bin:/bin:/usr/sbin:/sbin; export PATH\nexec /bin/sh -c \"$2\"\n")
	arbor := filepath.Join(remoteHome, "go", "bin", "arbor")
	if out, err := exec.Command("go", "build", "-o", arbor, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	ssh := filepath.Join(t.TempDir(), "ssh")
	writeScript(t, ssh, "#!/bin/sh\n"+
		"while [ $# -gt 0 ]; do a=$1; shift; if [ \"$a\" = -- ]; then shift; break; fi; done\n"+
		"cd '"+remoteHome+"' || exit 255\n"+
		"exec /usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME='"+remoteHome+"' SHELL='"+loginShell+"' TMUX_TMPDIR='"+sockDir+"' /bin/sh -c \"$*\"\n")
	studio := machines.Machine{Name: "studio", Dest: "studio.local"}
	once := exec.Command(ssh, "-T", "--", "studio.local", machines.RemoteCommand(studio, "report", "--once"))
	out, err := once.Output()
	if err != nil {
		t.Fatalf("report --once: %v", err)
	}
	snap, err := machines.Decode(out)
	if err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	id := ""
	for _, r := range snap.Rows {
		if r.Name == "standin" && r.Pane == pane {
			id = r.ID
		}
	}
	if id == "" {
		t.Fatalf("the report has no stand-in in %s: %+v", pane, snap.Rows)
	}

	marker := filepath.Join(t.TempDir(), "ran")
	text := "arbor-act-probe '; touch " + marker + "; $(touch " + marker + ") `touch " + marker + "`\nsecond line"
	act := func(req machines.ActRequest) machines.ActResult {
		t.Helper()
		req.Version = machines.ActVersion
		r, err := machines.Act(context.Background(), studio, req, machines.Config{SSH: ssh})
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		return r
	}
	if r := act(machines.ActRequest{Act: machines.ActReply, ID: id, Pane: "%99999", Text: text}); r.Done || r.Said != "pane %99999 is not one of the agents there" {
		t.Fatalf("a pane with no agent: %+v", r)
	}
	if r := act(machines.ActRequest{Act: machines.ActReply, ID: id + "x", Pane: pane, Text: text}); r.Done || !strings.Contains(r.Said, "not the one you picked") {
		t.Fatalf("another agent: %+v", r)
	}
	r := act(machines.ActRequest{Act: machines.ActReply, ID: id, Pane: pane, Text: text})
	if r.Done || !strings.HasPrefix(r.Said, "nothing sent to standin: ") {
		t.Fatalf("a reply into a pane that runs no Claude: %+v", r)
	}
	t.Logf("the far side said: %s", r.Said)
	if look := act(machines.ActRequest{Act: machines.ActPrompt, ID: id, Pane: pane}); look.Done || look.Said != "standin is not asking a numbered question" {
		t.Fatalf("a look: %+v", look)
	}
	if screen := tmux("capture-pane", "-p", "-t", pane); strings.Contains(screen, "arbor-act-probe") {
		t.Fatalf("the reply reached the pane:\n%s", screen)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the reply text ran as a command")
	}
	gone := time.Now().Add(10 * time.Second)
	for {
		ps, _ := exec.Command("ps", "-axo", "command=").Output()
		if !strings.Contains(string(ps), arbor) {
			break
		}
		if time.Now().After(gone) {
			t.Fatalf("the far side's arbor still runs:\n%s", ps)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
