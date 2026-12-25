package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func (e *deskEnv) pausedHand(t *testing.T) {
	t.Helper()
	runFlow(e.m, e.stopsIt(t))
	e.isGone(t)
	e.poll(t)
	tree.ForgetHeldFlags()
	reopen(t, e)
}

func rowOf(screen, name string) (row, under string) {
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		if strings.Contains(l, name) && i+1 < len(lines) {
			return l, lines[i+1]
		}
	}
	return "", ""
}

func TestTheRowKeepsTheNameAndNamesTheLostFlagWholeAtEveryWidth(t *testing.T) {
	for name, c := range map[string]struct {
		argv []string
		flag string
	}{
		"a short flag": {[]string{"--settings", "/home/o/mine.json"}, "--settings"},
		"a long flag":  {[]string{"--append-system-prompt", "---\nname: Acme"}, "--append-system-prompt"},
		"several":      {[]string{"--settings", "/home/o/mine.json", "--agent", "x", "--system-prompt", "-y"}, "--settings"},
	} {
		t.Run(name, func(t *testing.T) {
			e := handStartedAs(t, c.argv...)
			e.pausedHand(t)
			for _, width := range []int{80, 100, 120, 160} {
				oneOnAt(e.m, width, 40)
				e.m.View()
				row, under := rowOf(screenOf(e.m), "out-agent")
				if !strings.Contains(row, "paused") || strings.Contains(row, "--") {
					t.Errorf("%d columns: row %q", width, row)
				}
				said := strings.Trim(strings.Split(strings.TrimLeft(under, "│"), "│")[0], " ")
				if words := strings.Fields(strings.ReplaceAll(said, ",", " ")); !slices.Contains(words, c.flag) || strings.Contains(said, "…") || words[0] != "no" && words[0] != "without" && words[0] != "comes" {
					t.Errorf("%d columns: under it %q", width, said)
				}
			}
		})
	}
}

func TestTheEnterNoticeKeepsAFlagOnOneLineAt80Columns(t *testing.T) {
	e := handStartedAs(t, "--settings", "/home/o/mine.json")
	e.pausedHand(t)
	oneOnAt(e.m, 80, 40)
	cursorOnAgent(t, e, e.handRow(t), e.b)
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "--settings") {
		t.Fatalf("Enter says %q", e.m.notice)
	}
	found := false
	for _, l := range strings.Split(screenOf(e.m), "\n") {
		found = found || strings.Contains(l, "its --settings") || strings.HasPrefix(strings.TrimSpace(l), "--settings")
		if ansi.StringWidth(l) > 80 {
			t.Errorf("too wide: %q", l)
		}
	}
	if !found {
		t.Errorf("the flag is broken over two lines:\n%s", screenOf(e.m))
	}
}

func TestASecretOfAHandStartedAgentIsOnNoScreen(t *testing.T) {
	const secret = "{\"mcpServers\":{\"gh\":{\"env\":{\"GITHUB_TOKEN\":\"hunter2\"}}}}"
	e := handStartedAs(t, "--mcp-config", secret, "--chrome")
	was := agentops.ProcessGone
	t.Cleanup(func() { agentops.ProcessGone = was })
	quiet := func(when string) {
		t.Helper()
		for _, width := range []int{80, 160} {
			oneOnAt(e.m, width, 40)
			if screen := screenOf(e.m); strings.Contains(screen, "hunter2") || strings.Contains(e.m.notice, "hunter2") {
				t.Errorf("%s at %d columns, notice %q:\n%s", when, width, e.m.notice, screen)
			}
		}
		if data, err := os.ReadFile(e.ws.SessionPath(e.b.ID)); err == nil && strings.Contains(string(data), "hunter2") {
			t.Errorf("%s the session file holds %s", when, data)
		}
	}
	runFlow(e.m, e.stopsIt(t))
	quiet("after the stop")
	e.isGone(t)
	e.poll(t)
	quiet("once paused")
	cursorOnAgent(t, e, e.handRow(t), e.b)
	press(e.m, "enter")
	quiet("after Enter")
	if o := e.wBringsItBack(t, ""); !slices.Equal(o.ExtraFlags, []string{"--mcp-config", secret, "--chrome"}) {
		t.Errorf("w in the same window started it with %q", o.ExtraFlags)
	}
	quiet("after w")
}
