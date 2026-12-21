package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
)

func studioChoices() *machines.ActStartChoices {
	return &machines.ActStartChoices{Project: "proj", Where: "new worktree", Opening: "", Programs: []machines.ActProgram{
		{Word: "", Name: "Claude Code", Model: "sonnet", Effort: "high",
			Models: []machines.ActLine{{Name: "sonnet", Value: "sonnet"}, {Name: "opus", Value: "opus"}, {Name: "default", Detail: "Claude Code's own"}, {Name: "other…", Other: true}},
			Efforts: map[string][]machines.ActLine{
				"sonnet": {{Name: "default"}, {Name: "high", Value: "high"}, {Name: "max", Value: "max"}},
				"opus":   {{Name: "default"}, {Name: "max", Value: "max"}},
				"":       {{Name: "default"}},
			}},
		{Word: "codex", Name: "Codex", Refusal: "Codex is not installed (not found on your PATH), so a Codex agent can't start"},
	}}
}

func TestCOnAnotherComputersProjectOpensItsOwnPickerAndStartsThere(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		if req.Act == machines.ActChoices {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "what can start in proj", Start: studioChoices()}, nil
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "started calm-fern in proj (a new worktree)"}, nil
	})
	tmux, side, _, _ := g.pressOn(t, alphaRow, "c")
	if g.m.remote.mode != remoteStart || touchesLocal(tmux, side) || len(tmux) != 0 || g.m.agents.PickerOpen() {
		t.Fatalf("c: mode %v, notice %q, tmux %q, local picker %v", g.m.remote.mode, g.m.notice, tmux, g.m.agents.PickerOpen())
	}
	calls := stub.sent()
	if len(calls) != 1 || calls[0].req.Act != machines.ActChoices || calls[0].req.ID != "claude:a" || calls[0].req.Pane != "%400" || calls[0].machine.Name != "studio" {
		t.Fatalf("the look: %+v", calls)
	}
	screen := ansi.Strip(g.m.View())
	for _, want := range []string{"Start an agent on studio in", "Start Claude Code · sonnet · high · new worktree", "Program: Claude Code", "Model: sonnet", "Effort: high", "Permissions: ask (set on studio)"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("%q is not drawn:\n%s", want, screen)
		}
	}
	g.pressOn(t, alphaRow, "j", "enter")
	if p := g.m.remote.picker; p.prog().Word != "codex" || !strings.Contains(ansi.Strip(g.m.View()), "Program: Codex · can't start") {
		t.Fatalf("Program did not move on: %+v", p)
	}
	g.pressOn(t, alphaRow, "k", "enter")
	if n := len(stub.sent()); n != 1 || !strings.Contains(g.m.remote.picker.note, "Codex is not installed") || g.m.remote.mode != remoteStart {
		t.Fatalf("a refused program was asked for: %d requests, note %q", n, g.m.remote.picker.note)
	}
	g.pressOn(t, alphaRow, "j", "enter")
	g.pressOn(t, alphaRow, "j", "enter")
	if p := g.m.remote.picker; p.prog().Word != "" || p.model != "opus" || p.effort != "" || !strings.Contains(p.note, "opus doesn't take high there") {
		t.Fatalf("model %q effort %q note %q", p.model, p.effort, p.note)
	}
	g.pressOn(t, alphaRow, "j", "enter")
	if p := g.m.remote.picker; p.model != "opus" || p.effort != "max" {
		t.Fatalf("after the effort: model %q effort %q", p.model, p.effort)
	}
	g.pressOn(t, alphaRow, "k", "enter")
	if p := g.m.remote.picker; p.model != "" || p.effort != "" {
		t.Fatalf("after the next model: model %q effort %q", p.model, p.effort)
	}
	g.pressOn(t, alphaRow, "enter")
	if p := g.m.remote.picker; p.model != "sonnet" {
		t.Fatalf("models wrap around: %q", p.model)
	}
	g.pressOn(t, alphaRow, "k", "k", "enter")
	calls = stub.sent()
	if len(calls) != 2 {
		t.Fatalf("%d requests", len(calls))
	}
	c := calls[1].req
	if c.Act != machines.ActStart || c.ID != "claude:a" || c.Pane != "%400" || c.Program != "" || c.Model != "sonnet" || c.Effort != "" {
		t.Fatalf("the start: %+v", c)
	}
	if g.m.remote.open() || g.m.notice != "On studio: started calm-fern in proj (a new worktree)" {
		t.Fatalf("after: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
}

func TestCOnAnotherComputersWorkerRowAsksForItsProject(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Said: "no Arbor is running there to start an agent (or it did not answer): open it first with Enter on that computer's heading in your list, then c again"}, nil
	})
	g.pressOn(t, "remote:studio:claude:z", "c")
	calls := stub.sent()
	if len(calls) != 1 || calls[0].req.ID != "claude:z" || calls[0].req.Pane != "%402" || calls[0].req.Act != machines.ActChoices {
		t.Fatalf("%+v", calls)
	}
	if g.m.remote.open() || !strings.HasPrefix(g.m.notice, "On studio: no Arbor is running there") {
		t.Fatalf("open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
}

func TestCOnTheMachinesOwnHeadingStaysRefused(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) { return machines.ActResult{}, nil })
	tmux, side, _, _ := g.pressOn(t, "head:machine:studio", "c")
	if g.m.notice != refusal || g.m.remote.open() || len(stub.sent()) != 0 || len(tmux) != 0 || touchesLocal(tmux, side) {
		t.Fatalf("notice %q, sent %d", g.m.notice, len(stub.sent()))
	}
}

