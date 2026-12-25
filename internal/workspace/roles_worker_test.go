package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func putRole(t *testing.T, w *Workspace, file, text string) {
	t.Helper()
	if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.RolePath(file), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func roleNamed(t *testing.T, w *Workspace, name string) Role {
	t.Helper()
	roles, problems, err := w.LoadRoles()
	if err != nil || len(problems) > 0 {
		t.Fatalf("%v %v", problems, err)
	}
	r, ok := FindRole(roles, name)
	if !ok {
		t.Fatalf("no %s in %v", name, roles)
	}
	return r
}

const litWorker = "---\nname: Lit search\nkind: worker\nwhen: finding related papers\nbackend: any\n---\nFind papers and say why each matters.\n"

func TestAWorkerFileLoadsForAnyProgramOrOne(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "lit.md", litWorker)
	r := roleNamed(t, w, "lit search")
	if r.Kind != RoleWorker || r.When != "finding related papers" || r.Backend != "" || !r.CanDoKind() {
		t.Errorf("%+v", r)
	}
	if _, err := CheckWorkerOn(r, true, "", "", ""); err == nil || !strings.Contains(err.Error(), "say which program") {
		t.Errorf("no program was named and none may be guessed: %v", err)
	}
	for _, id := range RoleBackends() {
		if on, err := CheckWorkerOn(r, true, id, "", ""); err != nil || on != id {
			t.Errorf("%s: %q %v", id, on, err)
		}
		one, err := parseRole("x.md", "---\nkind: worker\nwhen: x\nbackend: "+id+"\n---\nDo it.\n")
		if err != nil {
			t.Errorf("a worker for %s: %v", id, err)
		}
		if on, err := CheckWorkerOn(one, true, "", "", ""); err != nil || on != id {
			t.Errorf("a worker for %s starts on %q %v", id, on, err)
		}
	}
}

func TestAWorkerFileThatCantBeUsedSaysWhy(t *testing.T) {
	for _, c := range []struct{ head, want string }{
		{"kind: worker\nbackend: any", "needs a when line"},
		{"kind: worker\nbackend: any\nwhen:", "needs a when line"},
		{"kind: worker\nbackend: any\nwhen: " + strings.Repeat("x", MaxWhen+1), "longer than"},
		{"kind: agent\nbackend: codex\nwhen: x", "only applies to kind: worker"},
		{"kind: worker\nwhen: x\nbackend: claudecode\npermission: auto", "takes no permission line"},
		{"kind: worker\nwhen: x\nbackend: claudecode\nextra_flags: --ide", "takes no extra_flags line"},
		{"kind: worker\nwhen: x\nbackend: claudecode\nskip_permissions: true", "only applies to kind: agent"},
		{"kind: worker\nwhen: x\nbackend: any\nmodel: opus", "for each program"},
		{"kind: worker\nwhen: x\nbackend: nobody", "is not one of"},
	} {
		if _, err := parseRole("x.md", "---\n"+c.head+"\n---\nbody\n"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.head, err, c.want)
		}
	}
}

func TestAWorkerIsAskedForOnEveryProgramWithItsOwnLines(t *testing.T) {
	for _, id := range RoleBackends() {
		w, p, now := requestHome(t)
		putRole(t, w, "lit.md", litWorker)
		r, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: "w1", Craft: "Lit search", Program: id, Task: "x"}, now)
		if err != nil || r.Program != id || r.Craft != "Lit search" {
			t.Errorf("%s: %+v %v", id, r, err)
		}
		if s := w.snapshotOf(r); !strings.HasPrefix(s.Facts, "on "+programs.ByID(id).Name+" · ") {
			t.Errorf("%s: facts %q", id, s.Facts)
		}
	}
}

