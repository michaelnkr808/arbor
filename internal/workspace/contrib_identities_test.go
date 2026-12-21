package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

// TestContribIdentitiesLoad copies every example identity in contrib/identities
// into a fresh roles folder and loads them with Arbor's own loader, so an
// example can't drift from the file format.
func TestContribIdentitiesLoad(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "contrib", "identities", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("examples = %v, err %v", files, err)
	}
	w := newWS(t)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		writeRole(t, w, filepath.Base(f), string(data))
	}
	roles, problems, err := w.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("examples that do not load: %+v", problems)
	}
	if len(roles) != len(files) {
		t.Fatalf("loaded %d of %d examples", len(roles), len(files))
	}
	wantKind := map[string]RoleKind{
		"code-reviewer.md": RoleReview,
		"tester.md":        RoleAgent,
		"docs-writer.md":   RoleAgent,
		"bug-hunter.md":    RoleAgent,
		"release-notes.md": RoleHeadless,
	}
	if len(wantKind) != len(files) {
		t.Fatalf("%d example files but %d expected kinds: update wantKind", len(files), len(wantKind))
	}
	for _, r := range roles {
		if k, ok := wantKind[r.File]; !ok || r.Kind != k {
			t.Errorf("%s: kind %q, want %q (listed: %v)", r.File, r.Kind, k, ok)
		}
		if r.PlaceholderLeft() {
			t.Errorf("%s still has a placeholder line", r.File)
		}
		if r.Prompt == "" {
			t.Errorf("%s has no prompt", r.File)
		}
		if _, ok := FindRole(roles, r.Name); !ok {
			t.Errorf("%s is not found by its name %q", r.File, r.Name)
		}
	}
}
