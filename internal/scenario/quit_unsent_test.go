package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTextNotSentWhenArborEndsIsSaidOnHomeAtTheNextStart(t *testing.T) {
	for _, way := range []string{"Ctrl+C", "a closed terminal"} {
		t.Run(way, func(t *testing.T) {
			d, pane := open(t)
			name := startAgent(d, pane)
			keepBusy(d, pane, name)
			act(d, pane, name, "r", "the box that holds", func(s string) bool { return strings.Contains(s, "Hold for "+name) })
			d.Type(pane, "half a tho")
			d.WaitText(pane, "half a tho")
			if way == "Ctrl+C" {
				d.Keys(pane, "C-c")
			} else {
				d.Tmux("kill-session", "-t", "=main")
			}
			d.Wait("Arbor to end", Timeout, func() bool { return !d.HasSession("main") })
			var files []string
			d.Wait("the text's file and the line for the next start", Timeout, func() bool {
				files, _ = filepath.Glob(filepath.Join(d.ArborHome, workspace.UndeliveredDir, "*.txt"))
				_, err := os.Stat(filepath.Join(d.ArborHome, "unsent.jsonl"))
				return len(files) > 0 && err == nil
			})
			if data, err := os.ReadFile(files[0]); err != nil || !strings.HasSuffix(string(data), "\n\nhalf a tho\n") {
				t.Fatalf("file %q: %v", data, err)
			}
			pane = d.StartArbor("main")
			d.WaitScreen(pane, "where the text is", func(s string) bool {
				return strings.Contains(strings.Join(strings.Fields(s), " "), "Text you hadn't sent (to "+name+") is in ")
			})
		})
	}
}

func TestEnterThenCtrlCAtOnceKeepsTheMessageHeld(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, release := keepBusy(d, pane, name)
	act(d, pane, name, "r", "the box that holds", func(s string) bool { return strings.Contains(s, "Hold for "+name) })
	d.Type(pane, "entered and gone")
	d.WaitText(pane, "entered and gone")
	d.Tmux("send-keys", "-t", pane, "Enter", "C-c")
	d.Wait("Arbor to end", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "✎")
	release()
	waitMessage(d, "entered and gone")
}