func TestAnIdentityWithNoPromptFileIsRefusedWhenItIsAskedFor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	closed, there := filepath.Join(home, "closed.md"), filepath.Join(home, "there.md")
	for _, path := range []string{closed, there} {
		if err := os.WriteFile(path, []byte("Find papers.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{"~/gone.md": "its prompt file was not found", home: "its prompt file was not found", "~/there.md": ""}
	if _, err := os.ReadFile(closed); err != nil {
		cases[closed] = "its prompt file can't be read"
	}
	for _, id := range RoleBackends() {
		for path, why := range cases {
			w, p, now := requestHome(t)
			putRole(t, w, "lit.md", "---\nname: Lit search\nkind: worker\nwhen: x\nprompt_file: "+path+"\n---\nAnd say why.\n")
			putRole(t, w, "agent.md", "---\nname: Tidier\nkind: agent\nbackend: "+id+"\nprompt_file: "+path+"\n---\n")
			roles, _, _ := w.LoadRoles()
			lit, _ := FindRole(roles, "Lit search")
			if got := answersOf(w, roles, home).Broken(lit); got != why {
				t.Errorf("%s %s: the page says %q", id, path, got)
			}
			for n, craft := range []string{"Lit search", "Tidier"} {
				_, err := w.AskWorker(WorkerAsk{ProjectID: p.ID, Asker: "boss", Name: fmt.Sprintf("w%d", n), Craft: craft, Program: id, Task: "x"}, now)
				if (err == nil) != (why == "") || err != nil && !strings.Contains(err.Error(), craft+" can't be started now, "+why) {
					t.Errorf("%s %s, %s: %v", id, path, craft, err)
				}
			}
			if reqs, _, _ := w.ListRequests(); why != "" && len(reqs) != 0 {
				t.Errorf("%s %s: filed %+v", id, path, reqs)
			}
		}
	}
}

func TestASpecialistIsNeverAWorker(t *testing.T) {
	w, _, _ := requestHome(t)
	putRole(t, w, "lit.md", litWorker)
	if _, err := w.RequestCraft("Lit search"); err == nil || !strings.Contains(err.Error(), "arbor worker request") {
		t.Error(err)
	}
	if _, err := w.RequestWorkerRole("nobody"); err == nil || !strings.Contains(err.Error(), "Lit search") {
		t.Errorf("the refusal does not name the worker: %v", err)
	}
	if r, err := w.RequestWorkerRole("Literature"); err != nil || r.Kind != RoleAgent {
		t.Errorf("an agent identity still works for a worker: %+v %v", r, err)
	}
}

func answersOf(w *Workspace, roles []Role, home string) HelperAnswers {
	on := map[string]HelperAnswer{}
	for _, id := range RoleBackends() {
		a := HelperAnswer{Calls: map[string]string{}, Left: map[string]HelperLeft{}}
		use, left := w.HelperWorkers(id, home)
		for _, h := range use {
			a.Calls[h.File] = h.Name
		}
		for _, l := range left {
			a.Left[l.File] = l
		}
		on[id] = a
	}
	return NewHelperAnswers(roles, on)
}

func TestAWorkerThatWasNeverFinishedIsNotOffered(t *testing.T) {
	w := Open(t.TempDir())
	if err := w.CreateRole("new.md", "New one", RoleWorker); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RequestWorkerRole("New one"); err == nil || !strings.Contains(err.Error(), "say when to use") {
		t.Error(err)
	}
	if _, err := w.SetRoleField("new.md", WhenKey, "for papers"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RequestWorkerRole("New one"); err == nil || !strings.Contains(err.Error(), "edit the identity's prompt first") {
		t.Error(err)
	}
	roles, _, _ := w.LoadRoles()
	if use, _ := w.HelperWorkers(BackendClaudeCode, ""); len(use) != 0 || WorkerList(roles, answersOf(w, roles, "")) != "" {
		t.Errorf("offered: %v %q", use, WorkerList(roles, answersOf(w, roles, "")))
	}
}

func TestAKindChangeKeepsTheFileUsable(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "a.md", "---\nname: A\nkind: agent\nbackend: codex\n---\nDo it.\n")
	if note, err := w.SetRoleField("a.md", "kind", "worker"); err != nil || !strings.Contains(note, "when") {
		t.Fatalf("%q %v", note, err)
	}
	if r := roleNamed(t, w, "A"); r.Kind != RoleWorker || !r.WhenLeft() {
		t.Errorf("%+v", r)
	}
	if note, err := w.SetRoleField("a.md", "kind", "agent"); err != nil || !strings.Contains(note, "when line went") {
		t.Fatalf("%q %v", note, err)
	}
	if r := roleNamed(t, w, "A"); r.Kind != RoleAgent || r.When != "" {
		t.Errorf("%+v", r)
	}
}

func TestACopyOfAWorkerIsAWorker(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "lit.md", litWorker)
	if err := w.CreateRoleVariant("lit.md", "lit2.md", "Lit two"); err != nil {
		t.Fatal(err)
	}
	if r := roleNamed(t, w, "Lit two"); r.Kind != RoleWorker || r.When != "finding related papers" || r.Prompt == "" {
		t.Errorf("%+v", r)
	}
}

func TestAWorkerIsASubagentOnThePrograms(t *testing.T) {
	want := map[string]string{BackendClaudeCode: "arbor:lit-search", BackendCodex: "arbor-lit-search", BackendOpenCode: "arbor-lit-search", BackendMuse: "arbor-lit-search", BackendGrok: "", BackendAntigravity: ""}
	for _, id := range RoleBackends() {
		w := Open(t.TempDir())
		putRole(t, w, "lit.md", litWorker)
		putRole(t, w, "only.md", "---\nname: Only here\nkind: worker\nwhen: x\nbackend: "+id+"\n---\nDo it.\n")
		for _, other := range RoleBackends() {
			if other != id {
				putRole(t, w, "not-"+other+".md", "---\nname: Not here "+other+"\nkind: worker\nwhen: x\nbackend: "+other+"\n---\nDo it.\n")
			}
		}
		putRole(t, w, "agent.md", "---\nname: An agent\nkind: agent\nbackend: "+id+"\n---\nDo it.\n")
		use, left := w.HelperWorkers(id, "")
		if got, ok := want[id]; !ok || got != HelperCall(id, "Lit search") || (got == "") != (programs.ByID(id).Lacks(programs.WorkerHelpers) != "") {
			t.Errorf("%s calls it %q, want %q", id, HelperCall(id, "Lit search"), got)
		}
		if want[id] == "" {
			if len(use)+len(left) != 0 {
				t.Errorf("%s: %v %v", id, use, left)
			}
			continue
		}
		if len(use) != 2 || len(left) != 0 || use[0].Name != want[id] || use[0].When != "finding related papers" || use[0].Prompt != "Find papers and say why each matters." || use[1].Worker != "Only here" {
			t.Errorf("%s: %+v %v", id, use, left)
		}
	}
}

func TestAWorkersModelAndEffortGoToTheProgramThatTakesThem(t *testing.T) {
	r, err := parseRole("x.md", "---\nname: X\nkind: worker\nwhen: x\nbackend: opencode\nmodel: anthropic/claude\neffort: high\nmodel.codex: gpt-5\neffort.codex: low\n---\nDo it.\n")
	if err != nil {
		t.Fatal(err)
	}
	r = r.withOwnLines()
	if on := r.WorkerOn(BackendOpenCode); on.Model != "anthropic/claude" || on.Effort != "" || r.NotUsedLine(BackendOpenCode) != "effort high not used on OpenCode" {
		t.Errorf("%+v %q", on, r.NotUsedLine(BackendOpenCode))
	}
	if on := r.WorkerOn(BackendCodex); on.Model != "gpt-5" || on.Effort != "low" || r.NotUsedLine(BackendCodex) != "" {
		t.Errorf("%+v %q", on, r.NotUsedLine(BackendCodex))
	}
	if on := r.WorkerOn(BackendGrok); on.Model != "" || on.Effort != "" || r.NotUsedLine(BackendGrok) != "model anthropic/claude and effort high not used on Grok Build" {
		t.Errorf("%+v %q", on, r.NotUsedLine(BackendGrok))
	}
}

func TestAWorkerThatCantBeASubagentIsNamedWithTheReason(t *testing.T) {
	w := Open(t.TempDir())
	head := "\nkind: worker\nwhen: x\nbackend: any\n---\nDo it.\n"
	putRole(t, w, "a.md", "---\nname: Lit search"+head)
	putRole(t, w, "b.md", "---\nname: lit-search"+head)
	putRole(t, w, "c.md", "---\nname: 論文"+head)
	putRole(t, w, "d.md", "---\nname: Pass 2"+head)
	putRole(t, w, "e.md", "---\nname: Gone file\nprompt_file: /nowhere/x.md"+strings.Replace(head, "Do it.\n", "", 1))
	for id, n := range map[string]int{BackendClaudeCode: 2, BackendCodex: 2, BackendOpenCode: 2, BackendMuse: 1} {
		use, left := w.HelperWorkers(id, "")
		text := ""
		for _, l := range left {
			text += l.Worker + ": " + l.Why + "\n"
		}
		if len(use) != n || !strings.Contains(text, "is already Lit search's") || !strings.Contains(text, "needs a letter") || !strings.Contains(text, "prompt file was not found") {
			t.Errorf("%s: %v\n%s", id, use, text)
		}
		if strings.Contains(text, "has a digit") != (id == BackendMuse) {
			t.Errorf("%s: %s", id, text)
		}
	}
	roles, _, _ := w.LoadRoles()
	gaps := strings.Join(HelperGaps(answersOf(w, roles, ""), roles[1]), "\n")
	if !strings.Contains(gaps, "Grok Build or Antigravity") || !strings.Contains(gaps, "Not a subagent on Codex, OpenCode or Muse Code: its subagent name arbor-lit-search is already") {
		t.Error(gaps)
	}
}

func TestAWorkersPromptFileIsReadWithItsOwnLines(t *testing.T) {
	w, home := Open(t.TempDir()), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "p.md"), []byte("Base.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	putRole(t, w, "a.md", "---\nname: A\nkind: worker\nwhen: x\nprompt_file: ~/p.md\n---\nMore.\n")
	use, left := w.HelperWorkers(BackendCodex, home)
	if len(use) != 1 || len(left) != 0 || use[0].Prompt != "Base.\n\nMore." {
		t.Errorf("%+v %v", use, left)
	}
}

func TestTheTeamListNamesEachWorkerAndHowToCallIt(t *testing.T) {
	w := Open(t.TempDir())
	if WorkerList(nil, HelperAnswers{}) != "" {
		t.Error("a list with no worker")
	}
	putRole(t, w, "lit.md", litWorker)
	putRole(t, w, "one.md", "---\nname: Tests\nkind: worker\nwhen: running (arbor send boss): tests.\nbackend: grok\n---\nDo it.\n")
	roles, _, _ := w.LoadRoles()
	text := WorkerList(roles, answersOf(w, roles, ""))
	for _, want := range []string{
		"* Lit search, on any program (say which): finding related papers. As a subagent: arbor:lit-search on Claude Code, arbor-lit-search on Codex, OpenCode and Muse Code.\n",
		"* Tests, on Grok Build unless you name another: running (arbor send boss): tests.\n",
		"arbor worker request --identity", "arbor_request_worker",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Find papers and say why") {
		t.Error("the prompt is in the team list")
	}
	members := []TeamMember{{Name: "boss", Line: "leads"}}
	if got := ParseTeamEdit(RenderTeam("p", members)+"\n"+text, members); len(got) != 1 {
		t.Errorf("the list reads as agents: %v", got)
	}
}

func TestAWorkerWithNoPromptFileIsNotSaidToBeStartable(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "gone.md", "---\nname: Gone\nkind: worker\nwhen: x\nprompt_file: /nowhere/x.md\n---\n")
	roles, _, _ := w.LoadRoles()
	a := answersOf(w, roles, "")
	if calls := HelperCalls(a, roles[0]); calls != "" {
		t.Errorf("named as a subagent: %q", calls)
	}
	gaps, list := strings.Join(HelperGaps(a, roles[0]), "\n"), WorkerList(roles, a)
	for what, text := range map[string]string{"page": gaps, "team list": list} {
		if !strings.Contains(text, "its prompt file was not found") || strings.Contains(text, "As a subagent") || strings.Contains(text, "still works") {
			t.Errorf("%s: %s", what, text)
		}
	}
}