func TestCOnAnOlderArborThereSaysUpdateIt(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Said: `could not read the request: "choices" is not an action`}, nil
	})
	g.pressOn(t, alphaRow, "c")
	if g.m.remote.open() || g.m.notice != "Update Arbor there: studio's Arbor can't start agents from here yet" {
		t.Fatalf("notice %q", g.m.notice)
	}
	g = newGuardScene(t, false)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{}, &machines.ActError{Phase: machines.VersionMismatch, Dest: "studio.local"}
	})
	g.pressOn(t, alphaRow, "c")
	if !strings.Contains(g.m.notice, "update Arbor there") {
		t.Fatalf("an Arbor with no --act: %q", g.m.notice)
	}
}

func TestWhatCanStartAfterTheCursorMovedOpensNothing(t *testing.T) {
	g := newGuardScene(t, false)
	release := make(chan struct{})
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		<-release
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: studioChoices()}, nil
	})
	g.m.agents.SetCursorKey(alphaRow)
	_, cmd := g.m.Update(keyOf("c"))
	g.m.agents.SetCursorKey("remote:studio:claude:z")
	close(release)
	drive(g.m, cmd, 2)
	if g.m.remote.open() || !strings.Contains(g.m.notice, "press c again") {
		t.Fatalf("open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
}

func TestAPastedEnterStartsNothingThere(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: studioChoices()}, nil
	})
	g.pressOn(t, alphaRow, "c")
	g.m.Update(tea.KeyMsg{Type: tea.KeyEnter, Paste: true})
	if len(stub.sent()) != 1 || g.m.remote.mode != remoteStart {
		t.Fatalf("a pasted Enter: %d requests, notice %q", len(stub.sent()), g.m.notice)
	}
	g.pressOn(t, alphaRow, "esc")
	if g.m.remote.open() || g.m.notice != "Nothing started" {
		t.Fatalf("Esc: %q", g.m.notice)
	}
}

func remoteStartToken(n int) string { return strings.Repeat("ab", 8) + strings.Repeat("0", n) }

