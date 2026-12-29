package workspace

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func handedOn(t *testing.T, w *Workspace, worker string) []string {
	t.Helper()
	var on []string
	for _, id := range RoleBackends() {
		use, _ := w.HelperWorkers(id, t.TempDir())
		if slices.ContainsFunc(use, func(h HelperWorker) bool { return h.Worker == worker && len(h.Native) > 0 }) {
			on = append(on, id)
		}
	}
	return on
}

func takers() []string {
	return slices.DeleteFunc(RoleBackends(), func(id string) bool { return !programs.ByID(id).Has(programs.WorkerHelpers) })
}

func TestTheWorkerIsItsFileWhateverItIsCalled(t *testing.T) {
	for how, rename := range map[string]func(w *Workspace) error{
		"in the form": func(w *Workspace) error { _, err := w.SetRoleField("worker.md", "name", "Helper"); return err },
		"in place":    func(w *Workspace) error { return w.RenameRole("worker.md", "worker.md", "Helper") },
		"by hand": func(w *Workspace) error {
			writeRole(t, w, "worker.md", strings.Replace(readFile(t, w.RolePath("worker.md")), "name: Worker", "name: Helper", 1))
			return nil
		},
	} {
		w := starterHome(t)
		if err := rename(w); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		for _, name := range []string{"Helper", "Worker", "Crew worker"} {
			for what, ask := range map[string]func(string) (Role, error){"worker": w.RequestWorkerRole, "specialist": w.RequestCraft} {
				if _, err := ask(name); err == nil || !strings.Contains(err.Error(), "Helper is off") {
					t.Errorf("%s, %s request for %s: %v", how, what, name, err)
				}
			}
		}
		if crafts := w.Crafts(); !slices.ContainsFunc(crafts, func(c Craft) bool { return c.Name == "Helper" }) {
			t.Errorf("%s: a lead is not told of it: %v", how, crafts)
		}
		if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOwn); err != nil {
			t.Fatal(err)
		}
		if got := handedOn(t, w, "Helper"); !slices.Equal(got, takers()) {
			t.Errorf("%s: handed over on %v", how, got)
		}
		for _, name := range []string{"Helper", "Worker", "Crew worker"} {
			if r, err := w.RequestWorkerRole(name); err != nil || r.File != "worker.md" {
				t.Errorf("%s, on, request for %s: %+v %v", how, name, r, err)
			}
		}
	}
}

func TestAnotherFileNamedWorkerFollowsTheOrdinaryRules(t *testing.T) {
	w := starterHome(t)
	writeRole(t, w, "worker.md", "---\nname: Helper\nkind: worker\nwhen: any task\nreplaces: own\nbackend: claudecode\n---\nDo it.\n")
	second := func(more string) {
		writeRole(t, w, "second.md", "---\nname: Worker\nkind: worker\nwhen: any task\n"+more+"---\nDo it.\n")
	}
	second("replaces: own\nbackend: codex\n")
	if got := handedOn(t, w, "Worker"); !slices.Equal(got, []string{"codex"}) {
		t.Errorf("made for Codex, handed over on %v", got)
	}
	if got := handedOn(t, w, "Helper"); slices.Contains(got, "codex") || len(got) != len(takers())-1 {
		t.Errorf("the Worker is handed over on %v", got)
	}
	second("replaces: own\n")
	if a, b := handedOn(t, w, "Worker"), handedOn(t, w, "Helper"); len(a)+len(b) != 0 {
		t.Errorf("two equal claims: %v %v", a, b)
	}
	second("replaces: off\n")
	if r, err := w.RequestWorkerRole("Worker"); err != nil || r.File != "second.md" {
		t.Errorf("%+v %v", r, err)
	}
	if slices.ContainsFunc(w.Crafts(), func(c Craft) bool { return c.Name == "Worker" }) {
		t.Error("a lead is told of it as the off Worker")
	}
}
