package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const flakyWorker = "---\nname: Flaky tests\nkind: worker\nwhen: a test that fails now and then\nmodel.codex: gpt-5\n---\nFind the cause first.\n"

func saveWorker(t *testing.T, ws *workspace.Workspace, text string) {
	t.Helper()
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("flaky.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAWorkerIdentityStartsOnEveryProgram(t *testing.T) {
	for _, program := range workspace.RoleBackends() {
		t.Run(program, func(t *testing.T) {
			r, _ := workerRig(t)
			saveWorker(t, r.h.ws, flakyWorker)
			s := approvedWorker(t, r, program, "")
			s.Craft = "Flaky tests"
			cmd, why := r.s.StartWorker(s)
			if cmd == nil || why != "" {
				t.Fatalf("why %q", why)
			}
			msg, _ := cmd().(AgentStartedMsg)
			if msg.Err != nil || len(r.opts) != 1 {
				t.Fatalf("%v %+v", msg.Err, r.opts)
			}
			o := r.opts[0]
			if ran := programs.ByProgram(o.Program).ID; ran != program && !(o.Program == "" && program == workspace.BackendClaudeCode) {
				t.Errorf("ran %q", o.Program)
			}
		})
	}
}

func lookedAtWorkers(t *testing.T, r *teamRig) {
	t.Helper()
	r.s.team.workersLooking, r.s.team.workersAt = false, time.Time{}
	cmd := r.s.lookAtWorkers()
	if cmd == nil {
		return
	}
	msg, ok := cmd().(workersLookedMsg)
	if !ok {
		t.Fatal("no answer")
	}
	r.s.Update(msg)
}

func standInPrograms(t *testing.T, r *teamRig) {
	t.Helper()
	forWas, dirWas := tmuxdesk.HelpersFor, tmuxdesk.HelpersDir
	tmuxdesk.ResetHelperNotes()
	t.Cleanup(func() {
		tmuxdesk.HelpersFor, tmuxdesk.HelpersDir = forWas, dirWas
		tmuxdesk.ResetHelperNotes()
	})
	tmuxdesk.HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		return r.h.ws.HelperWorkers(program, "")
	}
	tmuxdesk.HelpersDir = filepath.Join(r.h.ws.Home(), "helpers")
	bin, home := t.TempDir(), t.TempDir()
	for _, id := range workspace.RoleBackends() {
		if err := os.WriteFile(filepath.Join(bin, programs.ByID(id).Program), []byte("#!/bin/sh\necho '  --plugin-dir <path>  Load a plugin'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	d := tmuxdesk.New()
	d.TmuxBin, d.OpenCodeConfigDir = filepath.Join(bin, "gone"), filepath.Join(home, "opencode")
	r.s.desk = d
}

func TestTheTeamFileNamesNoSubagentForAWorkerThatCantStart(t *testing.T) {
	r := newTeamRig(t)
	standInPrograms(t, r)
	saveWorker(t, r.h.ws, "---\nname: Flaky tests\nkind: worker\nwhen: x\nprompt_file: /nowhere/x.md\n---\n")
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	lookedAtWorkers(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if text := r.file(t, r.alpha); !strings.Contains(text, "* Flaky tests: can't be started now, its prompt file was not found.") || strings.Contains(text, "flaky-tests") {
		t.Errorf("%s", text)
	}
	if a := r.s.HelperAnswers(); len(a.On) != len(workspace.RoleBackends()) {
		t.Errorf("the page's answers: %+v", a)
	}
}

func TestTheTeamFileListsTheWorkersAndFollowsThem(t *testing.T) {
	r := newTeamRig(t)
	standInPrograms(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if text := r.file(t, r.alpha); strings.Contains(text, "Workers you can ask for") {
		t.Errorf("a list with no worker:\n%s", text)
	}
	saveWorker(t, r.h.ws, flakyWorker)
	lookedAtWorkers(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	text := r.file(t, r.alpha)
	for _, want := range []string{"* Flaky tests, on any program (say which): a test that fails now and then.", "arbor:flaky-tests on Claude Code", "arbor-flaky-tests on Codex, OpenCode and Muse Code"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if len(memberLines(text)) != 1 || strings.Contains(text, "Find the cause first.") {
		t.Errorf("the worker reads as an agent, or its prompt shows:\n%s", text)
	}
	if err := os.Remove(r.h.ws.RolePath("flaky.md")); err != nil {
		t.Fatal(err)
	}
	lookedAtWorkers(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if text := r.file(t, r.alpha); strings.Contains(text, "Flaky tests") {
		t.Errorf("a deleted worker is still listed:\n%s", text)
	}
}

func TestTheTeamFileKeepsItsWorkersAcrossAStartOfArbor(t *testing.T) {
	const named, plain = "As a subagent: arbor:flaky-tests", "* Flaky tests, on any program (say which): a test that fails now and then."
	r := newTeamRig(t)
	standInPrograms(t, r)
	saveWorker(t, r.h.ws, flakyWorker)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if text := r.file(t, r.alpha); !strings.Contains(text, plain) || strings.Contains(text, "As a subagent") {
		t.Errorf("a new file before the first look:\n%s", text)
	}
	lookedAtWorkers(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	before := r.file(t, r.alpha)
	if !strings.Contains(before, named) {
		t.Fatalf("no list:\n%s", before)
	}
	r.s.team = teamState{}
	r.poll(t, nil, session("plan", claudecode.StateIdle), session("second", claudecode.StateIdle))
	if text := r.file(t, r.alpha); text != before {
		t.Errorf("rewritten before the first look:\n%s", text)
	}
	lookedAtWorkers(t, r)
	r.poll(t, nil, session("plan", claudecode.StateIdle), session("second", claudecode.StateIdle))
	if text := r.file(t, r.alpha); !strings.Contains(text, named) || len(memberLines(text)) != 2 {
		t.Errorf("after the look:\n%s", text)
	}
	if err := os.Remove(r.h.ws.RolePath("flaky.md")); err != nil {
		t.Fatal(err)
	}
	r.s.team = teamState{}
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if text := r.file(t, r.alpha); strings.Contains(text, "Flaky tests") {
		t.Errorf("a worker deleted while Arbor was away is kept:\n%s", text)
	}
}

func TestARestartKeepsTheOwnersPluginFolderAndNotArbors(t *testing.T) {
	was := tmuxdesk.HelpersDir
	tmuxdesk.HelpersDir = "/home/arbor/helpers"
	t.Cleanup(func() { tmuxdesk.HelpersDir = was })
	argv := []string{"claude", "--plugin-dir", "/home/arbor/helpers/0123456789abcdef", "--plugin-dir", "/mine", "--model", "opus"}
	for _, through := range []bool{false, true} {
		l, why := parseLaunch(argv, through)
		if why != "" || l.Model != "opus" || !slices.Equal(l.Flags, []string{"--plugin-dir", "/mine"}) || len(l.Lost) != 0 {
			t.Errorf("%v: %+v %q", through, l, why)
		}
	}
}

func TestAWorkerThatCantBeHandedOverIsSaidInTheNotice(t *testing.T) {
	r := newTeamRig(t)
	saveWorker(t, r.h.ws, strings.Replace(flakyWorker, "Flaky tests", "Pass 2", 1))
	forWas, dirWas := tmuxdesk.HelpersFor, tmuxdesk.HelpersDir
	tmuxdesk.ResetHelperNotes()
	t.Cleanup(func() {
		tmuxdesk.HelpersFor, tmuxdesk.HelpersDir = forWas, dirWas
		tmuxdesk.ResetHelperNotes()
	})
	tmuxdesk.HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		return r.h.ws.HelperWorkers(program, "")
	}
	tmuxdesk.HelpersDir = filepath.Join(r.h.ws.Home(), "helpers")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "muse"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	d := tmuxdesk.New()
	d.TmuxBin = filepath.Join(bin, "gone")
	if _, err := d.Start(t.Context(), tmuxdesk.StartOptions{Program: programs.ByID("muse").Program, Name: "x", Dir: t.TempDir()}); err == nil {
		t.Fatal("it started with no tmux")
	}
	r.poll(t, nil, session("plan", claudecode.StateIdle))
	if n := r.h.Notice(); !strings.Contains(n, "Muse Code has no subagent for the worker Pass 2") || !strings.Contains(n, "has a digit") {
		t.Errorf("notice %q", n)
	}
}

func TestAReasonIsSaidOnceInOneNotice(t *testing.T) {
	r := newTeamRig(t)
	standInPrograms(t, r)
	saveWorker(t, r.h.ws, strings.Replace(flakyWorker, "Flaky tests", "Pass 2", 1))
	start := func(id string) {
		_, _ = r.s.desk.Start(t.Context(), tmuxdesk.StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
		r.poll(t, nil, session("plan", claudecode.StateIdle))
	}
	r.h.SetNotice("")
	for range 4 {
		start("muse")
	}
	if n := r.h.Notice(); strings.Count(n, "has no subagent for the worker Pass 2") != 1 {
		t.Errorf("notice %q", n)
	}
	r.h.SetNotice("Started x")
	start("muse")
	if n := r.h.Notice(); !strings.HasPrefix(n, "Started x; Muse Code has no subagent for the worker Pass 2") {
		t.Errorf("a later start says nothing: %q", n)
	}
}

func TestSeveralReasonsInOneStartAreCounted(t *testing.T) {
	r := newTeamRig(t)
	standInPrograms(t, r)
	saveWorker(t, r.h.ws, strings.Replace(flakyWorker, "Flaky tests", "Pass 1", 1))
	for _, n := range []string{"2", "3", "4", "5"} {
		if err := os.WriteFile(r.h.ws.RolePath("pass"+n+".md"), []byte(strings.Replace(flakyWorker, "Flaky tests", "Pass "+n, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start := func() string {
		_, _ = r.s.desk.Start(t.Context(), tmuxdesk.StartOptions{Program: programs.ByID("muse").Program, Name: "x", Dir: t.TempDir()})
		r.poll(t, nil, session("plan", claudecode.StateIdle))
		return r.h.Notice()
	}
	r.h.SetNotice("Started x")
	first := start()
	if !strings.HasPrefix(first, "Started x; Muse Code has no subagent for the worker Pass ") || !strings.HasSuffix(first, "; 4 more in the daily log") || strings.Count(first, "no subagent for") != 1 {
		t.Errorf("notice %q", first)
	}
	logged := strings.Join(r.h.logs, "\n")
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		if !strings.Contains(logged, "for the worker Pass "+n+":") {
			t.Errorf("the daily log lacks Pass %s:\n%s", n, logged)
		}
	}
	if again := start(); again != first {
		t.Errorf("a second start with the notice still up: %q", again)
	}
}

func TestTheCountOfReasonsFollowsTheNotice(t *testing.T) {
	for _, c := range []struct {
		notice, first string
		more          int
		want          string
	}{
		{"", "A", 0, "A"},
		{"", "A", 1, "A; 1 more in the daily log"},
		{"Started x", "A", 2, "Started x; A; 2 more in the daily log"},
		{"Started x; A", "A", 0, "Started x; A"},
		{"Started x; A", "A", 3, "Started x; A; 3 more in the daily log"},
		{"A; 3 more in the daily log; Done", "A", 1, "A; 3 more in the daily log; Done"},
		{"A; 1 more in the daily log", "B", 2, "A; 1 more in the daily log; B; 2 more in the daily log"},
	} {
		if got := withReasons(c.notice, c.first, c.more); got != c.want {
			t.Errorf("%q + %q and %d: %q, want %q", c.notice, c.first, c.more, got, c.want)
		}
	}
}
