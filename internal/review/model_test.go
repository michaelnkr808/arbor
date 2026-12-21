package review

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func claudeRole(model string) workspace.Role {
	return workspace.Role{Name: "Quick", Kind: workspace.RoleReview, Backend: workspace.BackendClaudeCode, Model: model, Effort: "low"}
}

func codexRole(model string) workspace.Role {
	return workspace.Role{Name: "Deep", Kind: workspace.RoleReview, Backend: workspace.BackendCodex, Model: model, Effort: "high"}
}

// fakeCodex is a codex that logs how it was called and prints a short review.
func fakeCodex(t *testing.T, h *fakeHost) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nif [ \"$1\" = exec ]; then\n" +
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"t1\"}'\n" +
		"echo '{\"type\":\"item.completed\",\"item\":{\"id\":\"i\",\"type\":\"agent_message\",\"text\":\"- bug\"}}'\n" +
		"echo '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}'\nfi\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = bin; return c }
	return log
}

func pickerOn(h *fakeHost, repo string, roles ...workspace.Role) *State {
	rows, choices := providerChoices(h, roles)
	return &State{Phase: Picking, Target: Target{Dir: repo, Branch: "feature", Base: "main"}, Roles: roles, Models: rows, Switch: choices}
}

func TestTheListStartsOnTheRolesOwnModel(t *testing.T) {
	h := newHost()
	claudeList := slices.Clone(keys.ClaudeModels)
	cases := []struct {
		what    string
		role    workspace.Role
		setting string
		want    []string
		start   string
	}{
		{"claude, a listed model", claudeRole("opus"), "", claudeList, "opus"},
		{"claude, a full name goes first", claudeRole("claude-opus-9"), "", append([]string{"claude-opus-9"}, claudeList...), "claude-opus-9"},
		{"claude, no model: the Settings model", claudeRole(""), "haiku", claudeList, "haiku"},
		{"claude, no model, no setting: Arbor's default", claudeRole(""), "", claudeList, keys.DefaultModel(keys.ClaudeCode)},
		{"codex with a model", codexRole("gpt-x"), "", []string{"gpt-x", ""}, "gpt-x"},
		{"codex without one", codexRole(""), "", []string{""}, ""},
	}
	for _, c := range cases {
		h.setting = c.setting
		m := modelRow(h, c.role)
		if !slices.Equal(m.Options, c.want) || m.Model() != c.start || m.Changed() {
			t.Errorf("%s: options %q, on %q, changed %v; want %q on %q", c.what, m.Options, m.Model(), m.Changed(), c.want, c.start)
		}
	}
}

func TestSteppingStopsAtTheEndsAndNotesWhatTheRoleSays(t *testing.T) {
	h := newHost()
	rv := pickerOn(h, "", claudeRole("sonnet"))
	rv.HandleKey(h, key("h"))
	if rv.Models[0].Model() != "sonnet" {
		t.Errorf("h at the left end moved to %q", rv.Models[0].Model())
	}
	for range 10 {
		rv.HandleKey(h, key("l"))
	}
	if last := keys.ClaudeModels[len(keys.ClaudeModels)-1]; rv.Models[0].Model() != last {
		t.Errorf("a held l wrapped or stopped early: %q, want %q", rv.Models[0].Model(), last)
	}
	view := rv.PickerView()
	if row := view.Rows[0]; row.Model != keys.ClaudeModels[len(keys.ClaudeModels)-1] || row.CanRight || !row.CanLeft || row.Note != "(usually sonnet)" {
		t.Errorf("row %+v", row)
	}
	rv.HandleKey(h, key("left"))
	rv.HandleKey(h, key("left"))
	rv.HandleKey(h, key("left"))
	rv.HandleKey(h, key("left"))
	if rv.Models[0].Model() != "sonnet" || rv.PickerView().Rows[0].Note != "" {
		t.Errorf("back on the role's own model: %q, note %q", rv.Models[0].Model(), rv.PickerView().Rows[0].Note)
	}
}

