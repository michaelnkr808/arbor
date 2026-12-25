package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

type answeringHost struct {
	*identityHost
	answers workspace.HelperAnswers
}

func (h *answeringHost) HelperAnswers() workspace.HelperAnswers { return h.answers }

func TestAWorkerIsMadeOnThePageAndFinishedThere(t *testing.T) {
	s, h := identities(t)
	keysPress(s, h, "n")
	if text := detail(s, h); !strings.Contains(text, "4 worker") {
		t.Errorf("not asked:\n%s", text)
	}
	keysPress(s, h, "4")
	for _, r := range "Lit search" {
		keysPress(s, h, string(r))
	}
	keysPress(s, h, "enter")
	roles, problems, _ := h.real.LoadRoles()
	r, ok := workspace.FindRole(roles, "Lit search")
	if !ok || r.Kind != workspace.RoleWorker || r.Backend != "" || !r.WhenLeft() || len(problems) != 0 {
		t.Fatalf("%+v %v", r, problems)
	}
	s.reloadRoles(h, r.File)
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.Name != "Lit search" {
		t.Fatalf("selected %+v", sel)
	}
	if text := detail(s, h); !strings.Contains(text, "when:") && !strings.Contains(text, "When:") {
		t.Errorf("no when line:\n%s", text)
	}
}

func TestAWorkersPageSaysHowEachProgramCallsItAndWhatIsNotUsed(t *testing.T) {
	s, plain := identities(t)
	h := &answeringHost{identityHost: plain}
	writeTo(t, h.real.RolePath("lit.md"), "---\nname: Lit search\nkind: worker\nwhen: finding papers\n---\nFind papers.\n")
	writeTo(t, h.real.RolePath("oc.md"), "---\nname: Oc one\nkind: worker\nwhen: small fixes\nbackend: opencode\nmodel: acme/m1\neffort: high\n---\nFix.\n")
	s.reloadRoles(h, "lit.md")
	if text := detail(s, h); !strings.Contains(text, "Arbor is checking which programs get it as a subagent.") || strings.Contains(text, "arbor:lit-search") {
		t.Errorf("named before Arbor knows:\n%s", text)
	}
	roles, _, _ := h.real.LoadRoles()
	call := func(name string) workspace.HelperAnswer {
		return workspace.HelperAnswer{Calls: map[string]string{"lit.md": name}}
	}
	h.answers = workspace.NewHelperAnswers(roles, map[string]workspace.HelperAnswer{
		"claudecode": {None: "your organization turned it off"}, "codex": call("arbor-lit-search"), "opencode": call("arbor-lit-search"),
		"muse": {Left: map[string]workspace.HelperLeft{"lit.md": {File: "lit.md", Why: "it does not fit"}}},
	})
	text := detail(s, h)
	for _, want := range []string{"finding papers", "arbor-lit-search on Codex and OpenCode", "Not a subagent on Claude Code: your organization turned it off.", "Not a subagent on Muse Code: it does not fit.", "Arbor hasn't built handing your workers to Grok Build or Antigravity"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	s.reloadRoles(h, "oc.md")
	if text := detail(s, h); !strings.Contains(text, "effort high not used on OpenCode") {
		t.Errorf("effort is dropped quietly:\n%s", text)
	}
	groups := ""
	for _, row := range s.RoleRows() {
		groups += row.Text + "\n"
	}
	if !strings.HasPrefix(groups, "Lead\nLit search\nOc one\nCrew worker\n") {
		t.Errorf("rows:\n%s", groups)
	}
}

func TestAWorkersFormHasItsOwnFields(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("lit.md"), "---\nname: Lit search\nkind: worker\nwhen: finding papers\n---\nFind papers.\n")
	s.reloadRoles(h, "lit.md")
	if got := strings.Join(s.formKeys(), " "); got != "name kind when backend model effort prompt_file" {
		t.Errorf("fields %q", got)
	}
	s.reloadRoles(h, "lead.md")
	if got := strings.Join(s.formKeys(), " "); got != strings.Join(workspace.RoleFieldKeys(), " ") || strings.Contains(got, "when") {
		t.Errorf("an agent's fields changed: %q", got)
	}
}