func TestAStartFromAnotherComputerRunsThisDesksStart(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	m := e.m
	home := m.ws.Home()

	look := remoteStartToken(1)
	if err := RequestRemoteStart(home, machines.ActRequest{Act: machines.ActChoices, ID: "head:" + e.b.ID}, look, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !remoteStartWaiting(home) {
		t.Fatal("the request does not wake the look")
	}
	cmd := m.remoteStartLook(time.Now())
	if res, final, ok := RemoteStartAnswer(home, look); !ok || final || !res.Done {
		t.Fatalf("no first answer: %+v final %v ok %v", res, final, ok)
	}
	if cmd == nil {
		t.Fatal("nothing reads the lists")
	}
	cmd()
	res, final, ok := RemoteStartAnswer(home, look)
	if !ok || !final || !res.Done || res.Start == nil || res.Start.Project != e.b.Name {
		t.Fatalf("the choices: %+v final %v ok %v", res, final, ok)
	}
	claude := slices.IndexFunc(res.Start.Programs, func(p machines.ActProgram) bool { return p.Name == "Claude Code" })
	if claude < 0 || res.Start.Programs[claude].Refusal != "" || len(res.Start.Programs[claude].Models) == 0 {
		t.Fatalf("Claude Code: %+v", res.Start.Programs)
	}
	DropRemoteStart(home, look)

	start := remoteStartToken(2)
	p := res.Start.Programs[claude]
	if err := RequestRemoteStart(home, machines.ActRequest{Act: machines.ActStart, ID: "claude:b0000001", Program: p.Word, Model: p.Model}, start, time.Now()); err != nil {
		t.Fatal(err)
	}
	cmd = m.remoteStartLook(time.Now())
	if res, final, ok := RemoteStartAnswer(home, start); !ok || final || !res.Done {
		t.Fatalf("no first answer: %+v final %v ok %v (notice %q)", res, final, ok, m.notice)
	}
	started := only[agentsview.AgentStartedMsg](t, cmd)
	m.Update(started)
	res, final, ok = RemoteStartAnswer(home, start)
	if !ok || !final || !res.Done || !strings.HasPrefix(res.Said, "started ") || !strings.Contains(res.Said, " in "+e.b.Name) {
		t.Fatalf("the answer: %+v final %v ok %v (notice %q)", res, final, ok, m.notice)
	}
	calls := e.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 || !slices.Contains(calls[0], e.b.Path) {
		t.Fatalf("new-session calls = %v", calls)
	}
	if m.agents.PickerOpen() || m.agents.PromptOpen() {
		t.Fatal("something opened on this screen")
	}
	DropRemoteStart(home, start)
	if remoteStartWaiting(home) {
		t.Fatal("a request was left behind")
	}
}

func TestAStartFromAnotherComputerIsRefusedWithItsReason(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	m := e.m
	home := m.ws.Home()
	ask := func(token string, req machines.ActRequest, at time.Time) (machines.ActResult, bool) {
		t.Helper()
		if err := RequestRemoteStart(home, req, token, at); err != nil {
			t.Fatal(err)
		}
		if cmd := m.remoteStartLook(time.Now()); cmd != nil {
			t.Fatalf("a refused request ran something")
		}
		res, final, ok := RemoteStartAnswer(home, token)
		return res, ok && final
	}
	if res, ok := ask(remoteStartToken(3), machines.ActRequest{Act: machines.ActStart, ID: "claude:gone"}, time.Now()); !ok || res.Done || !strings.Contains(res.Said, "not on the list there") {
		t.Fatalf("a gone row: %+v", res)
	}
	if res, ok := ask(remoteStartToken(4), machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID, Program: "no-such"}, time.Now()); !ok || res.Done || !strings.Contains(res.Said, "not a program") {
		t.Fatalf("a program it does not know: %+v", res)
	}
	if res, ok := ask(remoteStartToken(7), machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID, Model: "no-such-model"}, time.Now()); !ok || res.Done || !strings.Contains(res.Said, "is not a model") {
		t.Fatalf("a model it does not offer: %+v", res)
	}
	if res, ok := ask(remoteStartToken(8), machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID, Effort: "ludicrous"}, time.Now()); !ok || res.Done || !strings.Contains(res.Said, "is not an effort level") {
		t.Fatalf("an effort it does not offer: %+v", res)
	}
	if res, ok := ask(remoteStartToken(5), machines.ActRequest{Act: machines.ActChoices, ID: "head:" + e.b.ID}, time.Now().Add(-time.Minute)); ok || res.Said != "" || remoteStartWaiting(home) {
		t.Fatalf("an old request was answered or kept: %+v", res)
	}
	press(m, ":")
	if res, ok := ask(remoteStartToken(6), machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID}, time.Now()); !ok || res.Done || !strings.Contains(res.Said, "in the middle of typing") {
		t.Fatalf("while someone types here: %+v", res)
	}
	if calls := e.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("new-session calls = %v", calls)
	}
}
