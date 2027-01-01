package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAPanesShellHistoryIsNotTakenForGroksTopLine(t *testing.T) {
	const old = "  main /p/old                  111k / 500k │ [Dashboard]"
	for name, c := range map[string]struct{ top, want string }{
		"its own top line":    {"  main /p/new                  245k / 500k │ [Dashboard]", "245k"},
		"its top line hidden": {"  Allow this command?", ""},
	} {
		t.Run(name, func(t *testing.T) {
			d, run := privateDesk(t)
			dir := t.TempDir()
			screen := filepath.Join(dir, "screen")
			if err := os.WriteFile(screen, []byte(strings.Repeat(old+"\n", 60)+"\x1b[?1049h\x1b[H"+c.top+"\r\nready"), 0o600); err != nil {
				t.Fatal(err)
			}
			grok := filepath.Join(dir, "grok")
			if err := os.WriteFile(grok, []byte("#!/bin/sh\ncat '"+screen+"'\nexec sleep 600\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			run("new-session", "-d", "-s", "gk", "-x", "100", "-y", "20", grok)
			for deadline := time.Now().Add(15 * time.Second); !strings.Contains(run("capture-pane", "-p", "-t", "gk:"), "ready"); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the stand-in did not draw its screen")
				}
			}
			_, _, basic, err := d.AllAgentPanes(context.Background())
			if err != nil || len(basic) != 1 || basic[0].History == 0 {
				t.Fatalf("panes %+v %v", basic, err)
			}
			whole := ""
			note := d.ReadScreens(context.Background(), basic, 20, func(string) func(string) ScreenNote {
				return func(text string) ScreenNote {
					if len(text) > len(whole) {
						whole = text
					}
					return ScreenNote{Context: tokens.GrokContextShown(text)}
				}
			})[0]
			if note.Context != c.want || !strings.Contains(whole, "/p/old") {
				t.Errorf("figure %q, want %q; read:\n%s", note.Context, c.want, whole)
			}
		})
	}
}
