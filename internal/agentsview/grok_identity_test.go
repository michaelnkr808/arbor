package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func grokIdentityRig(t *testing.T, skip bool) (*startRig, string) {
	t.Helper()
	r := grokPickerRig(t, true)
	prompt := filepath.Join(t.TempDir(), "gx.md")
	if err := os.WriteFile(prompt, []byte("You are Gx.\n\nRead the brief first.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "grok", PromptFile: prompt, SkipPermissions: skip}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok, SkipPermissions: skip}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	return r, prompt
}

func TestAGrokIdentityStartsGrokBuildWithOnlyItsPromptAsTheArgument(t *testing.T) {
	r, prompt := grokIdentityRig(t, false)
	if got := r.s.agents.Picker.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: Grok Build" {
		t.Errorf("program line %q", got)
	}
	o := r.startNamed(t, "gk")
	if o.Program != "grok" || o.PromptFile != "" || o.Model != "" || len(o.ExtraFlags) != 0 || o.SkipPermissions || len(o.ExtraEnv) != 0 {
		t.Errorf("options %+v", o)
	}
	if !slices.Equal(o.Args, []string{"You are Gx.\n\nRead the brief first."}) {
		t.Errorf("args %q", o.Args)
	}
	if _, err := os.Stat(prompt); err != nil {
		t.Errorf("the identity's prompt file is gone: %v", err)
	}
	if st := r.s.agents.Started["gk"]; st.Program != "grok" {
		t.Errorf("started %+v", st)
	}
	if strings.Contains(r.h.notice, "start of its identity's prompt") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAGrokIdentityTakesThePickersSkipChoice(t *testing.T) {
	r, _ := grokIdentityRig(t, false)
	press(r.s, "tab")
	if d := r.s.pickerView().Choices[lineIndex(t, r.s, "Command")].Detail; d != "grok --always-approve …" {
		t.Errorf("command %q", d)
	}
	if o := r.startNamed(t, "gk"); !o.SkipPermissions || len(o.Args) != 1 {
		t.Errorf("options %+v", o)
	}
}

func TestAGrokIdentityGetsNoFirstMessage(t *testing.T) {
	prompt := filepath.Join(t.TempDir(), "gx.md")
	if err := os.WriteFile(prompt, []byte("You are Gx.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := tmuxdesk.StartOptions{Program: "grok", PromptFile: prompt}
	first, cut, problem := takeCodexPrompt(&o)
	if first != "" || cut || problem != "" || o.PromptFile != "" || !slices.Equal(o.Args, []string{"You are Gx."}) {
		t.Errorf("first %q cut %v problem %q options %+v", first, cut, problem, o)
	}
	if notice := StartedNotice(AgentStartedMsg{Name: "gk", PromptCut: true}); !strings.Contains(notice, "only the start of its identity's prompt") {
		t.Errorf("cut notice %q", notice)
	}
}

func TestAGrokIdentityRefusesFlagsAndOffersModelsAndEfforts(t *testing.T) {
	r, _ := grokIdentityRig(t, false)
	s, p := r.s, r.s.agents.Picker
	s.openFlagsBox(p)
	if p.Menu != nil || !strings.Contains(r.h.notice, "is a Grok Build identity: extra flags are for Claude Code agents only") {
		t.Errorf("flags box %v notice %q", p.Menu != nil, r.h.notice)
	}
	for kind, want := range map[ChoiceKind]string{choiceModel: otherModelLabel, choiceEffort: "max"} {
		s.openMenu(p, kind)
		if p.Menu == nil || len(p.Menu.items) < 2 || p.Menu.items[0].name != "default" || p.Menu.items[len(p.Menu.items)-1].name != want {
			t.Errorf("menu %d %+v", kind, p.Menu)
		}
		p.Menu = nil
	}
	p.Flags = "--verbose"
	s.syncPicker(p)
	r.s.agents.Picker.Cursor = 0
	c := p.Choices[0]
	c.Kind = choiceRole
	c.Role = p.Identity.Role
	if _, why := s.agentOptions(c, "gk"); !strings.Contains(why, "Extra flags are for Claude Code agents only") {
		t.Errorf("flags start %q", why)
	}
}
