//go:build live

package app

// A live check of the flags a Codex role starts with. It starts Codex twice on
// a PRIVATE tmux server: once with the bypass flag alone (no --sandbox) and
// once with --sandbox workspace-write, and checks Codex accepts each (it
// reaches its input line and stays running). No message is sent, so no model
// is used.
//
//	ARBOR_LIVE_REPO=/path/to/repo go test ./internal/app -tags live -run CodexFlagsLive -v

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCodexFlagsLive(t *testing.T) {
	repo := os.Getenv("ARBOR_LIVE_REPO")
	if repo == "" {
		t.Skip("ARBOR_LIVE_REPO is not set")
	}
	t.Setenv("TMUX", "")
	socket := fmt.Sprintf("arbor-live-%d", rand.Intn(100000))
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	keeper := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "sleep", "900")
	if out, err := keeper.CombinedOutput(); err != nil {
		t.Fatalf("starting the private tmux server: %v\n%s", err, out)
	}
	desk := tmuxdesk.New()
	desk.Socket = socket
	ctx := context.Background()
	cases := map[string]tmuxdesk.StartOptions{
		"bypass-alone":    {SkipPermissions: true},
		"workspace-write": {Sandbox: "workspace-write"},
	}
	for name, opts := range cases {
		opts.Program, opts.Name, opts.Dir = tmuxdesk.ProgramCodex, "arbor-live-"+name, repo
		opts.Model, opts.Effort = "gpt-6-luna", "low"
		session, err := desk.Start(ctx, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		time.Sleep(3 * time.Second)
		pane := livePaneOf(ctx, desk, session)
		if pane == "" {
			t.Fatalf("%s: codex is not running in %s (it exited on its flags?)", name, session)
		}
		screen, _ := desk.CapturePaneByID(ctx, pane, 30)
		if strings.Contains(screen, "Update available") {
			_ = exec.Command("tmux", "-L", socket, "send-keys", "-t", pane, "Escape").Run()
			time.Sleep(2 * time.Second)
			screen, _ = desk.CapturePaneByID(ctx, pane, 30)
		}
		t.Logf("%s screen:\n%s", name, screen)
		if !tmuxdesk.ComposerVisible(screen) {
			t.Errorf("%s: Codex did not reach its input line", name)
		}
		if pane = livePaneOf(ctx, desk, session); pane != "" {
			_ = desk.SendText(ctx, pane, "/quit")
		}
	}
}

// livePaneOf is the codex pane id of a session, or "".
func livePaneOf(ctx context.Context, desk *tmuxdesk.Desk, session string) string {
	panes, _ := desk.CodexPanes(ctx)
	for _, p := range panes {
		if p.Session == session {
			return p.PaneID
		}
	}
	return ""
}
