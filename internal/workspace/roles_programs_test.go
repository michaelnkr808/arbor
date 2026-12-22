package workspace

import (
	"strings"
	"testing"
	"time"
)

func TestAnIdentityNamesAModelAndEffortForEachProgram(t *testing.T) {
	r, err := parseRole("lit.md", "---\nname: Lit\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\nextra_flags: --verbose\nmodel.codex: gpt-5.5\neffort.codex: xhigh\nmodel.opencode: opencode/big-pickle\n---\nYou read papers.\n")
	if err != nil {
		t.Fatal(err)
	}
	own := r.On(BackendClaudeCode)
	if own.Backend != BackendClaudeCode || own.Model != "opus" || own.Effort != "high" || own.Permission != "plan" || own.ExtraFlags != "--verbose" {
		t.Errorf("own program: %+v", own)
	}
	cx := r.On(BackendCodex)
	if cx.Backend != BackendCodex || cx.Model != "gpt-5.5" || cx.Effort != "xhigh" || cx.Permission != "" || cx.ExtraFlags != "" || cx.Prompt != "You read papers." {
		t.Errorf("codex: %+v", cx)
	}
	oc := r.On(BackendOpenCode)
	if oc.Model != "opencode/big-pickle" || oc.Effort != "" || oc.SkipPermissions {
		t.Errorf("opencode: %+v", oc)
	}
	if gk := r.On(BackendGrok); gk.Model != "" || gk.Effort != "" || gk.Permission != "" {
		t.Errorf("grok: %+v", gk)
	}
}

func TestAProgramWithoutALineStartsOnItsOwnModel(t *testing.T) {
	r, err := parseRole("cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nmodel: gpt-5.5\neffort: low\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	if cl := r.On(BackendClaudeCode); cl.Model != "" || cl.Effort != "" {
		t.Errorf("claude: %+v", cl)
	}
	if cx := r.On(BackendCodex); cx.Model != "gpt-5.5" || cx.Effort != "low" {
		t.Errorf("codex: %+v", cx)
	}
}

func TestPerProgramLinesAreCheckedAsAStartOnThatProgram(t *testing.T) {
	head := "---\nname: X\nkind: agent\nbackend: claudecode\n"
	for line, want := range map[string]string{
		"model.grok: grok-4":         "starts on its own model",
		"effort.opencode: high":      "effort doesn't apply to OpenCode",
		"model.cursor: x":            "names no program",
		"effort.codex: enormous":     "is not one of Codex's levels",
		"model.codex: has space":     "not a model name",
		"model.opencode: gpt-5":      "provider/model",
		"model.opencode: a/b#high":   "#variant",
		"model.codex:":               "is empty",
		"effort.claudecode: ultra":   "is not one of Claude Code's levels",
		"model.antigravity: gemini3": "starts on its own model",
	} {
		_, err := parseRole("x.md", head+line+"\n---\n")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", line, err, want)
		}
	}
	if _, err := parseRole("x.md", head+"model.codex: a\nmodel.codex: b\n---\n"); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("twice: %v", err)
	}
	if _, err := parseRole("x.md", "---\nname: X\nkind: review\nbackend: codex\nmodel.codex: gpt-5.5\n---\n"); err == nil {
		t.Error("a review identity took a per-program line")
	}
}

func TestAnAgentIdentityMayNameAnyProgram(t *testing.T) {
	for _, header := range []string{"backend: any\n", ""} {
		r, err := parseRole("a.md", "---\nname: A\nkind: agent\n"+header+"model.codex: gpt-5.5\nextra_flags: --verbose\n---\nHi.\n")
		if err != nil {
			t.Fatalf("%q: %v", header, err)
		}
		if r.Backend != "" || r.ProgramOr(BackendClaudeCode) != BackendClaudeCode || r.ProgramOr(BackendCodex) != BackendCodex || !r.CanDoKind() {
			t.Errorf("%q: %+v", header, r)
		}
		if cx := r.On(BackendCodex); cx.Model != "gpt-5.5" || cx.ExtraFlags != "" {
			t.Errorf("%q codex: %+v", header, cx)
		}
	}
	if _, err := parseRole("a.md", "---\nname: A\nkind: agent\nbackend: any\nmodel: opus\n---\n"); err == nil || !strings.Contains(err.Error(), "for each program") {
		t.Errorf("plain model on any: %v", err)
	}
	if _, err := parseRole("a.md", "---\nname: A\nkind: headless\nbackend: any\n---\n"); err == nil || !strings.Contains(err.Error(), "only an agent identity may name any") {
		t.Errorf("headless any: %v", err)
	}
}

