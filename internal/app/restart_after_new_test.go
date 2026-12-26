package app

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func afterNewInOpenCode(t *testing.T, width int) *ocCloseEnv {
	t.Helper()
	c, _ := ocShownEnv(t)
	db := tokens.OpenCodeDB(c.m.userHome)
	data, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("ses_"+strings.Repeat("C", 26)), []byte(ocOldID))
	if err := os.WriteFile(db, data, 0o600); err != nil {
		t.Fatal(err)
	}
	c.setPanes(ocPaneLineIn(c.name, "%1", c.wt), "%1\tOpenCode")
	c.m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	selectAgent(t, c.m, c.name)
	c.poll(t)
	if _, why := tokens.OpenCodeShown(db, tokens.OpenCodeScreen{Dir: c.wt, Own: c.node(t).ResumeID, Title: "OpenCode"}); why == "" {
		t.Fatal("the start screen after /new is taken for the agent's own session")
	}
	return c
}

func TestAfterNewInOpenCodeEachCommandActsOrSaysTheWayOutWhole(t *testing.T) {
	for _, width := range []int{80, 120} {
		for name, act := range map[string]func(c *ocCloseEnv){
			"w":             func(c *ocCloseEnv) { drain(c.m, pressCmd(c.m, "w")) },
			":restart":      func(c *ocCloseEnv) { drain(c.m, command(c.m, "restart")) },
			":restart NAME": func(c *ocCloseEnv) { drain(c.m, command(c.m, "restart "+c.name)) },
		} {
			c := afterNewInOpenCode(t, width)
			act(c)
			said := strings.Join(strings.Fields(screenText(c.m)), " ")
			for _, want := range []string{"start screen", "send it a message, or open its own session again, then try again"} {
				if !strings.Contains(said, want) {
					t.Errorf("%s at %d columns: the screen lacks %q:\n%s", name, width, want, screenText(c.m))
				}
			}
			if c.node(t).Paused || c.stops != 0 {
				t.Errorf("%s: stopped it", name)
			}
		}
		c := afterNewInOpenCode(t, width)
		c.ask(t)
	}
}

func TestUpdateNeverBlamesTheConnectionWhenGitHubAnsweredThatNoReleaseIsOut(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.shows(offerLine)
	e.r.Set(func(r *testkit.Release) { r.Status = http.StatusNotFound })
	feed(e.m, e.m.updateCommand())
	e.hides("check your connection")
	e.shows("GitHub names no release right now; Home still offers Arbor 0.2.0")
	e.key("j")
	e.shows(offerLine)
}
