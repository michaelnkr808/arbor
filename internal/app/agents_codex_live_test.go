//go:build live

package app

// A live check of Codex recognition in tmux. It is skipped unless built with
// -tags live and ARBOR_LIVE_REPO is set (a throwaway folder). It starts the
// real codex in a session on a PRIVATE tmux server (its own socket), never
// sends it a message (so no model is used and no Codex session file is made),
// checks that the pane is recognised, and kills that server at the end.
//
//	ARBOR_LIVE_REPO=/path/to/repo go test ./internal/app -tags live -run CodexTmuxLive -v

import (
	"context"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"math/rand"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCodexTmuxLive(t *testing.T) {
	repo := os.Getenv("ARBOR_LIVE_REPO")
	if repo == "" {
		t.Skip("ARBOR_LIVE_REPO is not set")
	}
	t.Setenv("TMUX", "") // never inherit the owner's tmux
	socket := fmt.Sprintf("arbor-live-%d", rand.Intn(100000))
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})

	// A keeper session starts the private server with no config file, so the
	// owner's tmux configuration is never run.
	keeper := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "sleep", "900")
	if out, err := keeper.CombinedOutput(); err != nil {
		t.Fatalf("starting the private tmux server: %v\n%s", err, out)
	}

	desk := tmuxdesk.New()
	desk.Socket = socket
	ctx := context.Background()
	name, err := desk.Start(ctx, tmuxdesk.StartOptions{
		Program: "codex", Name: "arbor-live-codex", Dir: repo,
		Model: "gpt-6-luna", Effort: "low", Sandbox: "read-only",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Give the program a moment to appear as the pane's command.
	var res agentsview.CodexResult
	for i := 0; i < 20; i++ {
		res = agentsview.AskCodex(ctx, desk, nil)
		if len(res.Panes) > 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !res.Ok || len(res.Panes) != 1 || res.Panes[0].Name != name {
		t.Fatalf("codex panes = %+v", res)
	}
	t.Logf("recognised %s, state %q", res.Panes[0].Name, res.Panes[0].State)
	if res.Panes[0].State == agentsview.CodexNeedsYou {
		t.Errorf("a fresh codex was read as %q", res.Panes[0].State)
	}
}
