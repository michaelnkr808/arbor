package workspace

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const releasedStarterWorker = "---\nname: Worker\nkind: headless\nbackend: claudecode\nmodel: sonnet\n---\n" +
	"You are a worker. Do exactly the task you are given and keep to the files it names.\n\n" +
	"- Run the check the task names; it passing is what done means.\n" +
	"- If something you need is missing or the task is unclear, stop and say what you need instead of guessing or working around it.\n" +
	"- Never push to or merge into the main branch.\n" +
	"- Finish with a short report: what you changed, the check's result, and anything the lead should look at.\n"

func starterHome(t *testing.T) *Workspace {
	t.Helper()
	w := newWS(t)
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	return w
}

func workerNow(t *testing.T, w *Workspace) Role {
	t.Helper()
	roles, problems, err := w.LoadRoles()
	r, ok := AtWorkerFile(roles)
	if err != nil || !ok || len(problems) != 0 {
		t.Fatalf("%+v %v %v", roles, problems, err)
	}
	return r
}

func TestAnUntouchedOldStarterBecomesTheWorkerAndAnEditedOneStays(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "worker.md", releasedStarterWorker)
	writeRole(t, w, examplesFile, "fold.md\nlead.md\nreviewer.md\nworker.md\n")
	if wrote, err := w.WriteRoleExamples(""); err != nil || !wrote {
		t.Fatalf("%v %v", wrote, err)
	}
	if got := readFile(t, w.RolePath("worker.md")); got != exampleRoles["worker.md"] {
		t.Errorf("%s", got)
	}
	if r := workerNow(t, w); !r.IsOff() || r.Backend != "claudecode" || r.Model != "sonnet" || !strings.HasSuffix(releasedStarterWorker, r.Prompt+"\n") {
		t.Errorf("%+v", r)
	}
	kept, _ := os.ReadDir(w.BackupsDir())
	if len(kept) != 1 {
		t.Errorf("%d copies of the old file", len(kept))
	}
	if wrote, err := w.WriteRoleExamples(""); err != nil || wrote {
		t.Errorf("again: %v %v", wrote, err)
	}
	for what, text := range map[string]string{
		"a word more":   releasedStarterWorker + "Be quick.\n",
		"another model": strings.Replace(releasedStarterWorker, "sonnet", "opus", 1),
		"line endings":  strings.ReplaceAll(releasedStarterWorker, "\n", "\r\n"),
	} {
		w := newWS(t)
		writeRole(t, w, "worker.md", text)
		if _, err := w.WriteRoleExamples(""); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, w.RolePath("worker.md")); got != text {
			t.Errorf("%s was changed:\n%s", what, got)
		}
	}
}

func TestAnOldStarterBehindALinkOutsideTheHomeStays(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", leadText)
	outside := t.TempDir() + "/worker.md"
	if err := os.WriteFile(outside, []byte(releasedStarterWorker), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, w.RolePath("worker.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Errorf("a start complains: %v", err)
	}
	if got := readFile(t, outside); got != releasedStarterWorker {
		t.Errorf("%s", got)
	}
}

func TestTheStarterWorkerIsHandedToNoAgentAndALeadIsToldWhatItWasToldBefore(t *testing.T) {
	old := newWS(t)
	writeRole(t, old, "worker.md", releasedStarterWorker)
	w := starterHome(t)
	lines := func(w *Workspace) string {
		return strings.ReplaceAll(LeadPositionLines("team.md", nil, w.Crafts(), false, ""), w.Home(), "HOME")
	}
	if lines(old) != lines(w) || !strings.Contains(lines(w), "- Worker: ") {
		t.Errorf("before\n%s\nnow\n%s", lines(old), lines(w))
	}
	roles, _, _ := w.LoadRoles()
	if len(WorkerRoles(roles)) != 0 || WorkerList(roles, HelperAnswers{}) != "" || w.savedWorkerLines() != "" {
		t.Error("the worker is announced while it is off")
	}
	for _, id := range RoleBackends() {
		if use, left := w.HelperWorkers(id, t.TempDir()); len(use)+len(left) != 0 {
			t.Errorf("%s: %v %v", id, use, left)
		}
	}
	if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOwn); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(lines(w), "- Worker: ") {
		t.Error("a lead is told of it twice")
	}
}

