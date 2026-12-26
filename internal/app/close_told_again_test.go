package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type backAgain struct {
	opts tmuxdesk.StartOptions
	text string
}

func (c *handedClose) comesBack(t *testing.T) backAgain {
	t.Helper()
	return c.startsAgain(t, func(n *tree.Node) {
		n.StoppedByRestart, n.Paused = true, false
		cmd := c.m.tv.BeginRestoreAll()
		if !c.m.tv.RestorePending() {
			t.Fatalf("R did not ask: %q", c.m.notice)
		}
		runRestoreCmds(c.m, cmd)
		screenOf(c.m)
		_, cmd = c.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
		runRestoreCmds(c.m, cmd)
	})
}

func (c *handedClose) startsAgain(t *testing.T, start func(n *tree.Node)) backAgain {
	t.Helper()
	var got []backAgain
	c.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		data, _ := os.ReadFile(o.PromptFile)
		got = append(got, backAgain{opts: o, text: string(data) + strings.Join(o.Args, " ")})
		return tmuxdesk.Started{Name: o.Name, Pane: "%77", PID: 7700}, false, nil
	})
	c.m.agents.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
		got[len(got)-1].text += text
		return nil
	})
	n := c.node(t)
	n.Process.PaneStart = time.Now().UTC().Add(-time.Minute).Format(time.ANSIC)
	if n.WorktreePath != "" {
		git := "git init -q -b " + n.WorktreeBranch + " && git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m start"
		if out, err := exec.Command("sh", "-c", "cd '"+n.WorktreePath+"' && { test -e .git || { "+git+"; }; }").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	start(n)
	if len(got) != 1 {
		t.Fatalf("%d starts: %q", len(got), c.m.notice)
	}
	return got[0]
}

func (c *handedClose) openCodeDB(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../tokens/testdata/opencode.db")
	if err != nil {
		t.Fatal(err)
	}
	db := tokens.OpenCodeDB(c.m.userHome)
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAnAgentClosedBeforeARestartIsStillToldWhereItLeftOff(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		standInOnPath(t, k.Program)
		c := handedOn(t, k)
		c.asks(t)
		c.goesThrough(t)
		if k.IsOpenCode() {
			c.openCodeDB(t)
		}
		for _, turn := range []string{"the first restart", "the second"} {
			conv := c.node(t).ResumeID
			got := c.comesBack(t)
			if k.IsGrok() {
				if got.opts.Resume != conv || conv == "" {
					t.Errorf("%s: its session keeps what it was told, and it came back in %q, not %q", turn, got.opts.Resume, conv)
				}
				continue
			}
			if strings.Count(got.text, c.handed[0]) != 1 {
				t.Errorf("%s: told %q, want once %q; notice %q", turn, got.text, c.handed[0], c.m.notice)
			}
		}
	})
}

func TestAnAgentThatWasSpokenToSinceItsCloseIsNotToldAgain(t *testing.T) {
	c := handedOn(t, programs.ByID(programs.IDClaudeCode))
	c.asks(t)
	c.goesThrough(t)
	n := c.node(t)
	dir := filepath.Join(claudecode.ProjectsDirs(c.m.userHome)[0], "somewhere")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, n.ResumeID+".jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	n.ResumeID = "0b1f6a52-3c55-4c0e-9d3e-3f1f0e6c8a11"
	if got := c.comesBack(t); strings.Contains(got.text, "You were closed") {
		t.Errorf("told again: %q", got.text)
	}
}

func TestAnAgentPausedRightAfterItsCloseIsStillToldWhereItLeftOff(t *testing.T) {
	c := handedOn(t, programs.ByID(programs.IDClaudeCode))
	c.asks(t)
	c.goesThrough(t)
	for _, turn := range []string{"the first w", "the second"} {
		got := c.startsAgain(t, func(n *tree.Node) {
			if n.ResumeID == "" {
				n.ResumeID = "0b1f6a52-3c55-4c0e-9d3e-3f1f0e6c8a11"
			}
			n.Paused = true
			_ = c.m.tree.SetClaudeState(n.ID, "paused", tree.StatusIdle)
			c.poll(t)
			selectAgent(t, c.m, c.name)
			runRestoreCmds(c.m, pressCmd(c.m, "w"))
		})
		if strings.Count(got.text, c.handed[0]) != 1 {
			t.Errorf("%s: told %q, want once %q; notice %q", turn, got.text, c.handed[0], c.m.notice)
		}
	}
}

func TestALeadIsStillTold(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		if k.IsGrok() {
			t.Skip("its first message is a turn of its session, which comes back")
		}
		standInOnPath(t, k.Program)
		c := handedOn(t, k)
		if k.IsClaudeCode() {
			c.name = "boss"
		} else {
			makePosition(t, c.deskEnv, c.name, "lead")
		}
		c.asks(t)
		closeStep(c.m, pressCmd(c.m, "y"))
		c.finish()
		if k.IsOpenCode() {
			c.openCodeDB(t)
		}
		if got := c.comesBack(t); strings.Count(got.text, "You were closed by Arbor. Read your brief (") != 1 {
			t.Errorf("told %q; notice %q", got.text, c.m.notice)
		}
	})
}

const beganOpenCode = `
import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
db.execute("UPDATE session_message SET session_id = ? WHERE session_id = 'ses_mine'", (sys.argv[2],))
db.commit()
`

func TestAnOpenCodeSessionThatBeganIsNotToldAgain(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	k := programs.ByID(programs.IDOpenCode)
	standInOnPath(t, k.Program)
	c := handedOn(t, k)
	c.asks(t)
	c.goesThrough(t)
	db := c.openCodeDB(t)
	for _, began := range []bool{false, true} {
		id := c.node(t).ResumeID
		if began {
			if out, err := exec.Command(python, "-I", "-c", beganOpenCode, db, id).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
		if got := c.comesBack(t); got.opts.Resume != id || strings.Contains(got.text, c.handed[0]) == began {
			t.Errorf("began %v: came back in %q (its session is %q), told %q", began, got.opts.Resume, id, got.text)
		}
	}
}

func TestAnOpenCodeSessionArborCannotReadIsNotToldAgain(t *testing.T) {
	for _, what := range []string{"no database", "a broken one"} {
		k := programs.ByID(programs.IDOpenCode)
		standInOnPath(t, k.Program)
		c := handedOn(t, k)
		c.asks(t)
		c.goesThrough(t)
		if what != "no database" {
			if err := os.Truncate(c.openCodeDB(t), 5000); err != nil {
				t.Fatal(err)
			}
		}
		if got := c.comesBack(t); got.opts.Resume != c.node(t).ResumeID || strings.Contains(got.text, "You were closed") {
			t.Errorf("%s: told %q", what, got.text)
		}
	}
}
