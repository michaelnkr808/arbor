package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type shownSwitch struct {
	id, conv, bin   string
	lists           string
	had, now        string
	screen, picked  string
	want, unmatched string
	keeps           func(t *testing.T, home, wt string)
}

func shownSwitches(t *testing.T) []shownSwitch {
	grok := gkScreen(t, "turn-finished")
	write := func(t *testing.T, path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return []shownSwitch{
		{programs.IDGrok, gkOldID, "grok", "Available models:\\n  * grok-4.7 (default)\\n  - grok-9.9\\n  - grok-5\\n", "grok-4.7", "grok-5",
			grok, strings.ReplaceAll(grok, "Grok 4.7", "Grok 9.9"), "grok-9.9", strings.ReplaceAll(grok, "Grok 4.7", "Grok 8.8"),
			func(*testing.T, string, string) {}},
		{programs.IDAntigravity, agyOldID, "agy", agyLines + "gemini-9-neon\\tGemini 9 Neon\\ngemini-9-neon-b\\tGemini 9 Neon\\ngemini-5\\tGemini 5\\n", "gemini-4-hydrogen-high", "gemini-5",
			agyIdle, strings.ReplaceAll(agyIdle, "Hydrogen · high", "Hydrogen · low"), "gemini-4-hydrogen-low", strings.ReplaceAll(agyIdle, "Gemini 4 Hydrogen · high", "Gemini 8 Argon · high"),
			func(t *testing.T, home, wt string) {
				agy := filepath.Join(home, ".gemini", "antigravity-cli")
				write(t, filepath.Join(agy, "cache", "last_conversations.json"), `{"`+wt+`": "`+agyOldID+`"}`)
				write(t, filepath.Join(agy, "conversations", agyOldID+".db"), "x")
			}},
		{programs.IDMuse, museOldID, "muse", "muse-large\\nmuse-small\\nmuse-next\\n", "muse-large", "muse-next",
			museIdle, strings.ReplaceAll(museIdle, "muse-large", "muse-small"), "muse-small", strings.ReplaceAll(museIdle, "muse-large", "Muse Other"),
			func(t *testing.T, home, wt string) {
				sdir := filepath.Join(home, ".local", "share", "muse", "sessions", "2026", "12", "17", museOldID)
				write(t, filepath.Join(sdir, "session.jsonl"), `{"payload":{"kind":"metadata","record":{"workspace_root":"`+wt+`"}}}`+"\n")
				write(t, filepath.Join(sdir, ".session.lock"), "")
			}},
	}
}

func startedAgainAfter(t *testing.T, c shownSwitch, from string, screens ...string) (model, notice string, n *tree.Node) {
	t.Helper()
	model, notice, n = comesBack(t, c, true, from, screens...)
	if from != tree.ModelOfIdentity || len(screens) < 2 {
		return model, notice, n
	}
	if afterCrash, _, r := comesBack(t, c, false, from, screens...); afterCrash != model || r.AgentModel != n.AgentModel || r.ModelFrom != n.ModelFrom {
		t.Errorf("paused it came back on %q from %q, after a restart of the machine on %q from %q", model, n.ModelFrom, afterCrash, r.ModelFrom)
	}
	return model, notice, n
}

func comesBack(t *testing.T, c shownSwitch, paused bool, from string, screens ...string) (model, notice string, n *tree.Node) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	if err := os.WriteFile(filepath.Join(bin, c.bin), []byte("#!/bin/sh\n[ \"$1\" = models ] || [ \"$2\" = --list-models ] || exit 3\nprintf '"+c.lists+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(agentsview.SetListModels(modellist.Fresh))
	k := programs.ByID(c.id)
	e := newDeskEnv(t)
	t.Setenv("HOME", e.m.userHome)
	canStart(e.m)
	name := "wt-lit"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	c.keeps(t, e.m.userHome, wt)
	for _, args := range [][]string{{"init", "-q", "-b", "arbor/" + name}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", wt}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	e.writeRole(t, "lit.md", "---\nname: Lit\nkind: agent\nbackend: "+k.ID+"\nmodel."+k.ID+": "+c.now+"\n---\nYou help.\n")
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID, Conv: c.conv,
		Model: c.had, ModelFrom: from, Role: "Lit",
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 73000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	line := name + "\t%1\t" + k.Process() + "\t" + wt + "\t1700000000\t/usr/bin/env " + k.Program
	if k.IsGrok() {
		line += " --session-id " + c.conv
	}
	e.setPanes(line, "%1 120x40 73000")
	for _, screen := range screens {
		setCapture(t, screen)
		e.listing()
		e.poll(t)
		e.poll(t)
	}
	n = agentNamed(e.m.tree, name)
	if n == nil || n.AgentRole != "Lit" || n.ModelFrom != from {
		t.Fatalf("the record: %+v", n)
	}
	n.ResumeID, n.Paused, n.StoppedByRestart = c.conv, paused, !paused
	e.setSessions()
	e.setPanes()
	e.listing()
	e.poll(t)
	e.m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return listedStart, nil
		}
		return "", nil
	}, nil)
	var started []tmuxdesk.StartOptions
	e.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		started = append(started, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 73005}, true, nil
	})
	selectAgent(t, e.m, "branch: "+name)
	runRestoreCmds(e.m, pressCmd(e.m, "w"))
	if len(started) == 0 {
		t.Logf("after w: %q", bottomLine(e.m))
		runRestoreCmds(e.m, pressCmd(e.m, "y"))
	}
	if len(started) != 1 {
		t.Fatalf("%d starts, notice %q", len(started), e.m.notice)
	}
	return started[0].Model, e.m.notice, n
}

