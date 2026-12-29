package workspace

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func replacing(name, value, more string) string {
	return "---\nname: " + name + "\nkind: worker\nwhen: any task\nreplaces: " + value + "\n" + more + "---\nDo it.\n"
}

func TestTheReplacesLineIsCheckedWhenRead(t *testing.T) {
	for what, c := range map[string]struct{ text, want string }{
		"own":           {replacing("W", "own", ""), ""},
		"off":           {replacing("W", "off", ""), ""},
		"another word":  {replacing("W", "yes", ""), "replaces is own"},
		"empty":         {replacing("W", "", ""), "replaces is own"},
		"on an agent":   {"---\nname: W\nkind: agent\nreplaces: own\n---\nDo it.\n", "only applies to kind: worker"},
		"on a headless": {"---\nname: W\nkind: headless\nbackend: codex\nreplaces: off\n---\nDo it.\n", "only applies to kind: worker"},
	} {
		_, err := parseRole("w.md", c.text)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestAWorkerThatIsOffIsInNoListAndCanStillBeAskedFor(t *testing.T) {
	r, err := parseRole("w.md", replacing("W", "off", ""))
	if err != nil {
		t.Fatal(err)
	}
	if got := WorkerRoles([]Role{r}); len(got) != 0 {
		t.Errorf("%v", got)
	}
	w := Open(t.TempDir())
	if err := os.MkdirAll(w.RolesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.RolePath("w.md"), []byte(replacing("W", "off", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := w.RequestWorkerRole("w"); err != nil || got.File != "w.md" {
		t.Errorf("%v %v", got, err)
	}
	for _, id := range RoleBackends() {
		if use, left := w.HelperWorkers(id, t.TempDir()); len(use)+len(left) != 0 {
			t.Errorf("%s: %v %v", id, use, left)
		}
	}
	if gaps := HelperGaps(HelperAnswers{}, r); len(gaps) != 1 || !strings.Contains(gaps[0], "It is off") {
		t.Errorf("%q", gaps)
	}
}

func TestAVariantDoesNotCopyTheClaim(t *testing.T) {
	got := variantText([]string{"name: W", "kind: worker", "when: x", "replaces: own"}, "V", "W", "Body")
	if strings.Contains(got, ReplacesKey) || !strings.Contains(got, "when: x") {
		t.Errorf("%s", got)
	}
}

func TestTheReplacesLineIsSetAndGoesWithTheKind(t *testing.T) {
	w := Open(t.TempDir())
	if err := os.MkdirAll(w.RolesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	path := w.RolePath("w.md")
	if err := os.WriteFile(path, []byte("---\nname: W\nkind: worker\nwhen: x\n---\nDo it.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SetRoleField("w.md", ReplacesKey, ReplacesOwn); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "replaces: own\n") {
		t.Errorf("%s", data)
	}
	if _, err := w.SetRoleField("w.md", ReplacesKey, "maybe"); err == nil {
		t.Error("a bad value was saved")
	}
	if _, err := w.SetRoleField("w.md", "kind", "agent"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "replaces") || strings.Contains(string(data), "when:") {
		t.Errorf("%s", data)
	}
}

func TestThePageSaysWhatEachProgramDoes(t *testing.T) {
	r, err := parseRole("w.md", replacing("Mine", "own", ""))
	if err != nil {
		t.Fatal(err)
	}
	on := map[string]HelperAnswer{}
	for _, id := range RoleBackends() {
		if k := programs.ByID(id); k.Has(programs.WorkerHelpers) {
			on[id] = HelperAnswer{Calls: map[string]string{"w.md": nativeNames(k.Launch().Helpers.Native)}}
		}
	}
	text := strings.Join(HelperGaps(NewHelperAnswers([]Role{r}, on), r), "\n")
	for _, id := range RoleBackends() {
		k := programs.ByID(id)
		give := k.Launch().Helpers
		if want := give.Keeps + give.Copies; want != "" && !strings.Contains(text, want) {
			t.Errorf("%s: no %q in\n%s", id, want, text)
		}
		if k.Has(programs.WorkerHelpers) == slices.Equal(give.Native, nil) || k.Has(programs.WorkerHelpers) == (give.Keeps != "") {
			t.Errorf("%s: %+v", id, give)
		}
	}
	on["codex"] = HelperAnswer{Kept: []HelperLeft{{File: "w.md", Worker: "Mine", Native: []string{"worker"}, Own: "/h/x.toml", In: "/p"}}}
	on["claudecode"] = HelperAnswer{None: "turned off"}
	text = strings.Join(HelperGaps(NewHelperAnswers([]Role{r}, on), r), "\n")
	for _, want := range []string{"On Codex in /p, Arbor hands over nothing as worker: you have your own (/h/x.toml)", "Claude Code keeps its own general-purpose, not your worker Mine: turned off"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}
