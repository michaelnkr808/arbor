package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheSummarySaysWhatRunsForEachPermissionAnswer(t *testing.T) {
	for _, k := range programs.All() {
		for name, lines := range map[string]string{"permission": "permission: auto\n", "skip": "skip_permissions: true\n", "both": "permission: auto\nskip_permissions: true\n", "neither": ""} {
			t.Run(k.Name+"/"+name, func(t *testing.T) {
				s, h := identities(t)
				writeTo(t, h.real.RolePath("ix.md"), "---\nname: Ix\nkind: agent\nbackend: "+k.ID+"\n"+lines+"---\nhi\n")
				s.ReloadRoles(h, "ix.md")
				selectRow(t, s, "Ix")
				text := strings.Join(strings.Fields(detail(s, h)), "")
				if got := strings.Contains(text, "skipsprompts"); got != (name == "skip" && k.Launch().SkipFlag != "") {
					t.Errorf("says it skips: %v\n%s", got, text)
				}
				want := "Permissions: " + k.OwnModeWords()
				switch {
				case name == "skip" && k.Launch().SkipFlag != "":
					return
				case name == "skip":
					want += ". It can't start on " + k.Name + " until its skip_permissions line is taken out"
				case name != "neither" && k.Has(programs.PermissionModes):
					want = "Permissions: auto: decides by itself"
				case name != "neither":
					want = "Permissions: It can't start on " + k.Name + " until its permission line is taken out"
					if strings.Contains(text, strings.ReplaceAll(k.OwnModeWords(), " ", "")) {
						t.Errorf("says what it does and that it can't start:\n%s", text)
					}
				}
				if !strings.Contains(text, strings.ReplaceAll(want, " ", "")) {
					t.Errorf("want %q in\n%s", want, text)
				}
			})
		}
	}
}

func TestTheFormKeepsOnePermissionAnswer(t *testing.T) {
	s, h := identities(t)
	path := h.real.RolePath("ix.md")
	writeTo(t, path, "---\nname: Ix\nkind: agent\nbackend: claudecode\npermission: auto\nskip_permissions: true\n---\nhi\n")
	s.ReloadRoles(h, "ix.md")
	selectRow(t, s, "Ix")
	keysPress(s, h, "enter")
	form := func(want ...string) {
		t.Helper()
		text := detail(s, h)
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("the form lacks %q:\n%s", w, text)
			}
		}
	}
	pick := func(key, choice string) string {
		t.Helper()
		s.page.roles.formRow = slices.Index(workspace.FieldKeysOf(workspace.RoleAgent), key)
		keysPress(s, h, "enter")
		s.page.roles.pickAt = slices.Index(s.page.roles.choices, choice)
		keysPress(s, h, "enter")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	form("permission: auto", "skip_permissions: false")
	if got := pick("skip_permissions", "true"); got != "---\nname: Ix\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nhi\n" {
		t.Errorf("after skip:\n%s", got)
	}
	form("permission: -", "skip_permissions: true")
	if got := pick("permission", "plan"); got != "---\nname: Ix\nkind: agent\nbackend: claudecode\npermission: plan\n---\nhi\n" {
		t.Errorf("after plan:\n%s", got)
	}
	form("permission: plan", "skip_permissions: false")
}
