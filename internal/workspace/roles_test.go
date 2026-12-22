package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRole puts a role file in the workspace's roles folder.
func writeRole(t *testing.T, w *Workspace, file, text string) {
	t.Helper()
	if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.RolePath(file), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRoleLoadsEveryField(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "sec.md", "---\nname: Security reviewer\nkind: review\nbackend: codex\nmodel: gpt-5\neffort: high\npermission: plan\n---\nLook for injection bugs.\n")
	writeRole(t, w, "lead2.md", "---\nkind: agent\nbackend: claudecode\nskip_permissions: true\nprompt_file: ~/p.md\n---\n")
	roles, problems, err := w.LoadRoles()
	if err != nil || len(problems) != 0 {
		t.Fatalf("err %v problems %v", err, problems)
	}
	if len(roles) != 2 {
		t.Fatalf("roles = %+v", roles)
	}
	lead, sec := roles[0], roles[1] // file order: lead2.md, sec.md
	if lead.Name != "lead2" || lead.Kind != RoleAgent || !lead.SkipPermissions || lead.PromptFile != "~/p.md" {
		t.Errorf("lead = %+v", lead)
	}
	if sec.Name != "Security reviewer" || sec.Kind != RoleReview || sec.Backend != BackendCodex ||
		sec.Model != "gpt-5" || sec.Effort != "high" || sec.Permission != "plan" || sec.Prompt != "Look for injection bugs." {
		t.Errorf("sec = %+v", sec)
	}
}

func TestRoleProblemsAreListedAndGoodRolesStillLoad(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "good.md", "---\nkind: headless\nbackend: claudecode\n---\nhi\n")
	cases := map[string]struct{ text, want string }{
		"nokind.md":    {"---\nbackend: codex\n---\n", "kind is required"},
		"badkind.md":   {"---\nkind: chat\nbackend: codex\n---\n", "is not agent, headless or review"},
		"nobackend.md": {"---\nkind: review\n---\n", "backend is required"},
		"badback.md":   {"---\nkind: agent\nbackend: bing\n---\n", `backend "bing" is not one of`},
		"noheader.md":  {"just text", "must start with a --- header"},
		"unknown.md":   {"---\nkind: agent\nbackend: codex\nflavor: x\n---\n", `unknown header key "flavor"`},
		"bypass.md":    {"---\nkind: agent\nbackend: claudecode\npermission: bypassPermissions\n---\n", "bypassPermissions is not allowed"},
		"skiphead.md":  {"---\nkind: headless\nbackend: claudecode\nskip_permissions: true\n---\n", "skip_permissions only applies to kind: agent"},
		"emptypf.md":   {"---\nkind: agent\nbackend: claudecode\nprompt_file:\n---\n", "prompt_file is empty"},
	}
	for file, c := range cases {
		writeRole(t, w, file, c.text)
	}
	roles, problems, err := w.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0].File != "good.md" {
		t.Errorf("roles = %+v", roles)
	}
	got := map[string]string{}
	for _, p := range problems {
		got[p.File] = p.Reason
	}
	for file, c := range cases {
		if !strings.Contains(got[file], c.want) {
			t.Errorf("%s: reason %q, want it to contain %q", file, got[file], c.want)
		}
	}
}

// A role may have both a prompt_file and text after the header: it is a
// variant, and loads with both kept.
func TestRoleBodyAndPromptFileTogetherLoadsAsAVariant(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "pf.txt", "x")
	writeRole(t, w, "both.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: pf.txt\n---\nA body as well.\n")
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 || len(roles) != 1 {
		t.Fatalf("roles %+v problems %+v", roles, problems)
	}
	if roles[0].PromptFile != filepath.Join(w.RolesDir(), "pf.txt") || roles[0].Prompt != "A body as well." {
		t.Errorf("role = %+v", roles[0])
	}
}