func TestEachRoleKeepsItsOwnChoiceWhileTheCursorMoves(t *testing.T) {
	h := newHost()
	rv := pickerOn(h, "", claudeRole("sonnet"), claudeRole("haiku"))
	rv.HandleKey(h, key("l")) // sonnet -> opus on the first row
	rv.HandleKey(h, key("j"))
	rv.HandleKey(h, key("h")) // haiku -> fable on the second
	rv.HandleKey(h, key("k"))
	if rv.Models[0].Model() != "opus" || rv.Models[1].Model() != "fable" {
		t.Errorf("choices %q %q", rv.Models[0].Model(), rv.Models[1].Model())
	}
}

func TestAChangedChoiceReachesTheClaudeProvider(t *testing.T) {
	for _, c := range []struct {
		keys []string
		want string
	}{
		{nil, "opus"},                      // no key: the role's own model
		{[]string{"l"}, "fable"},           // one step right
		{[]string{"h"}, "sonnet"},          // one step left
		{[]string{"l", "l", "l"}, "haiku"}, // the end of the list: a held key stops there
	} {
		h := newHost()
		repo := newReviewRepo(t)
		h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
		rv := pickerOn(h, repo, claudeRole("opus"))
		for _, k := range c.keys {
			rv.HandleKey(h, key(k))
		}
		cmd, _ := rv.HandleKey(h, key("enter"))
		run(t, cmd)
		if len(h.models) != 1 || h.models[0] != c.want {
			t.Errorf("keys %v: provider models %q, want %q", c.keys, h.models, c.want)
		}
		if rv.Model != ModelWord(c.want) {
			t.Errorf("keys %v: pane model %q", c.keys, rv.Model)
		}
	}
}

// A Claude review always runs on a named model from the list (or the
// identity's own full name), never on "".
func TestAClaudeReviewNeverRunsOnAnEmptyModel(t *testing.T) {
	for _, own := range []string{"", "sonnet", "haiku", "claude-opus-9"} {
		for _, k := range []string{"h", "l"} {
			h := newHost()
			h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
			role := claudeRole(own)
			rv := pickerOn(h, newReviewRepo(t), role)
			list := slices.Clone(rv.Models[0].Options)
			for range 12 {
				rv.HandleKey(h, key(k))
			}
			cmd, _ := rv.HandleKey(h, key("enter"))
			run(t, cmd)
			if len(h.models) != 1 || h.models[0] == "" || !slices.Contains(list, h.models[0]) {
				t.Errorf("role model %q, held %q: provider got %q from list %q", own, k, h.models, list)
			}
		}
	}
}

func TestTheModelTextInThePaneIsCleanedAndShort(t *testing.T) {
	h := newHost()
	h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
	long := "claude-" + strings.Repeat("x", 200)
	rv := pickerOn(h, newReviewRepo(t), claudeRole(long+"\x1b[31m\n"))
	rv.HandleKey(h, key("enter"))
	if strings.ContainsAny(rv.Model, "\x1b\n") || len([]rune(rv.Model)) > MaxModelText+1 || strings.Contains(h.notice, "\x1b") {
		t.Errorf("model %q, notice %q", rv.Model, h.notice)
	}
}

func TestThePostedCommentNamesALongModelInFull(t *testing.T) {
	h := newHost()
	h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
	name := "claude-sonnet-4-5-20250929-experimental-" + strings.Repeat("y", 60)
	rv := pickerOn(h, newReviewRepo(t), claudeRole(name))
	cmd, _ := rv.HandleKey(h, key("enter"))
	done, _ := run(t, cmd).(DoneMsg)
	rv.HandleDone(h, done)
	bin, dir := fakeGH(t)
	h.deps.GH = bin
	run(t, rv.post(h, 42))
	body, _ := os.ReadFile(filepath.Join(dir, "body"))
	if !strings.HasPrefix(string(body), "**Review: Quick ("+name+")**\n\n") {
		t.Errorf("comment %q", body)
	}
}

