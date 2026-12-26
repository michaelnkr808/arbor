package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestANewIdentityNeverTakesANameAnotherHas(t *testing.T) {
	for _, how := range []string{"create", "variant", "proposal"} {
		for _, name := range []string{"books", "Books"} {
			w := formerRig(t, map[string]string{
				"slides.md":     identityText("slides", "You make slides."),
				"accountant.md": identityText("accountant", "You keep the accounts."),
			})
			if _, err := w.SetRoleField("slides.md", "name", "books"); err != nil {
				t.Fatal(err)
			}
			err := everyWayToTake(w)[how](name)
			var has RoleNameError
			if !errors.As(err, &has) || !errors.Is(err, ErrRoleNameTaken) || has.By != "books" || !strings.Contains(err.Error(), "already in roles/slides.md") {
				t.Errorf("%s %s: %v", how, name, err)
			}
			if _, err := os.Stat(w.RolePath("books.md")); err == nil {
				t.Errorf("%s %s left a file", how, name)
			}
			roles, problems, err := w.LoadRoles()
			if err != nil || len(problems) != 0 || len(roles) != 2 {
				t.Errorf("%s %s: %d identities, problems %+v, %v", how, name, len(roles), problems, err)
			}
			if r, _ := FindRole(roles, "books"); r.File != "slides.md" || r.Prompt != "You make slides." {
				t.Errorf("%s %s: books finds %s, %q", how, name, r.File, r.Prompt)
			}
		}
	}
}

func TestANewIdentityDoesNotTakeAnOtherNameOfWorker(t *testing.T) {
	for _, how := range []string{"create", "variant", "proposal"} {
		w := formerRig(t, map[string]string{
			"worker.md":     identityText("worker", "You work."),
			"accountant.md": identityText("accountant", "You keep the accounts."),
		})
		err := everyWayToTake(w)[how]("Crew worker")
		if !errors.Is(err, ErrRoleNameTaken) || !strings.Contains(err.Error(), "an agent with the name Crew worker gets the identity worker, already in roles/worker.md") {
			t.Errorf("%s: %v", how, err)
		}
	}
}

func TestARefusedRenameIsNotRemembered(t *testing.T) {
	for how, blocked := range map[string]func(t *testing.T, w *Workspace) error{
		"r, the file is there": func(t *testing.T, w *Workspace) error {
			return w.RenameRole("reader.md", "research-lead.md", "research-lead!")
		},
		"r, the new file can't be made": func(t *testing.T, w *Workspace) error {
			return w.RenameRole("reader.md", "scout.txt", "scout")
		},
		"the form, the file can't be written": func(t *testing.T, w *Workspace) error {
			kept := filepath.Join(w.Home(), "kept")
			if err := os.MkdirAll(kept, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(w.RolePath("reader.md"), filepath.Join(kept, "reader.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(kept, "reader.md"), w.RolePath("reader.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(kept, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(kept, 0o700) })
			_, err := w.SetRoleField("reader.md", "name", "scout")
			return err
		},
	} {
		w := formerRig(t, map[string]string{
			"reader.md":        identityText("reader", "You read."),
			"research-lead.md": identityText("Research chief", "You lead."),
		})
		if _, err := w.SetRoleField("reader.md", "name", "deep reader"); err != nil {
			t.Fatal(err)
		}
		before := readFile(t, w.renamesPath())
		if err := blocked(t, w); err == nil {
			t.Errorf("%s: not refused", how)
		}
		if after := readFile(t, w.renamesPath()); after != before {
			t.Errorf("%s: remembered\n%s\nbefore\n%s", how, after, before)
		}
		for _, name := range []string{"reader", "deep reader"} {
			if got := nameFor(t, w, name); got != "deep reader" {
				t.Errorf("%s: an agent with %s gets %q", how, name, got)
			}
		}
	}
}
