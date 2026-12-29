package workspace

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheOneWorkerTakesThePlaceOnEveryProgramWhateverItStartsOn(t *testing.T) {
	for _, backend := range append(RoleBackends(), BackendAny) {
		w := newWS(t)
		writeRole(t, w, "worker.md", "---\nname: Worker\nkind: worker\nwhen: any task\nreplaces: own\nbackend: "+backend+"\n---\nDo it.\n")
		for _, id := range RoleBackends() {
			use, left := w.HelperWorkers(id, t.TempDir())
			if takes := programs.ByID(id).Has(programs.WorkerHelpers); takes != (len(use) == 1 && len(use[0].Native) > 0) || len(left) != 0 {
				t.Errorf("starts on %s, handed to %s: %+v %+v", backend, id, use, left)
			}
		}
		writeRole(t, w, "made.md", "---\nname: Made\nkind: worker\nwhen: any task\nreplaces: own\nbackend: codex\n---\nDo it.\n")
		for _, id := range []string{"codex", "opencode"} {
			want := map[string]string{"codex": "Made", "opencode": "Worker"}[id]
			if use, _ := w.HelperWorkers(id, t.TempDir()); len(use) != 1 || use[0].Worker != want {
				t.Errorf("starts on %s, on %s: %+v, want %s", backend, id, use, want)
			}
		}
	}
}

func TestAHeaderLineKeepsItsSpacing(t *testing.T) {
	for _, line := range []string{"replaces:off", "replaces:   off", "  replaces : off  ", "replaces: off\r"} {
		text := "---\n" + line + "\n---\n"
		on, err := replaceHeaderLine(text, ReplacesKey, ReplacesOwn)
		if err != nil || !strings.Contains(on, "own") {
			t.Fatalf("%q: %q %v", line, on, err)
		}
		if off, err := replaceHeaderLine(on, ReplacesKey, ReplacesOff); err != nil || off != text {
			t.Errorf("%q came back as %q (%v)", text, off, err)
		}
	}
}

func TestTheWorkerCanBeAskedForOnlyWhileItIsOn(t *testing.T) {
	w := starterHome(t)
	for _, name := range []string{"Worker", "crew worker"} {
		for what, ask := range map[string]func(string) (Role, error){"worker": w.RequestWorkerRole, "specialist": w.RequestCraft} {
			if _, err := ask(name); err == nil || !strings.Contains(err.Error(), "Worker is off") || !strings.Contains(err.Error(), "Identities page") {
				t.Errorf("%s, %s: %v", what, name, err)
			}
		}
	}
	left := newWS(t)
	writeRole(t, left, "worker.md", "---\nname: Worker\nkind: worker\nwhen: "+WhenPlaceholder+"\nreplaces: off\nbackend: codex\n---\nDo it.\n")
	if _, err := left.RequestWorkerRole("Worker"); err == nil || !strings.Contains(err.Error(), "Worker is off") {
		t.Errorf("not finished: %v", err)
	}
	if _, err := w.RequestWorkerRole("nobody"); err == nil || strings.Contains(err.Error(), "Worker") {
		t.Errorf("the off Worker is offered: %v", err)
	}
	if _, err := w.SetRoleField("worker.md", ReplacesKey, ReplacesOwn); err != nil {
		t.Fatal(err)
	}
	if r, err := w.RequestWorkerRole("Worker"); err != nil || r.File != "worker.md" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestACopyOfAnOffWorkerIsOffToo(t *testing.T) {
	w := starterHome(t)
	if err := w.CreateRoleVariant("worker.md", "mine.md", "Mine"); err != nil {
		t.Fatal(err)
	}
	roles, _, _ := w.LoadRoles()
	if r, ok := FindRole(roles, "Mine"); !ok || !r.IsOff() || len(WorkerRoles(roles)) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestAnAgentOrReviewNamedWorkerCanBeTurnedIntoIt(t *testing.T) {
	for what, header := range map[string]string{
		"agent":  "kind: agent\nbackend: codex\npermission: plan\n",
		"skips":  "kind: agent\nbackend: codex\nskip_permissions: true\n",
		"flags":  "kind: agent\nbackend: claudecode\nextra_flags: --verbose\n",
		"review": "kind: review\nbackend: codex\n",
	} {
		w := newWS(t)
		writeRole(t, w, "worker.md", "---\nname: Worker\n"+header+"---\nMine.\n")
		if roles, problems, _ := w.LoadRoles(); len(problems) != 0 || len(roles) != 1 {
			t.Fatalf("%s: %v", what, problems)
		}
		if _, err := w.TurnIntoWorker("worker.md"); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if r := workerNow(t, w); !r.IsOff() || r.Prompt != "Mine." || r.Backend == "" || r.SkipPermissions || r.Permission != "" || r.ExtraFlags != "" {
			data, _ := os.ReadFile(w.RolePath("worker.md"))
			t.Errorf("%s:\n%s", what, data)
		}
	}
}