func TestAChangedChoiceReachesTheCodexCommand(t *testing.T) {
	for _, c := range []struct {
		role     workspace.Role
		keys     []string
		wantM    string // "" for no -m
		wantWord string
	}{
		{codexRole("gpt-x"), nil, "gpt-x", "gpt-x"},
		{codexRole("gpt-x"), []string{"l"}, "", "default"},
		{codexRole("gpt-x"), []string{"l", "h"}, "gpt-x", "gpt-x"},
		{codexRole(""), []string{"l", "h"}, "", "default"},
	} {
		h := newHost()
		log := fakeCodex(t, h)
		rv := pickerOn(h, newReviewRepo(t), c.role)
		for _, k := range c.keys {
			rv.HandleKey(h, key(k))
		}
		cmd, _ := rv.HandleKey(h, key("enter"))
		run(t, cmd)
		data, _ := os.ReadFile(log)
		calls := string(data)
		hasM := strings.Contains(calls, " -m ")
		if c.wantM == "" && hasM || c.wantM != "" && !strings.Contains(calls, "-m "+c.wantM+" ") {
			t.Errorf("%v %v: codex was called %q, want -m %q", c.role.Model, c.keys, calls, c.wantM)
		}
		if !strings.Contains(calls, "model_reasoning_effort=high") {
			t.Errorf("the role's effort was lost: %q", calls)
		}
		if rv.Model != c.wantWord {
			t.Errorf("%v %v: pane model %q, want %q", c.role.Model, c.keys, rv.Model, c.wantWord)
		}
	}
}

// A review started with no choice (the automatic review, arbor check, an
// agent action: Start with no picker, RunOnce) runs the same model as before
// the picker could choose: the role's, else Settings', else Arbor's default.
func TestAReviewStartedWithoutAChoiceRunsTheSameCommandAsBefore(t *testing.T) {
	for _, c := range []struct {
		role    workspace.Role
		setting string
		want    string
	}{
		{claudeRole("opus"), "haiku", "opus"},
		{claudeRole(""), "haiku", "haiku"},
		{claudeRole(""), "", keys.DefaultModel(keys.ClaudeCode)},
		{claudeRole("claude-opus-9"), "", "claude-opus-9"},
	} {
		repo := newReviewRepo(t)
		target := Target{Dir: repo, Branch: "feature", Base: "main"}
		for _, way := range []string{"Start", "RunOnce"} {
			h := newHost()
			h.setting = c.setting
			h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
			if way == "Start" {
				rv := &State{Phase: Picking, Target: target}
				run(t, rv.Start(h, c.role, nil))
			} else if _, err := RunOnce(context.Background(), h, target, c.role); err != nil {
				t.Fatal(err)
			}
			if len(h.models) != 1 || h.models[0] != c.want {
				t.Errorf("%s with role %q, setting %q: model %q, want %q", way, c.role.Model, c.setting, h.models, c.want)
			}
		}
	}
	// Codex: the role's model and effort exactly, no -m for a role with none.
	for _, model := range []string{"gpt-x", ""} {
		for _, way := range []string{"Start", "RunOnce"} {
			h := newHost()
			log := fakeCodex(t, h)
			target := Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}
			if way == "Start" {
				rv := &State{Phase: Picking, Target: target}
				run(t, rv.Start(h, codexRole(model), nil))
			} else if _, err := RunOnce(context.Background(), h, target, codexRole(model)); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(log)
			// the whole command, as it was before the picker could choose
			want := "exec review --json -c sandbox_mode=\"read-only\" -c approval_policy=\"never\" "
			if model != "" {
				want += "-m " + model + " "
			}
			want += "-c model_reasoning_effort=high --base main\n"
			if first, _, _ := strings.Cut(string(data), "delete"); first != want {
				t.Errorf("%s codex role model %q: called %q, want %q", way, model, first, want)
			}

		}
	}
}

func TestTheIdentityFileIsNotWrittenByAChoice(t *testing.T) {
	h := newHost()
	h.ws = workspace.Open(t.TempDir())
	rolesDir := h.ws.RolesDir()
	if err := os.MkdirAll(rolesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(rolesDir, "quick.md")
	const text = "---\nname: Quick\nkind: review\nbackend: claudecode\nmodel: haiku\n---\nBE QUICK\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(file)
	h.provider = &testkit.FakeProvider{Chunks: []string{"- bug"}}
	rv, _ := HandleTarget(h, nil, TargetMsg{Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}})
	if rv == nil {
		t.Fatal("no picker")
	}
	h.models = nil // opening the picker looked at whether Claude Code can run
	rv.HandleKey(h, key("h"))
	cmd, _ := rv.HandleKey(h, key("enter"))
	run(t, cmd)
	if len(h.models) != 1 || h.models[0] != "fable" {
		t.Fatalf("models %q", h.models)
	}
	after, _ := os.Stat(file)
	if now, _ := os.ReadFile(file); string(now) != text || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the identity file changed: %q", now)
	}
	if entries, _ := os.ReadDir(rolesDir); len(entries) != 1 {
		t.Errorf("a file was added to the roles folder: %v", entries)
	}
}

