package settingsview

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type listsHost struct{ *identityHost }

func (h listsHost) RoleLists(k programs.Kind) func() RoleLists {
	return func() RoleLists {
		return RoleLists{
			Models:  []RoleModel{{Value: "m-1", Name: "Model One", Detail: "--model m-1"}, {Value: "m-2", Name: "Model Two"}},
			Efforts: map[string][]string{"": nil, "m-1": {"low", "high"}, "m-2": {"max"}},
			Status:  "list of " + k.Name,
		}
	}
}

func TestTheEditorOffersTheProgramsOwnListAndLevels(t *testing.T) {
	for _, id := range []string{programs.IDGrok, programs.IDAntigravity, programs.IDMuse, programs.IDCodex} {
		t.Run(id, func(t *testing.T) {
			s, base := identities(t)
			h := listsHost{base}
			writeTo(t, base.real.RolePath("fx.md"), "---\nname: Fx\nkind: agent\nbackend: "+id+"\nmodel: m-1\n---\nHi.\n")
			s.reloadRoles(h, "fx.md")
			s.page.roles.mode, s.page.roles.formRow = RoleForm, 3
			cmd := s.beginFieldEdit(h)
			if cmd == nil || !strings.Contains(detail(s, h), "loading "+programs.ByID(id).Name+"'s models…") {
				t.Fatalf("no list read:\n%s", detail(s, h))
			}
			s.Update(h, cmd())
			if got := s.page.roles.choices; !slices.Equal(got, []string{noneChoice, "m-1", "m-2", typeChoice}) || got[s.page.roles.pickAt] != "m-1" {
				t.Errorf("models %v at %d", got, s.page.roles.pickAt)
			}
			if text := detail(s, h); !strings.Contains(text, "Model Two") || !strings.Contains(text, "list of ") {
				t.Errorf("pop-up:\n%s", text)
			}
			keysPress(s, h, "esc")
			s.page.roles.formRow = 4
			s.beginFieldEdit(h)
			if got := s.page.roles.choices; !slices.Equal(got, []string{noneChoice, "low", "high"}) {
				t.Errorf("levels %v", got)
			}
		})
	}
}
