package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCloseAndRestartNameTheListOrTheWidthOfAnOpenCodeRow(t *testing.T) {
	for screen, want := range map[string]string{
		"palette-120":    tmuxdesk.OpenCodeDialogWhy,
		"home-empty-30":  tmuxdesk.OpenCodeNarrowWhy,
		"shell-mode-120": tmuxdesk.OpenCodeShellWhy,
	} {
		data, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "opencode", screen+".ansi"))
		if err != nil {
			t.Fatal(err)
		}
		plain := string(regexp.MustCompile("\x1b\\[[0-9;:]*m").ReplaceAll(data, nil))
		for _, command := range []string{"close", "restart"} {
			c := newOCCloseEnv(t)
			c.show(t, plain)
			selectAgent(t, c.m, c.name)
			colon(c.m, command)
			if !strings.Contains(c.m.notice, want) || c.m.closing.phase != closeNone {
				t.Errorf(":%s on %s: %q", command, screen, c.m.notice)
			}
		}
	}
}
