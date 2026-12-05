package tmuxdesk

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestLiveCapturePane reads the screen of a real pane on a private tmux server
// (ARBOR_LIVE_TMUX=1, see live_test.go). The pane prints a colored word, which
// must come back as plain text.
func TestLiveCapturePane(t *testing.T) {
	d, socket := liveSetup(t)
	// The first call starts the server, which keeps the output pipe open; so
	// the call that starts it is a "keeper" session with its output discarded.
	keeper := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "sleep", "900")
	keeper.Env = append(cleanEnv(), "TMUX=")
	if out, err := keeper.CombinedOutput(); err != nil {
		t.Fatalf("keeper: %v %s", err, out)
	}
	liveTmux(t, socket, "new-session", "-d", "-s", "arbor-live-cap", "-x", "80", "-y", "24",
		`printf '\033[31mred-word\033[0m and plain\n'; sleep 30`)
	var got string
	waitFor(t, "the pane to print", 5*time.Second, func() bool {
		out, err := d.CapturePane(context.Background(), "arbor-live-cap", 40)
		got = out
		return err == nil && strings.Contains(out, "red-word")
	})
	if !strings.Contains(got, "red-word and plain") || strings.Contains(got, "\x1b") {
		t.Errorf("capture = %q, want plain text without escape codes", got)
	}
}
