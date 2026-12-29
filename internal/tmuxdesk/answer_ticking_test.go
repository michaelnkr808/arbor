package tmuxdesk

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestADigitArrivesOnceThoughTheScreenChangesDuringEveryLookAtTheProcesses(t *testing.T) {
	for _, c := range []struct{ screen, size string }{
		{"approval-command-captured-80x24", "80x24"},
		{"approval-edit-captured-130x42", "130x42"},
	} {
		d, target, keys := grokPane(t, c.screen, c.size, 60*time.Millisecond)
		ctx := context.Background()
		screen, err := d.CapturePaneByID(ctx, target.PaneID, answerLines)
		if err != nil {
			t.Fatal(err)
		}
		p := ParsePromptFor(programs.ByID(programs.IDGrok).Program, screen)
		p.PaneID = target.PaneID
		read := d.ReadJob
		d.ReadJob = func(ctx context.Context, pid int) (Job, error) {
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
				out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", target.PaneID, "#{"+pasteCheck+"}\t:#{cursor_x}:#{cursor_y}:")
				if err != nil {
					return Job{}, err
				}
				looked, now, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
				if looked == "" || !strings.Contains(looked, now) {
					break
				}
			}
			return read(ctx, pid)
		}
		if label, err := d.AnswerChoice(ctx, target, p, 3); err != nil || !strings.HasPrefix(label, "3 Yes") {
			t.Errorf("%s: %q, %v; keys %q", c.screen, label, err, keys())
			continue
		}
		for deadline := time.Now().Add(5 * time.Second); keys() == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		}
		time.Sleep(200 * time.Millisecond)
		if got := keys(); got != "\"3\"\n" {
			t.Errorf("%s: keys %q", c.screen, got)
		}
	}
}
