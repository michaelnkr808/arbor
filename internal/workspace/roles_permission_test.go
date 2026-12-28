package workspace

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestSavingOnePermissionAnswerTakesTheOtherOutInOneSave(t *testing.T) {
	const head, tail = "---\nname: A\nkind: agent\nbackend: any\n# mine\n", "model.codex: gpt-5.5\n---\nBody.\n"
	const mode, skip = "permission: auto\n", "skip_permissions: true\n"
	for _, c := range []struct{ name, lines, key, value, want string }{
		{"a mode over skip", skip, "permission", "plan", head + "model.codex: gpt-5.5\npermission: plan\n---\nBody.\n"},
		{"skip over a mode", mode, "skip_permissions", "true", head + "model.codex: gpt-5.5\nskip_permissions: true\n---\nBody.\n"},
		{"a mode over both", mode + skip, "permission", "plan", head + "permission: plan\n" + tail},
		{"skip over both", mode + skip, "skip_permissions", "true", head + skip + tail},
		{"no mode on both", mode + skip, "permission", "", head + tail},
		{"no skip on both", mode + skip, "skip_permissions", "", head + mode + tail},
		{"no mode on skip", skip, "permission", "", head + skip + tail},
		{"no skip on a mode", mode, "skip_permissions", "", head + mode + tail},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWS(t)
			old := head + c.lines + tail
			writeRole(t, w, "a.md", old)
			if _, err := w.SetRoleField("a.md", c.key, c.value); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, w.RolePath("a.md")); got != c.want {
				t.Errorf("file\n%s\nwant\n%s", got, c.want)
			}
			copies, _ := os.ReadDir(w.BackupsDir())
			want := 1
			if old == c.want {
				want = 0
			}
			if len(copies) != want {
				t.Errorf("%d backups, want %d", len(copies), want)
			}
		})
	}
}

func TestARefusedSkipLeavesThePermissionLine(t *testing.T) {
	w := newWS(t)
	const text = "---\nname: H\nkind: headless\nbackend: claudecode\npermission: plan\n---\nBody.\n"
	writeRole(t, w, "h.md", text)
	if _, err := w.SetRoleField("h.md", "skip_permissions", "true"); err == nil {
		t.Error("a headless identity took skip_permissions")
	}
	if got := readFile(t, w.RolePath("h.md")); got != text {
		t.Errorf("a refused save changed the file:\n%s", got)
	}
}

func TestARequestSaysAnIdentityWithAModeDoesNotSkip(t *testing.T) {
	role, err := parseRole("a.md", "---\nname: A\nkind: agent\nbackend: any\npermission: auto\nskip_permissions: true\n---\nx\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range append([]string{""}, RoleBackends()...) {
		if got := requestFacts(Request{Kind: RequestSpecialist, Program: id}, role); strings.Contains(got, "skips") {
			t.Errorf("%q: %q", id, got)
		}
	}
	for _, k := range programs.All() {
		if got := role.ModeStays(k.ID); (got == "") != k.Has(programs.PermissionModes) {
			t.Errorf("%s: %q", k.Name, got)
		}
	}
}