// The generated prompt is the base file, a blank line, then the role's own
// text; it is rebuilt each time, so an edit to the base file shows up.
func TestVariantPromptIsBasePlusBlankLinePlusBodyAndFollowsTheBase(t *testing.T) {
	w := newWS(t)
	base := filepath.Join(t.TempDir(), "base.md")
	if err := os.WriteFile(base, []byte("Base line one.\nBase line two.\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeRole(t, w, "v.md", "---\nname: V\nkind: agent\nbackend: claudecode\nprompt_file: "+base+"\n---\nMy own lines.\n")
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 || len(roles) != 1 {
		t.Fatalf("roles %+v problems %+v", roles, problems)
	}
	path, err := w.RoleVariantPromptPath(roles[0], base, true)
	if err != nil || path != w.RolePromptCopy("v.md") {
		t.Fatalf("path %q err %v", path, err)
	}
	got, _ := os.ReadFile(path)
	if want := "Base line one.\nBase line two.\n\nMy own lines.\n"; string(got) != want {
		t.Errorf("prompt = %q, want %q", got, want)
	}
	// Edit the base and start again: the change shows up.
	if err := os.WriteFile(base, []byte("A new base.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RoleVariantPromptPath(roles[0], base, true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if want := "A new base.\n\nMy own lines.\n"; string(got) != want {
		t.Errorf("after editing the base: prompt = %q, want %q", got, want)
	}
	// A dry run writes nothing new.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if p, err := w.RoleVariantPromptPath(roles[0], base, false); err != nil || p != path {
		t.Fatalf("dry run: %q %v", p, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a dry run wrote the file")
	}
}

// A file-only role still gets its prompt_file untouched; a body-only role still
// gets the plain copy of its body.
func TestFileOnlyAndBodyOnlyRolesAreUnchangedByVariants(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "pf.txt", "x")
	writeRole(t, w, "file.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: pf.txt\n---\n")
	writeRole(t, w, "body.md", "---\nkind: agent\nbackend: claudecode\n---\nJust a body.\n")
	roles, _, _ := w.LoadRoles() // file order: body.md, file.md
	if p, err := w.RolePromptPath(roles[1], true); err != nil || p != filepath.Join(w.RolesDir(), "pf.txt") {
		t.Errorf("file-only: %q %v", p, err)
	}
	p, err := w.RolePromptPath(roles[0], true)
	if err != nil || p != w.RolePromptCopy("body.md") {
		t.Fatalf("body-only: %q %v", p, err)
	}
	if got, _ := os.ReadFile(p); string(got) != "Just a body.\n" {
		t.Errorf("body copy = %q", got)
	}
}

func TestCreateRoleVariantKeepsTheHeaderAndAddsAPlaceholder(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\nskip_permissions: true\n# a comment\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	if err := w.CreateRoleVariant("lead.md", "research-lead.md", "Research lead"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.RolePath("research-lead.md"))
	want := "---\nname: Research lead\nvariant_of: Lead\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\nskip_permissions: true\nprompt_file: ~/.claude/lead-prompt.md\n---\n" + RoleVariantPlaceholder + "\n"
	if string(data) != want {
		t.Errorf("variant =\n%s\nwant\n%s", data, want)
	}
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 || len(roles) != 2 {
		t.Fatalf("roles %+v problems %+v", roles, problems)
	}
	v, _ := FindRole(roles, "research lead")
	if v.Kind != RoleAgent || v.Model != "opus" || v.Effort != "high" || v.Permission != "plan" || !v.SkipPermissions ||
		v.PromptFile != "~/.claude/lead-prompt.md" || v.Prompt != RoleVariantPlaceholder {
		t.Errorf("variant = %+v", v)
	}
}

func TestCreateRoleVariantOfABodyOnlyRoleCopiesTheBody(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "rev.md", "---\nname: Rev\nkind: review\nbackend: codex\n---\nLook hard.\nSecond line.\n")
	if err := w.CreateRoleVariant("rev.md", "rev2.md", "Rev two"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.RolePath("rev2.md"))
	if want := "---\nname: Rev two\nvariant_of: Rev\nkind: review\nbackend: codex\n---\nLook hard.\nSecond line.\n"; string(data) != want {
		t.Errorf("variant =\n%s\nwant\n%s", data, want)
	}
}

func TestCreateRoleVariantRefusesATakenNameOrFile(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/p.md\n---\n")
	writeRole(t, w, "other.md", "---\nname: Other\nkind: agent\nbackend: claudecode\nprompt_file: ~/p.md\n---\n")
	// The same name as a role (ignoring case), in a file name that is free.
	if err := w.CreateRoleVariant("lead.md", "lead-two.md", "LEAD"); !errors.Is(err, ErrRoleNameTaken) {
		t.Errorf("same name: err = %v", err)
	}
	// A new name whose file name is taken.
	if err := w.CreateRoleVariant("lead.md", "other.md", "Another"); !errors.Is(err, ErrRoleExists) {
		t.Errorf("same file: err = %v", err)
	}
	if data, _ := os.ReadFile(w.RolePath("other.md")); !strings.Contains(string(data), "name: Other") {
		t.Error("an existing role was replaced")
	}
	// A role that can't load is not a base.
	writeRole(t, w, "bad.md", "no header")
	if err := w.CreateRoleVariant("bad.md", "bad2.md", "Bad two"); err == nil {
		t.Error("a broken role was used as a base")
	}
}

func TestCombinePromptLeavesNoStrayBlankLines(t *testing.T) {
	for _, c := range []struct{ base, extra, want string }{
		{"base", "extra", "base\n\nextra\n"},
		{"base\n\n\n", "\nextra\n\n", "base\n\nextra\n"},
		{"", "extra", "extra\n"},
		{"base\r\n", "extra", "base\n\nextra\n"},
	} {
		if got := CombinePrompt(c.base, c.extra); got != c.want {
			t.Errorf("CombinePrompt(%q, %q) = %q, want %q", c.base, c.extra, got, c.want)
		}
	}
}

// A relative prompt_file is checked at load. A ~ or absolute
// one is only checked when the role starts, so the role still loads.
func TestRelativePromptFileMustExistAtLoadButOthersAreLeftToStartTime(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "rel.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: nope.md\n---\n")
	writeRole(t, w, "tilde.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: ~/nope.md\n---\n")
	writeRole(t, w, "abs.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: /no/such/file.md\n---\n")
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 1 || problems[0].File != "rel.md" || !strings.Contains(problems[0].Reason, "was not found") {
		t.Fatalf("problems = %+v", problems)
	}
	if len(roles) != 2 || roles[0].PromptFile != "/no/such/file.md" || roles[1].PromptFile != "~/nope.md" {
		t.Errorf("roles = %+v", roles)
	}
}