func TestEachProgramGetsItsOwnModelAndEffort(t *testing.T) {
	w := starterHome(t)
	for _, set := range [][2]string{{"model.claudecode", "opus"}, {"effort.claudecode", "low"}, {"model.codex", "gpt-6-luna"}, {"effort.codex", "high"}, {"model.opencode", "acme/m1"}} {
		if _, err := w.SetRoleField("worker.md", set[0], set[1]); err != nil {
			t.Fatalf("%v: %v", set, err)
		}
	}
	if text := readFile(t, w.RolePath("worker.md")); !strings.Contains(text, "\nmodel: opus\n") || strings.Contains(text, "model.claudecode") {
		t.Errorf("its own program's model is not the plain line:\n%s", text)
	}
	want := map[string][2]string{"claudecode": {"opus", "low"}, "codex": {"gpt-6-luna", "high"}, "opencode": {"acme/m1", ""}, "muse": {}}
	check := func() {
		t.Helper()
		for _, id := range RoleBackends() {
			use, _ := w.HelperWorkers(id, t.TempDir())
			set, takes := want[id]
			if takes != (len(use) == 1) || takes && (use[0].Model != set[0] || use[0].Effort != set[1] || len(use[0].Native) == 0) {
				t.Errorf("%s: %+v", id, use)
			}
		}
	}
	if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOwn); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := w.SetRoleField("worker.md", "model.claudecode", "haiku"); err != nil {
		t.Fatal(err)
	}
	want["claudecode"] = [2]string{"haiku", "low"}
	check()
	if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOff); err != nil {
		t.Fatal(err)
	}
	if r := workerNow(t, w); !r.IsOff() || r.Backend != "claudecode" || r.Model != "haiku" || r.Effort != "low" || r.Models["codex"] != "gpt-6-luna" {
		t.Errorf("off again: %+v", r)
	}
	for _, bad := range [][2]string{{"model.codex", "opus"}, {"effort.codex", "loud"}, {"model.nobody", "x"}, {"effort.opencode", "high"}, {"colour.codex", "red"}} {
		before := readFile(t, w.RolePath("worker.md"))
		if _, err := w.SetRoleField("worker.md", bad[0], bad[1]); err == nil || readFile(t, w.RolePath("worker.md")) != before {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestAnEditedWorkerIsTurnedIntoTheOneWorkerOnlyWhenAsked(t *testing.T) {
	for what, c := range map[string]struct {
		text, said string
		gone       []string
	}{
		"a background job": {"---\nname: Worker\nkind: headless\nbackend: codex\nmodel: gpt-6-luna\npermission: plan\n# mine\n---\nMy words.\n", "kind: headless becomes kind: worker", []string{"permission", "headless"}},
		"an extra worker":  {"---\nname: Worker\nkind: worker\nwhen: small fixes\nbackend: codex\nmodel: gpt-6-luna\n# mine\n---\nMy words.\n", "replaces: off is added", nil},
	} {
		w := newWS(t)
		writeRole(t, w, "worker.md", c.text)
		was := workerNow(t, w)
		if was.HasPlaceLine() || !strings.Contains(strings.Join(was.TurnChanges(), "; "), c.said) {
			t.Errorf("%s: %v", what, was.TurnChanges())
		}
		if _, err := w.TurnIntoWorker("worker.md"); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		text, r := readFile(t, w.RolePath("worker.md")), workerNow(t, w)
		if !r.IsOff() || r.WhenLeft() || r.Backend != "codex" || r.Model != "gpt-6-luna" || r.Prompt != "My words." || !strings.Contains(text, "# mine\n") {
			t.Errorf("%s:\n%s", what, text)
		}
		for _, gone := range c.gone {
			if strings.Contains(text, gone) {
				t.Errorf("%s keeps %s:\n%s", what, gone, text)
			}
		}
		if was.When != "" && r.When != was.When {
			t.Errorf("%s: when %q", what, r.When)
		}
	}
}

func TestTheOldNameFindsTheWorkerAndADeletedOneCanBeMadeAgain(t *testing.T) {
	w := starterHome(t)
	roles, problems, _ := w.LoadRoles()
	if r, ok := FindRole(roles, "Crew worker"); !ok || r.File != "worker.md" || NoWorkerFile(roles, problems) {
		t.Errorf("%+v %v", r, ok)
	}
	if err := w.DeleteRole("worker.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	if roles, problems, _ = w.LoadRoles(); !NoWorkerFile(roles, problems) {
		t.Fatal("a deleted worker came back by itself")
	}
	if name, taken, err := w.CreateWorker(); err != nil || taken != nil || name != WorkerName {
		t.Fatal(name, taken, err)
	}
	if r := workerNow(t, w); !r.IsOff() {
		t.Errorf("%+v", r)
	}
	if _, _, err := w.CreateWorker(); err == nil {
		t.Error("made twice")
	}
}

func TestThePlaceLineSaysInAFewWordsWhatHappensOnEachProgram(t *testing.T) {
	w := starterHome(t)
	if _, err := w.SetRoleField("worker.md", "effort", "high"); err != nil {
		t.Fatal(err)
	}
	show := func(path string) string { return "<" + path + ">" }
	off := workerNow(t, w)
	if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOwn); err != nil {
		t.Fatal(err)
	}
	r := workerNow(t, w)
	kept := func(l HelperLeft) HelperLeft { l.File = "worker.md"; return l }
	on := map[string]HelperAnswer{}
	for _, id := range RoleBackends() {
		on[id] = HelperAnswer{Calls: map[string]string{"worker.md": "x"}}
	}
	for _, id := range RoleBackends() {
		k := programs.ByID(id)
		if !k.Has(programs.WorkerHelpers) {
			for _, r := range []Role{off, r} {
				if got := PlaceLine(HelperAnswers{}, []Role{r}, r, id, show); got != "its own, as "+k.Launch().Helpers.KeepsBrief || k.Launch().Helpers.KeepsBrief == "" {
					t.Errorf("%s: %q", id, got)
				}
			}
			continue
		}
		ours := "this Worker"
		if id == "claudecode" {
			ours = "this Worker (sonnet, high effort)"
		}
		native := k.Launch().Helpers.Native[:1]
		for what, c := range map[string]struct {
			answer HelperAnswer
			want   string
		}{
			"ours":             {on[id], ours},
			"theirs":           {HelperAnswer{Kept: []HelperLeft{kept(HelperLeft{Native: native, Own: "/a.md"})}}, "you have your own, and yours is kept: </a.md>"},
			"part of it":       {HelperAnswer{Calls: on[id].Calls, Kept: []HelperLeft{kept(HelperLeft{Native: native, Own: "/a.md"})}}, ours + "; as " + native[0] + " you have your own, and yours is kept: </a.md>"},
			"in one project":   {HelperAnswer{Calls: on[id].Calls, Kept: []HelperLeft{kept(HelperLeft{Native: native, Own: "/p/a.md", In: "/p"})}}, ours + "; in </p> you have your own, and yours is kept: </p/a.md>"},
			"can't tell":       {HelperAnswer{Kept: []HelperLeft{kept(HelperLeft{Native: native, Why: "Arbor can't read it"})}}, "its own, as Arbor can't read it"},
			"not here":         {HelperAnswer{None: "it is not on this computer"}, "its own, as it is not on this computer"},
			"another worker's": {HelperAnswer{Kept: []HelperLeft{kept(HelperLeft{Native: native, Other: "Mine"})}}, "your worker Mine, as it is made for " + k.Name},
		} {
			if got := PlaceLine(NewHelperAnswers([]Role{r}, map[string]HelperAnswer{id: c.answer}), []Role{r}, r, id, show); got != c.want {
				t.Errorf("%s, %s: %q, want %q", id, what, got, c.want)
			}
		}
		if got := PlaceLine(NewHelperAnswers([]Role{r}, on), []Role{off}, off, id, show); got != "its own" {
			t.Errorf("%s, off: %q", id, got)
		}
		if got := PlaceLine(HelperAnswers{}, []Role{r}, r, id, show); got != "Arbor is checking" {
			t.Errorf("%s, not known yet: %q", id, got)
		}
	}
}
