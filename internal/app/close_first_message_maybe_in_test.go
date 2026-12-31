package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCloseNeverSaysATextThatMayBeInWasNotTyped(t *testing.T) {
	for what, set := range map[string]func(c *codexCloseEnv){
		"its project lines":   func(*codexCloseEnv) {},
		"its identity prompt": func(c *codexCloseEnv) { c.fresh.Prompted = true },
		"its first message, which says where it left off,": func(c *codexCloseEnv) { c.fresh.Handed = true },
	} {
		t.Run(what, func(t *testing.T) {
			c := newCodexCloseEnv(t)
			c.fresh.PromptErr = fmt.Errorf("tmux failed%w", quiet{tmuxdesk.ErrPasteTried})
			set(c)
			c.closesThrough(t)
			if want := "Closed " + c.name + ": it starts again as a new conversation; Arbor can't tell whether " + what + " went in (tmux failed): look at its pane"; c.m.notice != want {
				t.Errorf("notice %q, want %q", c.m.notice, want)
			}
		})
	}
	t.Run("a lead", func(t *testing.T) {
		c := newCodexCloseEnv(t)
		if err := c.m.ws.SetProjectLead(c.a.ID, c.name); err != nil {
			t.Fatal(err)
		}
		c.fresh.Greeted, c.fresh.PromptErr = true, fmt.Errorf("tmux failed%w", quiet{tmuxdesk.ErrPasteTried})
		c.poll(t)
		selectAgent(t, c.m, c.name)
		colon(c.m, "close")
		closeStep(c.m, pressCmd(c.m, "y"))
		sent := c.send.all()
		if len(sent) != 1 {
			t.Fatalf("typed %v notice %q", sent, c.m.notice)
		}
		c.says(t, "user", sent[0].text)
		c.show(t, workingScreen)
		c.says(t, "assistant", "Memory: brief updated\nGit: nothing to commit\nOpen loops: none")
		c.show(t, finishedScreen)
		c.show(t, finishedScreen)
		if n := c.m.notice; !strings.Contains(n, "can't tell whether its first message went in (tmux failed)") || strings.Contains(n, "could not type") {
			t.Errorf("notice %q", n)
		}
	})
}

type quiet struct{ err error }

func (quiet) Error() string   { return "" }
func (q quiet) Unwrap() error { return q.err }