func TestRolePromptFileRelativeIsAgainstTheRolesFolder(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "p.txt", "the prompt")
	writeRole(t, w, "r.md", "---\nkind: agent\nbackend: claudecode\nprompt_file: p.txt\n---\n")
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 || len(roles) != 1 || roles[0].PromptFile != w.RolePath("p.txt") {
		t.Errorf("roles %+v problems %+v", roles, problems)
	}
}

func TestRoleNamesMustBeUnique(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "a.md", "---\nname: Same\nkind: agent\nbackend: claudecode\n---\n")
	writeRole(t, w, "b.md", "---\nname: same\nkind: agent\nbackend: claudecode\n---\n")
	roles, problems, _ := w.LoadRoles()
	if len(roles) != 1 || len(problems) != 1 || problems[0].File != "b.md" || !strings.Contains(problems[0].Reason, "already used by a.md") {
		t.Errorf("roles %+v problems %+v", roles, problems)
	}
}

func TestNoRolesFolderIsNotAnError(t *testing.T) {
	roles, problems, err := newWS(t).LoadRoles()
	if err != nil || roles != nil || problems != nil {
		t.Errorf("%v %v %v", roles, problems, err)
	}
}

func TestCapabilitiesTable(t *testing.T) {
	type caps struct{ agent, headless, review bool }
	want := map[string]caps{
		"claudecode": {true, true, true},
		"codex":      {true, true, true},
		"opencode":   {true, true, true},
		"anthropic":  {false, false, false},
		"openrouter": {false, false, false},
		"custom":     {false, false, false},
		"gemini":     {false, false, false},
		"nonsense":   {false, false, false},
		"":           {false, false, false},
	}
	for backend, w := range want {
		a, h, r := Capabilities(backend)
		if (caps{a, h, r}) != w {
			t.Errorf("%q: got %v %v %v, want %+v", backend, a, h, r, w)
		}
	}
	if CanDo("anthropic", RoleHeadless) || !CanDo("codex", RoleHeadless) || CanDo("claudecode", "dance") {
		t.Error("CanDo disagrees with the table")
	}
	for _, b := range Backends {
		if _, h, _ := Capabilities(b); !h {
			t.Errorf("known backend %q cannot do headless", b)
		}
	}
}

