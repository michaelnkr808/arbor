package workspace

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAWorkerCanBeAskedForOnEveryProgram(t *testing.T) {
	for _, program := range RoleBackends() {
		t.Run(program, func(t *testing.T) {
			w, p, now := requestHome(t)
			r, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w-" + program, Program: program, Task: "fix the flaky test"}, now)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if r.Kind != RequestWorker || r.Program != program || r.Lead != "boss" || r.Task != "fix the flaky test" || !r.StartsAgent() || r.StartsSpecialist() {
				t.Errorf("request %+v", r)
			}
			s := w.snapshotOf(r)
			if !strings.HasPrefix(s.Facts, "on "+programs.ByID(program).Name+" · ") || !strings.HasSuffix(s.Facts, "in a worktree of its own") {
				t.Errorf("facts %q", s.Facts)
			}
		})
	}
}

func TestAWorkerNeedsAProgramWhenItHasNoIdentity(t *testing.T) {
	w, p, now := requestHome(t)
	_, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Task: "x"}, now)
	if err == nil || !strings.Contains(err.Error(), "--program") {
		t.Errorf("no program: %v", err)
	}
	r, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w2", Craft: "literature", Task: "x"}, now)
	if err != nil || r.Program != BackendClaudeCode || r.Craft != "Literature" {
		t.Errorf("the identity's program: %+v %v", r, err)
	}
}

func TestAWorkersModelOfAnotherProgramsFamilyIsRefused(t *testing.T) {
	w, p, now := requestHome(t)
	cases := []struct{ program, model string }{
		{BackendCodex, "opus"},
		{BackendClaudeCode, "gpt-5.5"},
	}
	for _, c := range cases {
		_, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w-" + c.program, Program: c.program, Model: c.model, Task: "x"}, now)
		if err == nil || !strings.Contains(err.Error(), "model "+c.model+" on "+programs.ByID(c.program).Name) {
			t.Errorf("%s on %s: %v", c.model, c.program, err)
		}
	}
	if _, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w3", Program: BackendClaudeCode, Effort: "enormous", Task: "x"}, now); err == nil || !strings.Contains(err.Error(), "no effort") {
		t.Errorf("an effort Claude Code does not have: %v", err)
	}
}

func TestOnlyTheLeadOrASpecialistAsksForAWorker(t *testing.T) {
	w, p, now := requestHome(t)
	if _, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "someone", Name: "w1", Program: BackendCodex, Task: "x"}, now); err != ErrNotWorkerParent {
		t.Errorf("a plain agent: %v", err)
	}
	if err := w.AddSpecialist(p.ID, "lit"); err != nil {
		t.Fatal(err)
	}
	r, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "lit", Name: "w1", Program: BackendCodex, Task: "x"}, now)
	if err != nil || r.Lead != "lit" {
		t.Fatalf("a specialist: %+v %v", r, err)
	}
	if _, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Program: BackendCodex, Task: "y"}, now); err == nil || !strings.Contains(err.Error(), "taken") {
		t.Errorf("a name an open worker request holds: %v", err)
	}
	res, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll)
	if err != nil || res.Attempt == "" {
		t.Fatalf("approve: %+v %v", res, err)
	}
	if err := w.FinishApprove(r.ID, res.Attempt, "w1", now); err != nil {
		t.Fatal(err)
	}
	if err := w.AddWorker(p.ID, "w1", "lit"); err != nil {
		t.Fatal(err)
	}
	p, _, _ = w.ProjectByID(p.ID)
	if parent, ok := p.WorkerParent("w1"); !ok || parent != "lit" {
		t.Errorf("parent %q %v", parent, ok)
	}
}

func TestAWorkerRequestIsRefusedOnceItsAskerLosesItsPosition(t *testing.T) {
	w, p, now := requestHome(t)
	r, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Program: BackendMuse, Task: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "newboss"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll); err == nil || !strings.Contains(err.Error(), "no longer the lead or a specialist") {
		t.Errorf("approve: %v", err)
	}
}

func TestWorkersStartAloneOnlyWithTheSettingAndNeverOnOpenCode(t *testing.T) {
	for _, program := range RoleBackends() {
		if WorkersStartAlone(false, program) {
			t.Errorf("%s starts alone with the setting off", program)
		}
		want := !programs.ByID(program).IsOpenCode()
		if got := WorkersStartAlone(true, program); got != want {
			t.Errorf("%s with the setting on: %v, want %v", program, got, want)
		}
	}
}