func TestAModelSwitchedOnTheScreenIsKeptWhereTheProgramsListHasIt(t *testing.T) {
	for _, c := range shownSwitches(t) {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			for _, from := range []string{tree.ModelOfIdentity, tree.ModelPicked} {
				model, notice, n := startedAgainAfter(t, c, from, c.screen, c.picked)
				if model != c.want || n.AgentModel != c.want || n.ModelFrom != tree.ModelPicked || strings.Contains(notice, "was on") {
					t.Errorf("from %q: started on %q, recorded %q from %q, notice %q", from, model, n.AgentModel, n.ModelFrom, notice)
				}
			}
			had := c
			had.had = ""
			if model, _, n := startedAgainAfter(t, had, tree.ModelDefault, c.screen, c.picked); model != c.want || n.ModelFrom != tree.ModelPicked {
				t.Errorf("on its default: started on %q from %q", model, n.ModelFrom)
			}
		})
	}
}

func TestAShownModelTheListDoesNotSettleIsSaidOnTheStartAgain(t *testing.T) {
	for _, c := range shownSwitches(t) {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			model, notice, n := startedAgainAfter(t, c, tree.ModelOfIdentity, c.screen, c.unmatched)
			if model != c.now || n.ModelFrom != tree.ModelOfIdentity || !strings.Contains(notice, ", was on ") || !strings.Contains(notice, ", started on "+c.now) {
				t.Errorf("not on the list: started on %q from %q, notice %q", model, n.ModelFrom, notice)
			}
			model, notice, _ = startedAgainAfter(t, c, tree.ModelPicked, c.screen, c.unmatched)
			if model != c.had || !strings.Contains(notice, ", started on "+c.had) {
				t.Errorf("a picked one: started on %q, notice %q", model, notice)
			}
			if c.id == programs.IDAntigravity {
				two := strings.ReplaceAll(agyIdle, "Gemini 4 Hydrogen · high", "Gemini 9 Neon · high")
				if model, notice, _ := startedAgainAfter(t, c, tree.ModelOfIdentity, c.screen, two); model != c.now || !strings.Contains(notice, "was on Gemini 9 Neon (high), started on") {
					t.Errorf("two fit: started on %q, notice %q", model, notice)
				}
			}
		})
	}
}

func TestAnAgentNobodySwitchedComesBackWithoutAWordOfItsModel(t *testing.T) {
	for _, c := range shownSwitches(t) {
		t.Run(programs.ByID(c.id).Name, func(t *testing.T) {
			for _, screens := range [][]string{{c.screen}, {c.unmatched}, {c.screen, c.picked, c.screen}} {
				if model, notice, n := startedAgainAfter(t, c, tree.ModelOfIdentity, screens...); model != c.now || n.ModelFrom != tree.ModelOfIdentity || strings.Contains(notice, "was on") {
					t.Errorf("started on %q from %q, notice %q", model, n.ModelFrom, notice)
				}
			}
			if model, notice, _ := startedAgainAfter(t, c, "", c.screen, c.picked); model != c.had || strings.Contains(notice, "was on") {
				t.Errorf("no record of where it came from: started on %q, notice %q", model, notice)
			}
		})
	}
}
