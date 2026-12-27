package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAnAgentAnotherWindowRemovedEndsItsTurnWithThatReason(t *testing.T) {
	const opened = "Another Arbor window changed that agent, so the pane about that agent closed"
	for _, c := range []struct {
		name   string
		remove func(m *Model, gone map[string]bool)
		why    func(m *Model) string
	}{
		{"the open project", func(m *Model, gone map[string]bool) { m.afterReload(gone, nil, "", nil) }, func(*Model) string { return opened }},
		{"another project's store", func(m *Model, gone map[string]bool) { m.forgetGone(m.keyStore(), gone) }, func(m *Model) string {
			return "Another Arbor window changed an agent of " + m.project.Name + ", so the pane about that agent closed"
		}},
	} {
		for _, resume := range []bool{true, false} {
			name := c.name + ", a pause"
			if resume {
				name = c.name + ", a bring back"
			}
			t.Run(name, func(t *testing.T) {
				rig := realPause
				if resume {
					rig = realRun
				}
				p := rig(t)
				p.onHeading()
				pressCmd(p.m, "y")
				b := p.m.pauseAll
				if b == nil || b.cur == nil || !p.m.tv.AgentFoldOpen() {
					t.Fatalf("no pane is open: %q", p.m.notice)
				}
				it := b.cur
				delete(p.m.tree.State().Nodes, it.node)
				c.remove(p.m, map[string]bool{it.node: true})
				p.m.notice = "Settings saved"
				p.m.pauseAllNext()
				if want := c.why(p.m); !it.done || it.paused || it.why != want {
					t.Errorf("done %v paused %v why %q, want %q", it.done, it.paused, it.why, want)
				}
			})
		}
	}
}

func TestARealRunSaysWhoStartedFresh(t *testing.T) {
	p := realRun(t)
	if err := os.Remove(filepath.Join(filepath.Dir(p.transcript), "sess-solo.jsonl")); err != nil {
		t.Fatal(err)
	}
	p.onHeading()
	pauseFlow(p.m, pressCmd(p.m, "y"))
	endRun(t, p, func() {})
	if log := closeLogText(p.m); !strings.Contains(log, "solo started fresh: its saved conversation is gone") || strings.Contains(log, "boss started fresh") {
		t.Errorf("notice %q\n%s", p.m.notice, log)
	}
}

func bossStartsAsProcess(t *testing.T, p *pauseEnv, pid int) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \"$*\" in *new-session*' -s boss '*) printf '%%61\\t" + strconv.Itoa(pid) + "\\n'; esac\nexec '" + p.desk.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p.desk.TmuxBin = bin
}

func processAnswersOnce(t *testing.T, pid int) {
	t.Helper()
	was, asked := agentops.ProcessGone, false
	agentops.ProcessGone = func(int) bool { return false }
	agentsview.SetStandInPS(func(p int) (string, error) {
		if p == pid && !asked {
			asked = true
			return listedStart, nil
		}
		return psStandIn(p)
	})
	t.Cleanup(func() {
		agentops.ProcessGone = was
		agentsview.SetStandInPS(psStandIn)
	})
}

func TestARealRunSaysWhoItCantTellYet(t *testing.T) {
	for _, pane := range []bool{true, false} {
		p := realRun(t)
		bossStartsAsProcess(t, p, 61001)
		processAnswersOnce(t, 61001)
		if !pane {
			for _, name := range []string{"boss", "spec", "solo"} {
				n := p.node(name)
				n.Process.TmuxPane, n.WorktreePath = "", ""
			}
		}
		p.onHeading()
		cmd := pressCmd(p.m, "y")
		if b := p.m.pauseAll; b == nil || b.cur == nil || b.cur.folded != pane {
			t.Fatalf("pane %v: not under way so: %q", pane, p.m.notice)
		}
		pauseFlow(p.m, cmd)
		endRun(t, p, func() {})
		if log := closeLogText(p.m); !strings.Contains(log, "boss: Arbor can't tell yet whether it kept running") {
			t.Errorf("pane %v: notice %q\n%s", pane, p.m.notice, log)
		}
	}
}