func TestThePaneAndThePostedCommentNameTheModel(t *testing.T) {
	h := newHost()
	h.provider = &testkit.FakeProvider{Chunks: []string{"- bug at f.txt:2"}}
	rv := pickerOn(h, newReviewRepo(t), claudeRole("haiku"))
	rv.HandleKey(h, key("h")) // fable
	cmd, _ := rv.HandleKey(h, key("enter"))
	if pane := rv.Pane(h, 80, 12); !strings.Contains(pane, "Review: Quick · fable") || !strings.Contains(pane, "Reviewing with Quick (fable)") {
		t.Errorf("running pane:\n%s", pane)
	}
	done, _ := run(t, cmd).(DoneMsg)
	rv.HandleDone(h, done)
	if pane := rv.Pane(h, 80, 12); !strings.Contains(pane, "Review: Quick · fable") {
		t.Errorf("shown pane:\n%s", pane)
	}
	bin, dir := fakeGH(t)
	h.deps.GH = bin
	run(t, rv.post(h, 42))
	body, _ := os.ReadFile(filepath.Join(dir, "body"))
	if !strings.HasPrefix(string(body), "**Review: Quick (fable)**\n\n") {
		t.Errorf("comment %q", body)
	}
}

func TestPostedFindingsNotifyNobodyAndStayReadable(t *testing.T) {
	findings := "- @someone and @org/team please look\n- Fixes #12\n```go\nx := 1\n```\n````\n@sneaky\n`````\nbody\n"
	h := newHost()
	rv := &State{Phase: Shown, ID: 3, Role: quick, Findings: findings, Target: Target{Dir: t.TempDir(), Branch: "feature"}}
	bin, dir := fakeGH(t)
	h.deps.GH = bin
	run(t, rv.post(h, 42))
	raw, _ := os.ReadFile(filepath.Join(dir, "body"))
	body := string(raw)
	header, rest, ok := strings.Cut(body, "\n\n")
	if !ok || strings.Contains(header, "@") {
		t.Fatalf("header %q", header)
	}
	lines := strings.Split(strings.TrimRight(rest, "\n"), "\n")
	open := lines[0]
	if !strings.HasPrefix(open, "``````text") {
		t.Fatalf("no fence opens the findings: %q", open)
	}
	fence := strings.TrimSuffix(open, "text")
	if lines[len(lines)-1] != fence {
		t.Fatalf("fence not closed by %q: %q", fence, lines[len(lines)-1])
	}
	for _, l := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(strings.TrimLeft(l, " "), fence) {
			t.Errorf("text closes the fence early: %q", l)
		}
	}
	for _, want := range []string{"@someone and @org/team please look", "x := 1", "@sneaky"} {
		if !strings.Contains(body, want) {
			t.Errorf("findings lost %q:\n%s", want, body)
		}
	}
}

func TestPostedFindingsAreCutAtTheSameLengthAsTheAutomaticReview(t *testing.T) {
	h := newHost()
	long := strings.Repeat("é", MaxFindings+123)
	rv := &State{Phase: Shown, ID: 3, Role: quick, Findings: long, Target: Target{Dir: t.TempDir(), Branch: "feature"}}
	bin, dir := fakeGH(t)
	h.deps.GH = bin
	run(t, rv.post(h, 42))
	raw, _ := os.ReadFile(filepath.Join(dir, "body"))
	if n := len([]rune(string(raw))); n > 65000 || !strings.Contains(string(raw), "(cut: 123 more characters)") {
		t.Errorf("posted %d runes, cut note missing", n)
	}
}