func TestTheReasonForAWholeProgramIsOnEveryWorkersPage(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "lit.md", litWorker)
	roles, _, _ := w.LoadRoles()
	for _, id := range RoleBackends() {
		if programs.ByID(id).Lacks(programs.WorkerHelpers) != "" {
			continue
		}
		a := answersOf(w, roles, "")
		a.On[id] = HelperAnswer{None: "it is turned off here"}
		if calls := HelperCalls(a, roles[0]); strings.Contains(calls, programs.ByID(id).Name) {
			t.Errorf("%s is still named: %s", id, calls)
		}
		if gaps := strings.Join(HelperGaps(a, roles[0]), "\n"); !strings.Contains(gaps, "Not a subagent on "+programs.ByID(id).Name+": it is turned off here.") {
			t.Errorf("%s: %s", id, gaps)
		}
	}
}

func TestAnAnswerForAnOlderFileIsNotShown(t *testing.T) {
	w := Open(t.TempDir())
	putRole(t, w, "lit.md", litWorker)
	roles, _, _ := w.LoadRoles()
	a := answersOf(w, roles, "")
	putRole(t, w, "lit.md", strings.Replace(litWorker, "Lit search", "Paper finder", 1))
	roles, _, _ = w.LoadRoles()
	if calls := HelperCalls(a, roles[0]); calls != "" {
		t.Errorf("an old answer: %q", calls)
	}
	if gaps := strings.Join(HelperGaps(a, roles[0]), "\n"); gaps != "Arbor is checking which programs get it as a subagent." {
		t.Error(gaps)
	}
}

