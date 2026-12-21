package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheRemotePickerShowsTheFarSidesPermissionsAndWarning(t *testing.T) {
	g := newGuardScene(t, false)
	c := studioChoices()
	c.Programs[0].Perms = "Permissions: ask"
	c.Programs[0].PermsDetail = "skip = no prompts"
	c.Programs = append(c.Programs, machines.ActProgram{Word: "opencode", Name: "OpenCode", NoAsk: true,
		Perms: "Permissions: OpenCode does not ask before it edits files or runs commands", PermsDetail: "fixed",
		Warning: "OpenCode does not ask before it edits files or runs commands",
		Models:  []machines.ActLine{{Name: "default"}}, Efforts: map[string][]machines.ActLine{"": {{Name: "default"}}}})
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: c}, nil
	})
	g.pressOn(t, alphaRow, "c")
	if screen := ansi.Strip(g.m.View()); !strings.Contains(screen, "Permissions: ask  skip = no prompts (set on studio)") {
		t.Fatalf("Claude Code's line:\n%s", screen)
	}
	g.pressOn(t, alphaRow, "j", "enter", "enter")
	if g.m.remote.picker.prog().Word != "opencode" {
		t.Fatalf("on %q", g.m.remote.picker.prog().Word)
	}
	screen := ansi.Strip(g.m.View())
	for _, want := range []string{"Start OpenCode · default · new worktree · does not ask", "Permissions: OpenCode does not ask before it edits files or runs commands  fixed (set on studio)"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("%q is not drawn:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "Permissions: ask") {
		t.Fatalf("OpenCode is drawn as asking:\n%s", screen)
	}
}

func TestASecondEnterWhileTheStartIsAskedOpensNothing(t *testing.T) {
	g := newGuardScene(t, false)
	release := make(chan struct{})
	stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		if req.Act == machines.ActStart {
			<-release
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "started calm-fern", Start: studioChoices()}, nil
	})
	g.pressOn(t, alphaRow, "c")
	_, cmd := g.m.Update(keyOf("enter"))
	if !g.m.remote.busy || g.m.remote.open() {
		t.Fatalf("the start was not asked for: %q", g.m.notice)
	}
	_, side, _, _ := g.pressOn(t, alphaRow, "enter")
	close(release)
	drive(g.m, cmd, 1)
	if len(g.viewers.opened) != 0 || len(side) != 0 {
		t.Fatalf("the second Enter opened %v (swaps %q)", g.viewers.opened, side)
	}
}

func farChoices(t *testing.T, e *deskEnv, token string) *machines.ActStartChoices {
	t.Helper()
	home := e.m.ws.Home()
	if err := RequestRemoteStart(home, machines.ActRequest{Act: machines.ActChoices, ID: "head:" + e.b.ID}, token, time.Now()); err != nil {
		t.Fatal(err)
	}
	cmd := e.m.remoteStartLook(time.Now())
	if cmd == nil {
		t.Fatalf("nothing reads the lists (notice %q)", e.m.notice)
	}
	cmd()
	res, final, ok := RemoteStartAnswer(home, token)
	if !ok || !final || res.Start == nil {
		t.Fatalf("the choices: %+v", res)
	}
	DropRemoteStart(home, token)
	return res.Start
}

func programNamed(c *machines.ActStartChoices, name string) machines.ActProgram {
	i := slices.IndexFunc(c.Programs, func(p machines.ActProgram) bool { return p.Name == name })
	if i < 0 {
		return machines.ActProgram{}
	}
	return c.Programs[i]
}

func TestTheFarSideSendsEachProgramsOwnPermissionLine(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	c := farChoices(t, e, remoteStartToken(11))
	claude, oc := programNamed(c, "Claude Code"), programNamed(c, "OpenCode")
	if claude.NoAsk || claude.Perms != "Permissions: ask" || claude.Warning != "" {
		t.Fatalf("Claude Code: %+v", claude)
	}
	if oc.Name == "" || !oc.NoAsk || oc.Warning == "" || !strings.Contains(oc.Perms, oc.Warning) {
		t.Fatalf("OpenCode: %+v", oc)
	}
	if oc.Refusal != "" && (strings.Contains(oc.Refusal, "your PATH") || !strings.Contains(oc.Refusal, "that computer's PATH")) {
		t.Fatalf("OpenCode's refusal names this computer: %q", oc.Refusal)
	}
}

func TestARememberedModelOffTheListIsOfferedAndStarts(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	if err := e.m.ws.SavePickerMemory(workspace.PickerMemory{Program: programs.IDClaudeCode, Models: map[string]string{programs.IDClaudeCode: "claude-opus-4-5"}}); err != nil {
		t.Fatal(err)
	}
	claude := programNamed(farChoices(t, e, remoteStartToken(12)), "Claude Code")
	if claude.Model != "claude-opus-4-5" || !slices.ContainsFunc(claude.Models, func(l machines.ActLine) bool { return l.Value == "claude-opus-4-5" && !l.Other && !l.Dim }) {
		t.Fatalf("the remembered model is not offered: %+v", claude)
	}
	if _, ok := claude.Efforts["claude-opus-4-5"]; !ok {
		t.Fatalf("no levels for it: %+v", claude.Efforts)
	}
	home := e.m.ws.Home()
	token := remoteStartToken(13)
	if err := RequestRemoteStart(home, machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID, Program: claude.Word, Model: "claude-opus-4-5"}, token, time.Now()); err != nil {
		t.Fatal(err)
	}
	cmd := e.m.remoteStartLook(time.Now())
	if res, final, ok := RemoteStartAnswer(home, token); !ok || final {
		t.Fatalf("refused: %+v", res)
	}
	e.m.Update(only[agentsview.AgentStartedMsg](t, cmd))
	res, final, ok := RemoteStartAnswer(home, token)
	if !ok || !final || !res.Done {
		t.Fatalf("the answer: %+v", res)
	}
	calls := e.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 || !strings.Contains(strings.Join(calls[0], " "), "claude-opus-4-5") {
		t.Fatalf("new-session calls = %v", calls)
	}
}

func TestAFinishedRowThereSuggestsWhatTheLaptopCanDo(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	said := ""
	e.m.agents.RemoteStart("note:"+agentsview.RecentKey, "", "", "", func(_ bool, s string) { said = s })
	if !strings.Contains(said, "finished agent") || strings.Contains(said, "heading") {
		t.Fatalf("said %q", said)
	}
}
