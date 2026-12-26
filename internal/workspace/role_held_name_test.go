package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func (w *Workspace) agentHas(t *testing.T, name, role string) {
	t.Helper()
	p, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := tree.NewManager("p")
	n, err := m.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRole, n.Process.TmuxSession, n.ClaudeID, n.Kept = role, name, name, true
	if err := tree.Save(w.SessionPath(p.ID), m.State()); err != nil {
		t.Fatal(err)
	}
}

func everyWayToTake(w *Workspace) map[string]func(name string) error {
	return map[string]func(name string) error{
		"create":  func(name string) error { return w.CreateRole(roleSlug(name)+".md", name, RoleAgent) },
		"variant": func(name string) error { return w.CreateRoleVariant("accountant.md", roleSlug(name)+".md", name) },
		"rename":  func(name string) error { return w.RenameRole("accountant.md", roleSlug(name)+".md", name) },
		"form": func(name string) error {
			_, err := w.SetRoleField("accountant.md", "name", name)
			return err
		},
		"proposal": func(name string) error {
			_, _, err := w.checkCraftFile(name, []byte(identityText(name, "You keep the books.")))
			return err
		},
	}
}

func TestANameAnAgentHasIsNotGivenAwayThoughNothingWasNoted(t *testing.T) {
	for _, how := range []string{"create", "variant", "rename", "form", "proposal"} {
		w := formerRig(t, map[string]string{"accountant.md": identityText("accountant", "You keep the books.")})
		w.agentHas(t, "keen", "slides")
		take := everyWayToTake(w)[how]
		err := take("Slides")
		var former FormerNameError
		if !errors.As(err, &former) || former.Agent != "keen" || !strings.Contains(err.Error(), "the agent keen still has that name") {
			t.Errorf("%s: %v", how, err)
		}
		if _, err := os.Stat(w.RolePath("slides.md")); err == nil {
			t.Errorf("%s left a file", how)
		}
		if err := take("notes"); err != nil {
			t.Errorf("%s: a name nobody has: %v", how, err)
		}
	}
}

func TestAnIdentityMayTakeBackANameOnlyItHad(t *testing.T) {
	for _, how := range []string{"create", "rename"} {
		w := formerRig(t, map[string]string{
			"talks.md":      identityText("talks", "You make slides."),
			"accountant.md": identityText("accountant", "You keep the books."),
		})
		dir := filepath.Join(w.Home(), "backups", "identities")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "slides-20261203T063834.000000000.md"), []byte(identityText("slides", "You make slides.")), 0o600); err != nil {
			t.Fatal(err)
		}
		w.agentHas(t, "keen", "slides")
		var former FormerNameError
		if err := everyWayToTake(w)[how]("slides"); !errors.As(err, &former) || former.Now != "talks" {
			t.Errorf("%s: %v", how, err)
		}
		if err := w.RenameRole("talks.md", "slides.md", "slides"); err != nil {
			t.Errorf("back to its own name: %v", err)
		}
	}
}

func TestAnIdentityGoesBackToANameItHadThoughAgentsHaveIt(t *testing.T) {
	back := map[string]func(w *Workspace, file string) error{
		"r": func(w *Workspace, file string) error { return w.RenameRole(file, "slides.md", "slides") },
		"form": func(w *Workspace, file string) error {
			_, err := w.SetRoleField(file, "name", "slides")
			return err
		},
	}
	away := map[string]func(t *testing.T, w *Workspace) string{
		"in Arbor": func(t *testing.T, w *Workspace) string {
			if err := w.RenameRole("slides.md", "talks.md", "talks"); err != nil {
				t.Fatal(err)
			}
			return "talks.md"
		},
		"by hand": func(t *testing.T, w *Workspace) string {
			if err := os.WriteFile(w.RolePath("slides.md"), []byte(identityText("talks", "You make slides.")), 0o600); err != nil {
				t.Fatal(err)
			}
			return "slides.md"
		},
	}
	for left, goes := range away {
		for how, comes := range back {
			w := formerRig(t, map[string]string{
				"slides.md":     identityText("slides", "You make slides."),
				"accountant.md": identityText("accountant", "You keep the books."),
			})
			w.agentHas(t, "keen", "slides")
			file := goes(t, w)
			w.agentHas(t, "brisk", "talks")
			_, err := w.SetRoleField("accountant.md", "name", "slides")
			var former FormerNameError
			if !errors.As(err, &former) || former.Now != "talks" || strings.Contains(err.Error(), "no identity is called") {
				t.Errorf("%s: another identity takes it: %v", left, err)
			}
			if err := comes(w, file); err != nil {
				t.Errorf("%s, back with %s: %v", left, how, err)
			}
			for _, name := range []string{"slides", "talks"} {
				if got := nameFor(t, w, name); got != "slides" {
					t.Errorf("%s, back with %s: an agent with %s gets %q", left, how, name, got)
				}
			}
		}
	}
}

func TestANameThatAnAgentWouldFindByItsFileIsNotGivenAway(t *testing.T) {
	for _, c := range []struct{ held, takes, now string }{
		{"gone-one", "Gone One", ""},
		{"reader", "Reader.", "deep-reader"},
	} {
		for _, how := range []string{"create", "variant", "rename", "form", "proposal"} {
			w := formerRig(t, map[string]string{
				"accountant.md":  identityText("accountant", "You keep the books."),
				"deep-reader.md": identityText("deep-reader", "You read."),
			})
			dir := filepath.Join(w.Home(), "backups", "identities")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "reader-20261203T063834.000000000.md"), []byte(identityText("reader", "You read.")), 0o600); err != nil {
				t.Fatal(err)
			}
			w.agentHas(t, "keen", c.held)
			before := nameFor(t, w, c.held)
			err := everyWayToTake(w)[how](c.takes)
			var former FormerNameError
			if how == "form" {
				if err != nil {
					t.Errorf("%s in the form, whose file stays accountant.md: %v", c.takes, err)
				}
			} else if !errors.As(err, &former) || former.Agent != "keen" || former.Now != c.now || !strings.Contains(err.Error(), "Arbor would take "+c.takes+" for it") {
				t.Errorf("%s, %s: %v", how, c.takes, err)
			}
			if got := nameFor(t, w, c.held); got != before || got != c.now {
				t.Errorf("%s, %s: the agent with %s gets %q, before %q", how, c.takes, c.held, got, before)
			}
		}
	}
}

func TestTheOldNameOfWorkerIsHeldToo(t *testing.T) {
	w := formerRig(t, map[string]string{"accountant.md": identityText("accountant", "You keep the books.")})
	w.agentHas(t, "keen", "Crew worker")
	for how, take := range everyWayToTake(w) {
		var former FormerNameError
		if err := take("worker"); !errors.As(err, &former) || former.Held != "Crew worker" {
			t.Errorf("%s: %v", how, err)
		}
	}
}
