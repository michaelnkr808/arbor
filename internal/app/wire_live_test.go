//go:build live

package app

// A live check of the first message of a Codex role. It is skipped unless
// built with -tags live and ARBOR_LIVE_REPO is set (a throwaway folder). It
// starts the real codex on a PRIVATE tmux server (its own socket, no config
// file), types a one-word task as the first message, and watches the row go
// to "working" and back to "idle". It then quits Codex from inside and kills
// the private server. It uses the owner's Codex subscription for one tiny
// reply on the cheapest model.
//
//	ARBOR_LIVE_REPO=/path/to/repo go test ./internal/app -tags live -run CodexFirstMessageLive -v

import (
	"context"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCodexFirstMessageLive(t *testing.T) {
	repo := os.Getenv("ARBOR_LIVE_REPO")
	if repo == "" {
		t.Skip("ARBOR_LIVE_REPO is not set")
	}
	t.Setenv("TMUX", "") // never inherit the owner's tmux
	socket := fmt.Sprintf("arbor-live-%d", rand.Intn(100000))
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	keeper := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "sleep", "900")
	if out, err := keeper.CombinedOutput(); err != nil {
		t.Fatalf("starting the private tmux server: %v\n%s", err, out)
	}

	desk := tmuxdesk.New()
	desk.Socket = socket
	ctx := context.Background()
	name, err := desk.Start(ctx, tmuxdesk.StartOptions{
		Program: tmuxdesk.ProgramCodex, Name: "arbor-live-role", Dir: repo,
		Model: "gpt-6-luna", Effort: "low", Sandbox: "read-only",
	})
	if err != nil {
		t.Fatal(err)
	}
	// First, as the owner would, decline the update notice if Codex shows one
	// (Esc skips it this time and writes nothing). Arbor itself never answers
	// such a screen: SendFirstMessage refuses to type over it, which an
	// earlier run of this test showed on a real update notice.
	time.Sleep(3 * time.Second)
	if panes, _ := desk.CodexPanes(ctx); len(panes) == 1 {
		screen, _ := desk.CapturePaneByID(ctx, panes[0].PaneID, 20)
		if strings.Contains(screen, "Update available") {
			err := desk.SendFirstMessage(ctx, name, "must not be typed", 2*time.Second)
			if err != tmuxdesk.ErrComposerNotShown {
				t.Fatalf("over the update notice: err = %v, want ErrComposerNotShown", err)
			}
			t.Log("SendFirstMessage refused to type over the update notice; declining it by hand")
			_ = exec.Command("tmux", "-L", socket, "send-keys", "-t", panes[0].PaneID, "Escape").Run()
			time.Sleep(2 * time.Second)
		}
	}
	const prompt = "You are a test role.\nReply with the single word pong and nothing else."
	if err := desk.SendFirstMessage(ctx, name, prompt, 15*time.Second); err != nil {
		panes, _ := desk.CodexPanes(ctx)
		for _, p := range panes {
			screen, _ := desk.CapturePaneByID(ctx, p.PaneID, 20)
			t.Logf("screen when it failed:\n%s", screen)
		}
		t.Fatalf("SendFirstMessage: %v", err)
	}

	// Watch the state: it must reach "working" and then "idle".
	sawWorking, sawIdle := false, false
	var last agentsview.CodexState
	for i := 0; i < 90 && !sawIdle; i++ {
		res := agentsview.AskCodex(ctx, desk, nil)
		if len(res.Panes) == 1 {
			last = res.Panes[0].State
			sawWorking = sawWorking || last == agentsview.CodexWorking
			sawIdle = sawIdle || (sawWorking && last == agentsview.CodexIdle)
		}
		time.Sleep(time.Second)
	}
	panes, _ := desk.CodexPanes(ctx)
	if len(panes) != 1 {
		t.Fatalf("codex panes = %+v", panes)
	}
	screen, _ := desk.CapturePaneByID(ctx, panes[0].PaneID, 30)
	t.Logf("final screen:\n%s", screen)
	if !strings.Contains(screen, "pong") {
		t.Errorf("the reply to the first message is not on screen")
	}
	if !sawWorking || !sawIdle {
		t.Errorf("states: working seen %v, idle after working seen %v, last %q", sawWorking, sawIdle, last)
	}

	// Quit Codex from inside, as the owner would.
	if err := desk.SendText(ctx, panes[0].PaneID, "/quit"); err != nil {
		t.Errorf("typing /quit: %v", err)
	}
}
