package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAReplacingWorkersPageSaysWhatHappensOnEachProgram(t *testing.T) {
	s, plain := identities(t)
	h := &answeringHost{identityHost: plain}
	writeTo(t, h.real.RolePath("mine.md"), "---\nname: Mine\nkind: worker\nwhen: any task\nreplaces: own\n---\nDo it.\n")
	writeTo(t, h.real.RolePath("off.md"), "---\nname: Kept one\nkind: worker\nwhen: any task\nreplaces: off\n---\nDo it.\n")
	roles, _, _ := h.real.LoadRoles()
	native := func(name string) workspace.HelperAnswer {
		return workspace.HelperAnswer{Calls: map[string]string{"mine.md": name}}
	}
	h.answers = workspace.NewHelperAnswers(roles, map[string]workspace.HelperAnswer{
		"claudecode": native("general-purpose"), "codex": native("default and worker"), "opencode": native("general"),
		"muse": {Kept: []workspace.HelperLeft{{File: "mine.md", Worker: "Mine", Native: []string{"general-purpose"}, Own: "/h/x.md"}}},
	})
	s.reloadRoles(h, "mine.md")
	text := strings.Join(strings.Fields(detail(s, h)), " ")
	for _, want := range []string{"In place of:", "default and worker on Codex", "On Muse Code, Arbor hands over nothing as general-purpose: you have your own (/h/x.md)", "Grok Build keeps its own worker", "Antigravity keeps its own worker", "stays a full copy"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	s.reloadRoles(h, "off.md")
	if text := strings.Join(strings.Fields(detail(s, h)), " "); !strings.Contains(text, "It is off: each program uses its own worker") || strings.Contains(text, "In place of:") {
		t.Errorf("%s", text)
	}
}