func TestBuiltInRolesLoadAndAreWrittenOnce(t *testing.T) {
	w := newWS(t)
	home := t.TempDir()
	lead := filepath.Join(home, "my-lead.md")
	if err := os.WriteFile(lead, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	wrote, err := w.WriteRoleExamples(lead)
	if err != nil || !wrote {
		t.Fatalf("first write: %v %v", wrote, err)
	}
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	byName := map[string]Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	check := func(name string, kind RoleKind, backend, model string) {
		t.Helper()
		r, ok := byName[name]
		if !ok || r.Kind != kind || r.Backend != backend || r.Model != model {
			t.Errorf("%s = %+v", name, r)
		}
	}
	check("Lead", RoleAgent, "claudecode", "")
	check("Worker", RoleHeadless, "claudecode", "sonnet")
	check("Reviewer", RoleReview, "codex", "")
	check("Fold", RoleHeadless, "claudecode", "haiku")
	if byName["Lead"].PromptFile != lead {
		t.Errorf("Lead prompt file = %q, want the configured %q", byName["Lead"].PromptFile, lead)
	}

	// A deleted built-in stays deleted.
	if err := os.Remove(w.RolePath("fold.md")); err != nil {
		t.Fatal(err)
	}
	wrote, err = w.WriteRoleExamples(lead)
	if err != nil || wrote {
		t.Errorf("second write: %v %v", wrote, err)
	}
	if _, err := os.Stat(w.RolePath("fold.md")); !os.IsNotExist(err) {
		t.Error("a deleted built-in role came back")
	}
}

func TestEditedBuiltInRoleIsNotOverwritten(t *testing.T) {
	w := newWS(t)
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	writeRole(t, w, "worker.md", "---\nname: Worker\nkind: headless\nbackend: codex\n---\nmine\n")
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.RolePath("worker.md"))
	if !strings.Contains(string(data), "mine") {
		t.Errorf("worker.md was overwritten: %s", data)
	}
}

func TestBuiltInRoleAddedLaterAppearsViaTheExamplesList(t *testing.T) {
	w := newWS(t)
	// An older Arbor offered only Lead and Worker.
	writeRole(t, w, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\n---\n")
	writeRole(t, w, "worker.md", "---\nname: Worker\nkind: headless\nbackend: claudecode\n---\n")
	writeRole(t, w, examplesFile, "lead.md\nworker.md\n")
	wrote, err := w.WriteRoleExamples("")
	if err != nil || !wrote {
		t.Fatalf("%v %v", wrote, err)
	}
	for _, file := range []string{"reviewer.md", "fold.md"} {
		if _, err := os.Stat(w.RolePath(file)); err != nil {
			t.Errorf("%s was not added: %v", file, err)
		}
	}
	list, _ := os.ReadFile(w.RolePath(examplesFile))
	if got := strings.Fields(string(list)); len(got) != 4 {
		t.Errorf("examples list = %q", list)
	}
}

func TestExistingFileWithABuiltInNameIsKept(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", "---\nname: Mine\nkind: agent\nbackend: claudecode\n---\n")
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.RolePath("lead.md"))
	if !strings.Contains(string(data), "name: Mine") {
		t.Errorf("lead.md was overwritten: %s", data)
	}
}

