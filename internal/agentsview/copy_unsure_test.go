package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestACopyWhoseStartTmuxNeverAnsweredIsNotSaidToRun(t *testing.T) {
	s, _, _, _ := newState(t)
	fake := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ncase \" $* \" in *\" new-session \"*) exec sleep 30 ;; esac\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	desk := tmuxdesk.New()
	desk.TmuxBin, desk.ClaudeBin, desk.StartTimeout = fake, "/bin/sh", time.Second
	k := programs.ByID(programs.IDGrok)
	start := s.provenCopy(func(ctx context.Context, _ tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		return desk.StartRecorded(ctx, tmuxdesk.StartOptions{Name: "try-it", Dir: t.TempDir()})
	}, nil, &branchPlan{Runtime: k.Runtime}, "try-it", nil, &madeCopy{})
	_, err := start(context.Background(), tmuxdesk.StartOptions{})
	refused := copyRefusedIn(err)
	if refused == nil || !tmuxdesk.StartMayHaveRun(err) {
		t.Fatalf("%v", err)
	}
	got := refused.notice(k)
	if !strings.HasPrefix(got, "try-it may run without its message: ") || !strings.Contains(got, "end it yourself if it does") {
		t.Errorf("notice %q", got)
	}
}
