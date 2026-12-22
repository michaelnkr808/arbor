package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func askForWorker(t *testing.T, sc *keyScene, name, program string) workspace.Request {
	t.Helper()
	return askForWorkerProven(t, sc, name, program, true)
}

func askForWorkerProven(t *testing.T, sc *keyScene, name, program string, proven bool) workspace.Request {
	t.Helper()
	r, err := sc.m.ws.AskWorker(workspace.WorkerAsk{ProjectID: sc.a.ID, Asker: "boss", Name: name, Program: program, Task: "fix the flaky test", Proven: proven}, sc.m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func gitRepoAt(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestAWorkerRequestWaitsForTheOwnerWithTheSettingOff(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	r := askForWorker(t, sc, "w1", workspace.BackendClaudeCode)
	tabFeed(m)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(r.ID); got.State != workspace.RequestWaiting || got.Note != "" {
		t.Errorf("request %+v", got)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("it started without the owner: %v", calls)
	}
	if screen := oneScreenText(m); !strings.Contains(screen, "worker w1 on Claude Code, from boss's pane") {
		t.Errorf("the request's line is missing:\n%s", screen)
	}
}

func TestYStartsAWorkerInAWorktreeOfItsOwn(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	r := askForWorker(t, sc, "w1", workspace.BackendClaudeCode)
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v (notice %q)", calls, m.notice)
	}
	if args := strings.Join(calls[0], " "); strings.Contains(args, "-c "+sc.a.Path+" ") || !strings.Contains(args, "-s w1") {
		t.Errorf("tmux args:\n%s", args)
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if got.State != workspace.RequestStarted {
		t.Errorf("request %+v", got)
	}
	p, _, _ := m.ws.ProjectByID(sc.a.ID)
	if parent, ok := p.WorkerParent("w1"); !ok || parent != "boss" {
		t.Errorf("parent %q %v", parent, ok)
	}
}

func TestTheSettingStartsAWorkerAloneButNeverAnOpenCodeOne(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	m.keys.settings.LeadsStartWorkers = true
	oc := askForWorker(t, sc, "w0", workspace.BackendOpenCode)
	cc := askForWorker(t, sc, "w1", workspace.BackendClaudeCode)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(cc.ID); got.State != workspace.RequestStarted {
		t.Errorf("the Claude Code worker did not start alone: %+v (notice %q)", got, m.notice)
	}
	if got, _, _ := m.ws.ReadRequest(oc.ID); got.State != workspace.RequestWaiting || got.Note != "" {
		t.Errorf("the OpenCode worker was touched: %+v", got)
	}
	refreshRequests(m)
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 1 {
		t.Errorf("new-session calls = %v", calls)
	}
}

func TestAnUnprovenWorkerRequestWaitsForTheOwnerWithTheSettingOn(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	m.keys.settings.LeadsStartWorkers = true
	r := askForWorkerProven(t, sc, "w1", workspace.BackendGrok, false)
	refreshRequests(m)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(r.ID); got.State != workspace.RequestWaiting || got.Note != "" {
		t.Errorf("an unproven request was touched: %+v", got)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("new-session calls = %v", calls)
	}
}

func TestAWorkerStartedUnderTheSettingIsLoggedAsNoAnswerFromTheOwner(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	m.keys.settings.LeadsStartWorkers = true
	r := askForWorker(t, sc, "w1", workspace.BackendClaudeCode)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(r.ID); got.State != workspace.RequestStarted {
		t.Fatalf("not started: %+v (notice %q)", got, m.notice)
	}
	log := readDailyLog(t, m)
	if !strings.Contains(log, "Started a worker with no answer from the owner") || !strings.Contains(log, "the request "+r.ID) || strings.Contains(log, "Approved the request "+r.ID) {
		t.Errorf("log:\n%s", log)
	}
}

func readDailyLog(t *testing.T, m *Model) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(m.ws.Home(), "log", "*.md"))
	var out strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(data)
	}
	return out.String()
}
