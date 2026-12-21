package agentsview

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

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// The poll reads the record of every pane that has one, by tmux session, so
// an agent Claude Code does not list (Codex, OpenCode, Muse Code) has its
// list known too. On a private tmux server (its own socket, no config file).
func TestPollReadsThePaneRecordsOfAgentsClaudeDoesNotList(t *testing.T) {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-poll-mcp-%d", rand.Intn(1_000_000))
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(tmuxBin, append([]string{"-u", "-L", socket, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	dir := t.TempDir()
	run("new-session", "-d", "-s", "cx1", "-c", dir, "sleep", "600")
	run("new-session", "-d", "-s", "plain", "-c", dir, "sleep", "600")
	t.Cleanup(func() { exec.Command(tmuxBin, "-L", socket, "kill-server").Run() })
	run("set-option", "-p", "-F", "-t", "=cx1:", tmuxdesk.MCPOption, "#{pane_id}:0123456789abcdef:projone")
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = tmuxBin, socket
	d.Getenv = func(string) string { return "" }
	res := askTmux(context.Background(), d, nil, "", nil)
	if len(res.PaneMCP) != 1 {
		t.Fatalf("records %+v", res.PaneMCP)
	}
	got := res.PaneMCP["cx1"]
	if got.Rec.Print != "0123456789abcdef" || got.Rec.Project != "projone" || got.Dir == "" {
		t.Fatalf("record of cx1 %+v", got)
	}
}

func TestOpenSignInRunsTheLoginInAPaneBesideArborThatClosesWhenItEnds(t *testing.T) {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-signin-pane-%d", rand.Intn(1_000_000))
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(tmuxBin, append([]string{"-u", "-L", socket, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "arbor-main", "sleep", "600")
	t.Cleanup(func() { exec.Command(tmuxBin, "-L", socket, "kill-server").Run() })
	own := run("list-panes", "-t", "=arbor-main:", "-F", "#{pane_id}")
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = tmuxBin, socket
	d.Getenv = func(k string) string {
		switch k {
		case "TMUX":
			return "/tmp/x,1,0"
		case "TMUX_PANE":
			return own
		}
		return ""
	}
	s := &State{desk: d}
	dir := t.TempDir()
	stop, helper, out := filepath.Join(dir, "stop"), filepath.Join(dir, "helper.json"), filepath.Join(dir, "out")
	if err := os.WriteFile(helper, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	login := SignInRun{Steps: []SignInStep{{
		Name:    "gh",
		Argv:    []string{"sh", "-c", "printf '%s' \"$LOGIN_VAR\" > " + out + "; while [ ! -e " + stop + " ]; do sleep 0.1; done"},
		Env:     []string{"LOGIN_VAR=seen"},
		Cleanup: helper,
	}}}
	if said := s.OpenSignIn(context.Background(), login); !strings.Contains(said, "pane beside Arbor") {
		t.Fatalf("said %q", said)
	}
	panes := func() []string { return strings.Fields(run("list-panes", "-t", "=arbor-main:", "-F", "#{pane_id}")) }
	if got := panes(); len(got) != 2 {
		t.Fatalf("panes while the login runs: %v", got)
	}
	if err := os.WriteFile(stop, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); len(panes()) != 1; time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatalf("the pane did not close: %v", panes())
		}
	}
	if got, _ := os.ReadFile(out); string(got) != "seen" {
		t.Errorf("the login ran with %q", got)
	}
	if _, err := os.Stat(helper); err == nil {
		t.Error("the helper file was left")
	}
	if said := (&State{}).OpenSignIn(context.Background(), login); !strings.Contains(said, "not running in tmux") {
		t.Errorf("with no desk: %q", said)
	}
}