func TestASpecialistMayBeAskedForOnAProgramAndModel(t *testing.T) {
	lit := Role{Name: "Lit", Kind: RoleAgent, Backend: BackendClaudeCode}
	if err := CheckSpecialistOn(lit, BackendCodex, "gpt-5.5"); err != nil {
		t.Errorf("codex: %v", err)
	}
	for _, c := range []struct{ program, model, want string }{
		{"cursor", "", "no program is called"},
		{BackendOpenCode, "", "OpenCode agents are started by the owner only"},
		{BackendCodex, "bad name", "not a model name"},
		{BackendGrok, "grok-4", "starts on its own model"},
	} {
		if err := CheckSpecialistOn(lit, c.program, c.model); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v", c.program, c.model, err)
		}
	}
	oc := Role{Name: "Ox", Kind: RoleAgent, Backend: BackendOpenCode}
	if err := CheckSpecialistOn(oc, BackendCodex, ""); err != nil {
		t.Errorf("an OpenCode identity on Codex: %v", err)
	}
	if err := CheckSpecialistOn(oc, "", ""); err == nil {
		t.Error("an OpenCode identity on its own program was not refused")
	}
}

func TestTheOwnerSeesTheProgramAndModelOfASpecialist(t *testing.T) {
	lit := Role{Name: "Lit", Kind: RoleAgent, Backend: BackendClaudeCode, Model: "opus", Models: map[string]string{BackendCodex: "gpt-5.4"}}
	now := time.Now()
	r := Request{Kind: RequestSpecialist, Craft: "Lit", Created: now}
	if got := requestFacts(r, lit); got != "model opus" {
		t.Errorf("own: %q", got)
	}
	r.Program = BackendCodex
	if got := requestFacts(r, lit); got != "on Codex · model gpt-5.4" {
		t.Errorf("codex: %q", got)
	}
	r.Model = "gpt-5.5"
	if got := requestFacts(r, lit); got != "on Codex · model gpt-5.5" {
		t.Errorf("codex with a model: %q", got)
	}
	r.Program = BackendClaudeCode
	if got := requestFacts(r, Role{Name: "Cx", Kind: RoleAgent, Backend: BackendCodex}); got != "on Claude Code · model gpt-5.5" {
		t.Errorf("a Codex identity on Claude Code: %q", got)
	}
}

func TestAModelOfAnotherProgramsFamilyIsRefused(t *testing.T) {
	for _, c := range []struct{ program, model, want string }{
		{BackendCodex, "opus", "opus is a Claude Code model, not one Codex starts on"},
		{BackendCodex, "claude-opus-5-5", "Claude Code model"},
		{BackendClaudeCode, "gpt-5.5", "gpt-5.5 is a Codex model, not one Claude Code starts on"},
		{BackendCodex, "gpt-5.5", ""},
		{BackendClaudeCode, "opus", ""},
		{BackendClaudeCode, "claude-haiku-4-5", ""},
		{BackendOpenCode, "opencode/big-pickle", ""},
	} {
		got := CheckProgramModel(c.program, c.model)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s on %s: %q, want %q", c.model, c.program, got, c.want)
		}
	}
	lit := Role{Name: "Lit", Kind: RoleAgent, Backend: BackendClaudeCode}
	if err := CheckSpecialistOn(lit, BackendCodex, "opus"); err == nil || !strings.Contains(err.Error(), "not one Codex starts on") {
		t.Errorf("specialist: %v", err)
	}
}