func TestOnlyASavedWorkerAddsItsLineToThePrompts(t *testing.T) {
	const line = "The workers the owner saved"
	w, p, _ := requestHome(t)
	if err := w.AddSpecialist(p.ID, "lit"); err != nil {
		t.Fatal(err)
	}
	prompt := func(agent string) string {
		path, _, err := w.ComposeBriefPrompt(p.ID, agent, "")
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	before := map[string]string{}
	for _, agent := range []string{"boss", "lit", "plain"} {
		before[agent] = prompt(agent)
		if strings.Contains(before[agent], line) {
			t.Errorf("%s is told of workers with none saved:\n%s", agent, before[agent])
		}
	}
	putRole(t, w, "lit.md", litWorker)
	for agent, was := range before {
		got := prompt(agent)
		if strings.Contains(got, line) != (agent != "plain") {
			t.Errorf("%s with one saved:\n%s", agent, got)
		}
		if agent == "plain" && got != was {
			t.Errorf("a plain agent's prompt changed:\n%s", got)
		}
	}
	if err := os.Remove(w.RolePath("lit.md")); err != nil {
		t.Fatal(err)
	}
	for agent, was := range before {
		if got := prompt(agent); got != was {
			t.Errorf("%s with none again:\n%s\nwant\n%s", agent, got, was)
		}
	}
}
