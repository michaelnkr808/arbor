package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAReplyOpenCodeCantTakeSaysTheReasonAStopSays(t *testing.T) {
	r := newOpenCodeRig(t)
	bare := t.TempDir()
	for _, ext := range []string{".ansi", ".info"} {
		data, err := os.ReadFile(filepath.Join(r.screens, "home-empty-120"+ext))
		if err != nil {
			t.Fatal(err)
		}
		data = regexp.MustCompile("\x1b\\[[0-9;:]*m").ReplaceAll(data, nil)
		if err := os.WriteFile(filepath.Join(bare, "home-empty-120"+ext), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	real := r.screens
	for i, c := range []struct{ name, screen, dir, says string }{
		{"no colours", "home-empty-120", bare, "OpenCode draws its hint like typed text"},
		{"half a key", "leader-key-120", real, "OpenCode waits for a second key"},
		{"a dialog", "status-dialog-120", real, OpenCodeDialogWhy},
		{"a list", "palette-120", real, OpenCodeUnreadWhy},
		{"too narrow", "home-empty-44", real, OpenCodeTooNarrow},
	} {
		r.screens = c.dir
		a := r.start("oc"+strconv.Itoa(i), c.screen)
		if c.name == "too narrow" {
			if _, err := r.tmux("resize-window", "-t", a.name, "-x", "43", "-y", "40"); err != nil {
				t.Fatal(err)
			}
		}
		stop := r.d.QuitBlocked(context.Background(), a.name, a.pane, a.pid, programs.ByID(programs.IDOpenCode).Quit())
		err := a.reply("hello from arbor, a short reply")
		if err == nil || !errors.Is(err, ErrScreenChanged) || err.Error() != stop || !strings.Contains(stop, c.says) {
			t.Errorf("%s: the reply says %v, the stop %q", c.name, err, stop)
		}
		if got := a.keys(); got != "" {
			t.Errorf("%s: keys reached the program: %q", c.name, got)
		}
	}
}