func TestAWorkersPromptHoldsItsIdentityAndItsTaskAndItsLinesNameItsParent(t *testing.T) {
	w, p, _ := requestHome(t)
	path, err := w.WriteWorkerPrompt(p.ID, "w1", "You read papers.\n", "boss", "summarise the related work")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "You read papers.\n\nYour task, from boss:\n\nsummarise the related work\n" {
		t.Errorf("prompt %q", got)
	}
	if w.OriginalPrompt(path) != path {
		t.Errorf("the worker's prompt traces back to %q", w.OriginalPrompt(path))
	}
	composed, changed, err := w.ComposeAgentPromptWith(p.ID, "w1", path, false, Positions{WorkerOf: "boss"})
	if err != nil || !changed {
		t.Fatalf("compose: %v %v", changed, err)
	}
	text, _ := os.ReadFile(composed)
	for _, want := range []string{"summarise the related work", "You are a worker in", "report to boss", " send boss ", w.TeamPath(p.ID)} {
		if !strings.Contains(string(text), want) {
			t.Errorf("composed prompt lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "You are this project's lead") {
		t.Errorf("a worker got the lead's lines:\n%s", text)
	}
}

func TestWorkerLinksFollowARenameOfTheWorkerOrItsParent(t *testing.T) {
	w, p, _ := requestHome(t)
	if err := w.AddWorker(p.ID, "w1", "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddWorker(p.ID, "w1-2", "old-boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.CarryPositions(p.ID, "boss", "boss-2"); err != nil {
		t.Fatal(err)
	}
	got, _, _ := w.ProjectByID(p.ID)
	if parent, ok := got.WorkerParent("w1"); !ok || parent != "boss-2" || got.Lead != "boss-2" {
		t.Errorf("after the parent's rename: parent %q %v, lead %q", parent, ok, got.Lead)
	}
	if err := w.CarryPositions(p.ID, "w1", "w1-2"); err != nil {
		t.Fatal(err)
	}
	got, _, _ = w.ProjectByID(p.ID)
	if parent, ok := got.WorkerParent("w1-2"); !ok || parent != "boss-2" {
		t.Errorf("after the worker's rename: parent %q %v", parent, ok)
	}
	if _, ok := got.WorkerParent("w1"); ok || len(got.Workers) != 1 {
		t.Errorf("the old name or a stale link stayed: %+v", got.Workers)
	}
}

func TestForgottenWorkerLinksLeaveTheOthers(t *testing.T) {
	w, p, _ := requestHome(t)
	for _, name := range []string{"w1", "w2"} {
		if err := w.AddWorker(p.ID, name, "boss"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.ForgetWorkerLinks(func(_ Project, l WorkerLink) bool { return l.Name == "w1" }); err != nil {
		t.Fatal(err)
	}
	got, _, _ := w.ProjectByID(p.ID)
	if _, ok := got.WorkerParent("w1"); ok {
		t.Errorf("w1 is still a worker: %+v", got.Workers)
	}
	if parent, ok := got.WorkerParent("w2"); !ok || parent != "boss" {
		t.Errorf("w2 lost its parent: %+v", got.Workers)
	}
}

func TestAWorkerTaskIsCountedInCharacters(t *testing.T) {
	w, p, now := requestHome(t)
	if _, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Program: BackendCodex, Task: strings.Repeat("é", MaxWorkerTask)}, now); err != nil {
		t.Errorf("a task of %d two-byte characters was refused: %v", MaxWorkerTask, err)
	}
	if _, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w2", Program: BackendCodex, Task: strings.Repeat("é", MaxWorkerTask+1)}, now); err == nil {
		t.Error("a task over the limit was taken")
	}
}

func TestOnlyAProvenWorkerRequestStartsByItself(t *testing.T) {
	w, p, now := requestHome(t)
	plain, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Program: BackendGrok, Task: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	proven, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w2", Program: BackendGrok, Task: "x", Proven: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	oc, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w3", Program: BackendOpenCode, Task: "x", Proven: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	if WorkerAutoStarts(true, plain) || !WorkerAutoStarts(true, proven) || WorkerAutoStarts(false, proven) || WorkerAutoStarts(true, oc) {
		t.Errorf("auto: unproven %v, proven %v, proven with the setting off %v, opencode %v", WorkerAutoStarts(true, plain), WorkerAutoStarts(true, proven), WorkerAutoStarts(false, proven), WorkerAutoStarts(true, oc))
	}
	empty := proven
	empty.Program = ""
	if WorkerAutoStarts(true, empty) {
		t.Error("a request with no program starts by itself")
	}
	flipped := plain
	flipped.Proven = true
	if w.snapshotOf(plain).Hash == w.snapshotOf(flipped).Hash {
		t.Error("a request that turns proven keeps its hash, so a y given to the unproven one would start it")
	}
}
