package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func formerRig(t *testing.T, files map[string]string) *Workspace {
	t.Helper()
	w := newWS(t)
	if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	for file, text := range files {
		if err := os.WriteFile(w.RolePath(file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func identityText(name, body string) string {
	return "---\nname: " + name + "\nkind: agent\nbackend: claudecode\n---\n" + body + "\n"
}

func nameFor(t *testing.T, w *Workspace, name string) string {
	t.Helper()
	roles, _, err := w.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := FindRole(roles, name); ok {
		return r.Name
	}
	r, _ := w.FindFormerRole(name)
	return r.Name
}

func TestARenamedIdentityIsFoundByEveryNameItHad(t *testing.T) {
	w := formerRig(t, map[string]string{"presentations.md": identityText("presentations", "You make slides.")})
	if err := w.RenameRole("presentations.md", "slides.md", "slides"); err != nil {
		t.Fatal(err)
	}
	if err := w.RenameRole("slides.md", "research-presentations.md", "research-presentations"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"presentations", "Presentations", "slides", "research-presentations"} {
		if got := nameFor(t, w, name); got != "research-presentations" {
			t.Errorf("%s finds %q", name, got)
		}
	}
	if got := nameFor(t, w, "talks"); got != "" {
		t.Errorf("a name nobody had finds %q", got)
	}
}

func TestAnEditOfTheNameFieldIsRememberedToo(t *testing.T) {
	w := formerRig(t, map[string]string{"reader.md": identityText("reader", "You read papers.")})
	if _, err := w.SetRoleField("reader.md", "name", "lit"); err != nil {
		t.Fatal(err)
	}
	if got := nameFor(t, w, "reader"); got != "lit" {
		t.Errorf("reader finds %q", got)
	}
}

func TestANameAgentsMayStillHaveIsNotGivenToAnotherIdentity(t *testing.T) {
	w := formerRig(t, map[string]string{
		"presentations.md": identityText("presentations", "You make slides."),
		"other.md":         identityText("other", "You do something else."),
	})
	if err := w.RenameRole("presentations.md", "research-presentations.md", "research-presentations"); err != nil {
		t.Fatal(err)
	}
	err := w.RenameRole("other.md", "presentations.md", "presentations")
	var former FormerNameError
	if !errors.As(err, &former) || former.Now != "research-presentations" || !errors.Is(err, ErrRoleNameTaken) {
		t.Errorf("rename to a former name: %v", err)
	}
	if err := w.RenameRole("research-presentations.md", "presentations.md", "presentations"); err != nil {
		t.Errorf("back to its own old name: %v", err)
	}
	if got := nameFor(t, w, "research-presentations"); got != "presentations" {
		t.Errorf("after going back, research-presentations finds %q", got)
	}
}

func TestAnIdentityRenamedBeforeArborRememberedNamesIsFoundByItsText(t *testing.T) {
	for how, keep := range map[string]func(t *testing.T, w *Workspace){
		"by Arbor: the backup of its rename": func(t *testing.T, w *Workspace) {
			dir := filepath.Join(w.Home(), "backups", "identities")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "presentations-20261203T063834.000000000.md"), []byte(identityText("presentations", "You make slides for the lab.")), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"by hand: the prompt copy it left": func(t *testing.T, w *Workspace) {
			file := w.RolePromptCopy("presentations.md")
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("You make slides for the lab.\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(how, func(t *testing.T) {
			w := formerRig(t, map[string]string{
				"research-presentations.md": identityText("research-presentations", "You make slides for the lab."),
				"reader.md":                 identityText("reader", "You read."),
			})
			if got := nameFor(t, w, "presentations"); got != "" {
				t.Fatalf("found %q with nothing kept", got)
			}
			keep(t, w)
			if got := nameFor(t, w, "presentations"); got != "research-presentations" {
				t.Fatalf("found %q", got)
			}
			if _, err := os.Stat(w.renamesPath()); err == nil {
				t.Error("a look wrote the rename down")
			}
			w.RememberFormerRole("presentations")
			if err := os.WriteFile(w.RolePath("research-presentations.md"), []byte(identityText("research-presentations", "New words.")), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := nameFor(t, w, "presentations"); got != "research-presentations" {
				t.Errorf("after an edit of its text it finds %q", got)
			}
		})
	}
}

func TestTwoIdentitiesWithTheSameTextAreNotGuessedBetween(t *testing.T) {
	w := formerRig(t, map[string]string{
		"a.md": identityText("a", "You make slides for the lab."),
		"b.md": identityText("b", "You make slides for the lab."),
	})
	dir := filepath.Join(w.Home(), "backups", "identities")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "presentations-20261203T063834.000000000.md"), []byte(identityText("presentations", "You make slides for the lab.")), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := nameFor(t, w, "presentations"); got != "" {
		t.Errorf("found %q", got)
	}
}

func TestADeletedIdentityEndsEveryNameItHad(t *testing.T) {
	for how, reuse := range map[string]func(w *Workspace) error{
		"another is renamed to its name": func(w *Workspace) error { return w.RenameRole("accountant.md", "slides.md", "slides") },
		"a new one gets its name":        func(w *Workspace) error { return w.CreateRole("slides.md", "slides", RoleAgent) },
		"another gets it in the form": func(w *Workspace) error {
			_, err := w.SetRoleField("accountant.md", "name", "slides")
			return err
		},
	} {
		t.Run(how, func(t *testing.T) {
			w := formerRig(t, map[string]string{
				"talks.md":      identityText("talks", "You make slides."),
				"accountant.md": identityText("accountant", "You keep the books."),
			})
			if err := w.RenameRole("talks.md", "slides.md", "slides"); err != nil {
				t.Fatal(err)
			}
			if err := w.DeleteRole("slides.md"); err != nil {
				t.Fatal(err)
			}
			if got := nameFor(t, w, "talks") + nameFor(t, w, "slides"); got != "" {
				t.Errorf("deleted, and it finds %q", got)
			}
			if err := reuse(w); err != nil {
				t.Fatal(err)
			}
			if got := nameFor(t, w, "talks"); got != "" {
				t.Errorf("talks finds the later identity %q", got)
			}
			if got := nameFor(t, w, "slides"); got != "slides" {
				t.Errorf("slides finds %q", got)
			}
		})
	}
}

func TestADeletedNameAnAgentStillHasIsNotGivenToAnotherIdentity(t *testing.T) {
	w := formerRig(t, map[string]string{"slides.md": identityText("slides", "You make slides."), "accountant.md": identityText("accountant", "You keep the books.")})
	p, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := tree.NewManager("p")
	n, err := m.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRole, n.Process.TmuxSession, n.ClaudeID, n.Kept = "slides", "keen", "keen", true
	if err := tree.Save(w.SessionPath(p.ID), m.State()); err != nil {
		t.Fatal(err)
	}
	if err := w.DeleteRole("slides.md"); err != nil {
		t.Fatal(err)
	}
	for how, err := range map[string]error{
		"rename": w.RenameRole("accountant.md", "slides.md", "slides"),
		"create": w.CreateRole("slides.md", "slides", RoleAgent),
	} {
		var former FormerNameError
		if !errors.As(err, &former) || former.Agent != "keen" {
			t.Errorf("%s: %v", how, err)
		}
	}
	if got := nameFor(t, w, "slides"); got != "" {
		t.Errorf("slides finds %q", got)
	}
}

func TestAVariantIsNotTakenForTheIdentityItWasMadeFrom(t *testing.T) {
	w := formerRig(t, map[string]string{"talks.md": identityText("talks", "You make slides.")})
	for _, step := range []error{
		w.CreateRoleVariant("talks.md", "posters.md", "posters"),
		w.CreateRoleVariant("posters.md", "flyers.md", "flyers"),
		w.RenameRole("talks.md", "slides.md", "slides"),
		w.DeleteRole("slides.md"),
		w.DeleteRole("posters.md"),
		os.Remove(w.renamesPath()),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	for _, name := range []string{"talks", "slides", "posters"} {
		if got := nameFor(t, w, name); got != "" {
			t.Errorf("%s finds the copy %q", name, got)
		}
	}
}
