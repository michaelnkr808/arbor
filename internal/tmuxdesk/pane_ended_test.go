package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func paneEndsAsTextGoesIn(t *testing.T, d *Desk) {
	t.Helper()
	dir := t.TempDir()
	gone, bin := filepath.Join(dir, "gone"), filepath.Join(dir, "tmux")
	body := "#!/bin/sh\nif [ -e '" + gone + "' ]; then\n" +
		"  case \"$*\" in *capture-pane*|*send-keys*|*if-shell*) echo \"can't find pane: %7\" >&2; exit 1 ;; *display-message*) printf '\\t\\n'; exit 0 ;; esac\nfi\n" +
		"case \"$*\" in *paste-buffer*|*send-keys*-l*) : > '" + gone + "' ;; esac\nexec '" + d.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
}

func TestAPaneThatEndsAsTextGoesInIsSaidForEveryProgram(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	screens := map[string]string{
		programs.IDClaudeCode:  claudeIdle,
		programs.IDCodex:       idleScreen,
		programs.IDOpenCode:    read("testdata/opencode/home-empty-120.ansi") + openCodeCursorMark + " 1 26 21 120 40\n",
		programs.IDGrok:        grokScreen(t, "idle-empty"),
		programs.IDAntigravity: read("../agentsview/testdata/antigravity/01b-after-trust.txt"),
		programs.IDMuse:        read("testdata/muse/home-empty-120.txt"),
	}
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			d, _ := answerDesk(t, screens[k.ID])
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+k.Process()+"\t100\t"+k.Program)
			paneEndsAsTextGoesIn(t, d)
			_, err := d.Reply(context.Background(), agTarget, k.Program, "wrap up now")
			if !errors.Is(err, ErrPaneEnded) || !errors.Is(err, ErrPasteTried) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestACommandWhosePaneEndsSaysSo(t *testing.T) {
	d, _ := answerDesk(t, claudeIdle)
	paneEndsAsTextGoesIn(t, d)
	if err := d.SlashCommand(context.Background(), agTarget, "/close"); !errors.Is(err, ErrPaneEnded) || !errors.Is(err, ErrPasteTried) {
		t.Errorf("err = %v", err)
	}
}
