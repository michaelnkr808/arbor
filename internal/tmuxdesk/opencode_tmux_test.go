package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAnOpenCodeAgentInARealTmuxIsFoundWhenItsHomeHasASpaceAndItShowsAsNode(t *testing.T) {
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-octest-%d", rand.Intn(1_000_000))
	tmux := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, tmuxPath, append([]string{"-L", socket}, args...)...)
		c.Env = append(cleanEnv(), "TMUX=")
		out, err := c.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { _, _ = tmux("kill-server") })
	home := filepath.Join(t.TempDir(), "Application Support", `a"b é`)
	bin := t.TempDir()
	main := filepath.Join(t.TempDir(), "main.go")
	node := "package main\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"time\"\n)\n\nfunc main() {\n\t_ = exec.Command(os.Args[1], \"-L\", os.Args[2], \"wait-for\", \"-S\", os.Args[3]).Run()\n\ttime.Sleep(time.Minute)\n}\n"
	if err := os.WriteFile(main, []byte(node), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "node"), main)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in node: %v %s", err, out)
	}
	seen := filepath.Join(bin, "seen")
	stand := filepath.Join(bin, "opencode")
	script := "#!/bin/sh\nprintf '%s' \"$OPENCODE_CONFIG\" > '" + seen + "'\nexec '" + filepath.Join(bin, "node") + "' '" + tmuxPath + "' '" + socket + "' ready\n"
	if err := os.WriteFile(stand, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "60"); err != nil {
		t.Fatalf("starting the server: %v %s", err, out)
	}
	ready := func(what string) {
		t.Helper()
		if out, err := tmux("wait-for", "ready"); err != nil {
			t.Fatalf("%s never ran: %v %s", what, err, out)
		}
	}

	d := New()
	d.Socket, d.OpenCodeBin = socket, stand
	d.OpenCodeConfigDir = filepath.Join(home, "arbor", "opencode")
	d.Getenv = func(string) string { return "" }
	d.Timeout, d.StartTimeout = 10*time.Second, 10*time.Second
	work := t.TempDir()
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: work, Model: "opencode/big-pickle"}); err != nil {
		t.Fatal(err)
	}
	ready("the agent Arbor started")
	got, err := os.ReadFile(seen)
	if err != nil || filepath.Dir(string(got)) != d.OpenCodeConfigDir {
		t.Fatalf("OPENCODE_CONFIG = %q (%v), want a file in %q", got, err, d.OpenCodeConfigDir)
	}
	if data, err := os.ReadFile(string(got)); err != nil || string(data) != `{"model":"opencode/big-pickle"}` {
		t.Errorf("config %q %v", data, err)
	}

	if out, err := tmux("new-session", "-d", "-s", "hand", "-c", work, "--", "/usr/bin/env", "OPENCODE_CONFIG="+string(got), stand); err != nil {
		t.Fatalf("hand start: %v %s", err, out)
	}
	ready("the hand-started one")

	shown, _ := tmux("list-panes", "-a", "-F", "#{session_name} #{pane_current_command}")
	if !strings.Contains(shown, "oc node") || !strings.Contains(shown, "hand node") {
		t.Fatalf("the panes show %q", shown)
	}
	codex, openCode, err := d.AgentPanes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range openCode {
		names[p.Session] = true
	}
	if !names["oc"] || !names["hand"] || len(openCode) != 2 || len(codex) != 0 {
		t.Errorf("opencode panes %+v, codex %+v", openCode, codex)
	}
	starts, _ := tmux("list-panes", "-t", "=oc:", "-F", "#{pane_start_command}")
	if strings.Contains(starts, "OPENCODE_CONFIG") || !strings.HasSuffix(strings.TrimSpace(starts), "--standalone") {
		t.Errorf("start command %q", starts)
	}
}
