package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type codexInTmux struct {
	desk      *tmuxdesk.Desk
	home, dir string
	pane      string
	run       func(...string) string
}

func newCodexInTmux(t *testing.T) *codexInTmux {
	t.Helper()
	socket, run := privateTmux(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	desk := tmuxdesk.New()
	desk.Socket = socket
	return &codexInTmux{desk: desk, home: home, dir: dir, run: run}
}

func codexStandIn(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho codex is up $1\nwhile true; do sleep 0.1; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func (c *codexInTmux) waitFor(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if strings.Contains(c.run("capture-pane", "-p", "-t", c.pane), text) {
			return
		}
	}
	t.Fatalf("the pane never showed %q", text)
}

func (c *codexInTmux) figure(created time.Time) string {
	res := CodexResult{Ok: true, Panes: []CodexPane{{Name: "a", Path: c.dir, PaneID: c.pane, Created: created}}}
	listedPanePIDs(context.Background(), c.desk, nil, &res)
	got, _ := readFiles(&tokens.Cache{}, tokenTargets(c.home, codexHome(c.home), nil, nil, res.Panes))
	fig, ok := got["codex:a"]
	if !ok {
		return ""
	}
	return fig.Text()
}

func TestACodexStartedAgainInItsShellShowsNothingOfTheOneBefore(t *testing.T) {
	c := newCodexInTmux(t)
	c.pane, _ = wBareShell(t, c.run, "a", c.dir)
	opened := time.Now().Add(-2 * time.Hour)
	codexThreadFile(t, c.home, c.dir, "0199aaaa-0000-7000-8000-000000000001", opened.Add(time.Hour), 70000, "")
	bin := codexStandIn(t)
	c.run("send-keys", "-t", c.pane, bin+" new", "Enter")
	c.waitFor(t, "codex is up new")
	if got := c.figure(opened); got != "" {
		t.Errorf("before its first message the row shows %q, the one before it", got)
	}
	c.run("send-keys", "-t", c.pane, "C-c")
	c.run("send-keys", "-t", c.pane, "clear; "+bin+" again", "Enter")
	c.waitFor(t, "codex is up again")
	codexThreadFile(t, c.home, c.dir, "0199aaaa-0000-7000-8000-000000000002", time.Now(), 10000, "")
	if got := c.figure(opened); got != "10%" {
		t.Errorf("after its first message the row shows %q", got)
	}
}

func TestACodexBesideArborKeepsItsFigureWhateverArborsAge(t *testing.T) {
	for how, after := range map[string]string{"alone": "", "under a shell that runs a line": "; true"} {
		t.Run(how, func(t *testing.T) { codexBesideArbor(t, after) })
	}
}

func codexBesideArbor(t *testing.T, after string) {
	c := newCodexInTmux(t)
	now := time.Now()
	codexThreadFile(t, c.home, c.dir, "0199aaaa-0000-7000-8000-000000000001", now.Add(-time.Hour), 70000, "")
	c.run("new-session", "-d", "-s", "a", "-c", c.dir, codexStandIn(t)+" new"+after)
	c.pane = c.run("list-panes", "-t", "=a:", "-F", "#{pane_id}")
	c.waitFor(t, "codex is up new")
	codexThreadFile(t, c.home, c.dir, "0199aaaa-0000-7000-8000-000000000002", time.Now(), 10000, "")
	for when, created := range map[string]time.Time{"in its own session": now, "beside an older Arbor": now.Add(-48 * time.Hour), "beside a newer Arbor": now.Add(time.Hour)} {
		if got := c.figure(created); got != "10%" {
			t.Errorf("%s the row shows %q", when, got)
		}
	}
}