func TestAgentTemplateCarriesThePlaceholder(t *testing.T) {
	r, err := parseRole("t.md", RoleTemplate("Test", RoleAgent))
	if err != nil || !strings.HasPrefix(r.Prompt, RolePlaceholder) {
		t.Errorf("template prompt = %q, %v", r.Prompt, err)
	}
}

func TestDeleteRoleRemovesItsPromptCopy(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "a.md", "---\nname: A\nkind: agent\nbackend: claudecode\n---\nbody\n")
	roles, _, _ := w.LoadRoles()
	path, err := w.RolePromptPath(roles[0], true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("copy not written")
	}
	if err := w.DeleteRole("a.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the prompt copy was left behind")
	}
}

func TestRolePromptPathDryRunWritesNothing(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "a.md", "---\nname: A\nkind: agent\nbackend: claudecode\n---\nbody\n")
	roles, _, _ := w.LoadRoles()
	path, err := w.RolePromptPath(roles[0], false)
	if err != nil || path != w.RolePromptCopy("a.md") {
		t.Fatalf("path %q err %v", path, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a dry run wrote the copy")
	}
}

func TestRoleTemplatesLoad(t *testing.T) {
	for _, kind := range RoleKinds {
		r, err := parseRole("t.md", RoleTemplate("Test", kind))
		if err != nil || r.Kind != kind || r.Name != "Test" {
			t.Errorf("%s template: %+v %v", kind, r, err)
		}
	}
}

// An identity can carry default extra flags for claude (extra_flags): only
// an agent identity of Claude Code, and never an empty line.
func TestRoleExtraFlags(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "a.md", "---\nname: A\nkind: agent\nbackend: claudecode\nextra_flags: --verbose --add-dir '/tmp/x y'\n---\nhi\n")
	writeRole(t, w, "b.md", "---\nname: B\nkind: headless\nbackend: claudecode\nextra_flags: --verbose\n---\nhi\n")
	writeRole(t, w, "c.md", "---\nname: C\nkind: agent\nbackend: codex\nextra_flags: --verbose\n---\nhi\n")
	writeRole(t, w, "d.md", "---\nname: D\nkind: agent\nbackend: claudecode\nextra_flags:\n---\nhi\n")
	roles, problems, err := w.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0].ExtraFlags != "--verbose --add-dir '/tmp/x y'" {
		t.Errorf("roles = %+v", roles)
	}
	if len(problems) != 3 {
		t.Fatalf("problems = %+v, want b, c and d refused", problems)
	}
	for _, p := range problems {
		if !strings.Contains(p.Reason, "extra_flags") {
			t.Errorf("%s: %q does not name extra_flags", p.File, p.Reason)
		}
	}
}

// An identity a lead proposes can't carry extra flags: only the owner adds
// flags to an identity.
func TestProposedCraftCannotCarryExtraFlags(t *testing.T) {
	w := newWS(t)
	_, _, err := w.checkCraftFile("Tester", []byte("---\nname: Tester\nkind: agent\nbackend: claudecode\nextra_flags: --allowedTools Bash\n---\nTest things.\n"))
	if err == nil || !strings.Contains(err.Error(), "extra_flags") {
		t.Errorf("err = %v, want the extra_flags refusal", err)
	}
}
