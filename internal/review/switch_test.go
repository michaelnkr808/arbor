package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func tab(rv *State, h Host) { rv.HandleKey(h, tabKey()) }

func promptRole(r workspace.Role) workspace.Role {
	r.Prompt = "BE STRICT"
	return r
}

func TestTabCyclesTheProviderAndEachProviderHasItsOwnModels(t *testing.T) {
	h := newHost()
	h.settings = map[string]string{keys.ClaudeCode: "haiku", keys.Codex: "gpt-z"}
	fakeCodex(t, h)
	rv := pickerOn(h, newReviewRepo(t), claudeRole("opus"))
	if got := rv.Models[0].Model(); got != "opus" {
		t.Fatalf("start on %q", got)
	}
	tab(rv, h) // to Codex: Settings' model, then default; nothing from the Claude list
	row := rv.Models[0]
	if row.Model() != "gpt-z" || len(row.Options) != 2 || row.Options[1] != "" {
		t.Errorf("codex row %q at %d", row.Options, row.At)
	}
	if note := modelNote(row, rv.Switch[0]); note != "(usually Claude Code, opus)" {
		t.Errorf("note %q", note)
	}
	rv.HandleKey(h, key("l")) // step to default on Codex
	tab(rv, h)                // wraps to Claude Code, which kept its own row
	if rv.Models[0].Model() != "opus" || rv.Switch[0].Switched() {
		t.Errorf("back on Claude Code: %q switched %v", rv.Models[0].Model(), rv.Switch[0].Switched())
	}
	if note := modelNote(rv.Models[0], rv.Switch[0]); note != "" {
		t.Errorf("a role on its own choice has a note %q", note)
	}
}

func TestTheCodexListHasNoRepeatsAndStartsOnTheSettingsModel(t *testing.T) {
	h := newHost()
	h.settings = map[string]string{keys.ClaudeCode: "haiku", keys.Codex: "gpt-x"}
	rv := pickerOn(h, newReviewRepo(t), claudeRole("opus"), codexRole("gpt-x"))
	tab(rv, h)
	if got := rv.Models[0].Options; len(got) != 2 || got[0] != "gpt-x" || got[1] != "" {
		t.Errorf("list %q", got)
	}
	h.settings = map[string]string{keys.ClaudeCode: "haiku"} // none for Codex: Arbor's default, not Claude's
	rv = pickerOn(h, newReviewRepo(t), claudeRole("opus"))
	tab(rv, h)
	if rv.Models[0].Model() != keys.DefaultModel(keys.Codex) {
		t.Errorf("no setting: started on %q", rv.Models[0].Model())
	}
	// a Codex identity's own list is as before; switched to Claude Code it starts on Settings' model
	h.settings = map[string]string{keys.ClaudeCode: "haiku", keys.Codex: "gpt-q"}
	rv = pickerOn(h, newReviewRepo(t), codexRole("gpt-x"))
	if o := rv.Models[0].Options; len(o) != 2 || o[0] != "gpt-x" || o[1] != "" {
		t.Errorf("codex own list %q", o)
	}
	tab(rv, h)
	if rv.Models[0].Model() != "haiku" {
		t.Errorf("claude row started on %q", rv.Models[0].Model())
	}
}

func TestAClaudeIdentitySwitchedToCodexRunsTheCodexReviewWithNoPrompt(t *testing.T) {
	h := newHost()
	h.settings = map[string]string{keys.ClaudeCode: "haiku", keys.Codex: "gpt-y"}
	log := fakeCodex(t, h)
	rv := pickerOn(h, newReviewRepo(t), promptRole(claudeRole("opus"))) // effort low
	tab(rv, h)
	info := strings.Join(rv.PickerView().Info, " | ")
	if !strings.Contains(info, "prompt is not used") || !strings.Contains(info, "Effort: the provider's default") || rv.PickerView().Rows[0].BackendLong != "Claude Code → Codex" {
		t.Errorf("view: info %q backend %q", info, rv.PickerView().Rows[0].BackendLong)
	}
	cmd, _ := rv.HandleKey(h, key("enter"))
	run(t, cmd)
	data, _ := os.ReadFile(log)
	first, _, _ := strings.Cut(string(data), "delete")
	want := "exec review --json -c sandbox_mode=\"read-only\" -c approval_policy=\"never\" -m gpt-y --base main\n"
	if first != want {
		t.Errorf("called %q, want %q", first, want)
	}
	if len(h.models) != 0 {
		t.Errorf("the Claude provider was built: %q", h.models)
	}
	if rv.Provider != "Codex" || rv.Model != "gpt-y" || rv.label(" · ") != "Codex · gpt-y" {
		t.Errorf("provider %q model %q", rv.Provider, rv.Model)
	}
	if strings.Contains(h.notice, "usually") || !strings.Contains(h.notice, "(Codex, gpt-y)") {
		t.Errorf("notice %q", h.notice)
	}
}

func TestACodexIdentitySwitchedToClaudeCodeRunsTheClaudePathWithItsPromptOrTheDefault(t *testing.T) {
	for _, c := range []struct {
		role workspace.Role
		want string
	}{
		{promptRole(codexRole("gpt-x")), "BE STRICT"},
		{codexRole("gpt-x"), defaultPrompt},
	} {
		h := newHost()
		h.settings = map[string]string{keys.ClaudeCode: "haiku", keys.Codex: "gpt-q"}
		fp := &testkit.FakeProvider{Chunks: []string{"- bug"}}
		h.provider = fp
		rv := pickerOn(h, newReviewRepo(t), c.role)
		tab(rv, h)
		info := strings.Join(rv.PickerView().Info, " | ")
		if strings.Contains(info, "prompt") || !strings.Contains(info, "Effort: the provider's default") {
			t.Errorf("notes on Claude Code: %q", info)
		}
		h.models, h.efforts = nil, nil
		cmd, _ := rv.HandleKey(h, key("enter"))
		run(t, cmd)
		if len(h.models) != 1 || h.models[0] != "haiku" {
			t.Errorf("model %q, want the Settings model, not the Codex one", h.models)
		}
		if len(h.efforts) != 1 || h.efforts[0] != "" {
			t.Errorf("effort %q reached Claude Code after a switch (the Codex role has high)", h.efforts)
		}
		if got := fp.Requests[0].System; got != c.want {
			t.Errorf("system prompt %q, want %q", got, c.want)
		}
		if rv.Provider != "Claude Code" {
			t.Errorf("provider %q", rv.Provider)
		}
	}
}

func TestAProviderSwitchDropsTheRolesEffortOnCodex(t *testing.T) {
	h := newHost()
	log := fakeCodex(t, h)
	rv := pickerOn(h, newReviewRepo(t), claudeRole("opus")) // effort low
	tab(rv, h)
	cmd, _ := rv.HandleKey(h, key("enter"))
	run(t, cmd)
	if data, _ := os.ReadFile(log); strings.Contains(string(data), "model_reasoning_effort") {
		t.Errorf("a Claude effort reached Codex: %q", data)
	}
}

func TestNoProviderChoiceRunsTheOldCommandAndKeepsTheHeaderPlain(t *testing.T) {
	h := newHost()
	log := fakeCodex(t, h)
	rv := pickerOn(h, newReviewRepo(t), codexRole("gpt-x"))
	tab(rv, h)
	tab(rv, h) // there and back: no choice
	cmd, _ := rv.HandleKey(h, key("enter"))
	run(t, cmd)
	data, _ := os.ReadFile(log)
	first, _, _ := strings.Cut(string(data), "delete")
	want := "exec review --json -c sandbox_mode=\"read-only\" -c approval_policy=\"never\" -m gpt-x -c model_reasoning_effort=high --base main\n"
	if first != want || rv.Provider != "" || rv.label(" · ") != "gpt-x" {
		t.Errorf("called %q provider %q", first, rv.Provider)
	}
}

func TestTheCommentNamesTheProviderOnlyOnASwitch(t *testing.T) {
	rv := &State{Model: "opus"}
	if rv.label(", ") != "opus" {
		t.Errorf("label %q", rv.label(", "))
	}
	rv.Provider = "Codex"
	if rv.label(", ") != "Codex, opus" {
		t.Errorf("label %q", rv.label(", "))
	}
}

func TestAProviderThatIsNotReadyIsShownAndEnterRefusesIt(t *testing.T) {
	h := newHost()
	h.setting = "haiku"
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = filepath.Join(t.TempDir(), "nothing"); return c }
	rv := pickerOn(h, newReviewRepo(t), claudeRole("opus"))
	tab(rv, h)
	v := rv.PickerView()
	if v.Reason != "no codex" || !v.Rows[0].Bad {
		t.Errorf("reason %q bad %v", v.Reason, v.Rows[0].Bad)
	}
	var reason string
	if cmd := rv.start(h, rv.Roles[0], rv.choice(), &reason); cmd != nil || reason != "no codex" || rv.Phase != Picking {
		t.Errorf("enter did not refuse: reason %q phase %v", reason, rv.Phase)
	}
	cmd, closed := rv.HandleKey(h, key("enter"))
	if cmd != nil || closed || rv.Phase != Picking || h.notice != "no codex" {
		t.Errorf("enter: phase %v notice %q", rv.Phase, h.notice)
	}
	tab(rv, h) // Tab can still leave it
	if rv.Switch[0].Problem != "" {
		t.Errorf("the problem stayed on Claude Code: %q", rv.Switch[0].Problem)
	}

	// and the other way: Claude Code is not installed
	h = newHost()
	fakeCodex(t, h)
	h.provErr = headless.ErrNotInstalled
	rv = pickerOn(h, newReviewRepo(t), codexRole("gpt-x"))
	tab(rv, h)
	if v := rv.PickerView(); v.Reason != "no claude" || !v.Rows[0].Bad {
		t.Errorf("claude reason %q", v.Reason)
	}
	if cmd, _ := rv.HandleKey(h, key("enter")); cmd != nil || h.notice != "no claude" {
		t.Errorf("enter: notice %q", h.notice)
	}
}

func TestTabDoesNothingForARoleThatCannotSwitch(t *testing.T) {
	h := newHost()
	rv := &State{Phase: Picking, Roles: []workspace.Role{quick}} // built by hand: no rows
	tab(rv, h)
	other := workspace.Role{Name: "X", Kind: workspace.RoleReview, Backend: "gemini"}
	rv = pickerOn(h, newReviewRepo(t), other)
	tab(rv, h)
	if rv.Switch[0].Switched() {
		t.Error("a role on another backend switched")
	}
}

func TestTheIdentityFileIsNotWrittenByAProviderSwitch(t *testing.T) {
	h := newHost()
	h.ws = workspace.Open(t.TempDir())
	if err := os.MkdirAll(h.ws.RolesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(h.ws.RolesDir(), "quick.md")
	const text = "---\nname: Quick\nkind: review\nbackend: claudecode\nmodel: haiku\n---\nBE QUICK\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeCodex(t, h)
	rv, _ := HandleTarget(h, nil, TargetMsg{Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}})
	tab(rv, h)
	cmd, _ := rv.HandleKey(h, key("enter"))
	run(t, cmd)
	if now, _ := os.ReadFile(file); string(now) != text {
		t.Errorf("the identity file changed:\n%s", now)
	}
}

// Tab in the picker goes to the picker only: in the findings it is nothing.
func TestTabIsOnlyForTheProviderInThePicker(t *testing.T) {
	h := newHost()
	rv, done := runningReview(t, h)
	rv.HandleDone(h, done)
	rv.HandleKey(h, tabKey())
	if rv.Phase != Shown || rv.Provider != "" {
		t.Errorf("Tab changed the shown review: phase %v provider %q", rv.Phase, rv.Provider)
	}
}

// A role on its own provider that can't run is treated like a switch to it:
// the row is marked from the start, with the same words, and Enter refuses
// visibly (the notice and the red line in the picker).
func TestARoleOnItsOwnProviderThatIsNotInstalledIsMarkedAndRefused(t *testing.T) {
	for _, c := range []struct {
		what string
		role workspace.Role
		want string
		set  func(h *fakeHost, t *testing.T)
	}{
		{"codex", codexRole("gpt-x"), "no codex", func(h *fakeHost, t *testing.T) {
			h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = filepath.Join(t.TempDir(), "nothing"); return c }
		}},
		{"claude", claudeRole("opus"), "no claude", func(h *fakeHost, _ *testing.T) { h.provErr = headless.ErrNotInstalled }},
	} {
		h := newHost()
		c.set(h, t)
		rv := pickerOn(h, newReviewRepo(t), c.role)
		rv.refreshProblem(h) // what opening the picker does
		v := rv.PickerView()
		if v.Reason != c.want || !v.Rows[0].Bad {
			t.Errorf("%s own: reason %q bad %v", c.what, v.Reason, v.Rows[0].Bad)
		}
		h.notice = ""
		cmd, closed := rv.HandleKey(h, key("enter"))
		if cmd != nil || closed || rv.Phase != Picking || h.notice != c.want || rv.PickerView().Reason != c.want {
			t.Errorf("%s own: enter gave notice %q, reason %q, phase %v", c.what, h.notice, rv.PickerView().Reason, rv.Phase)
		}
		// the same words after a round of Tabs that lands on the other provider and back
		tab(rv, h)
		tab(rv, h)
		if rv.PickerView().Reason != c.want {
			t.Errorf("%s own, after Tab and Tab: reason %q", c.what, rv.PickerView().Reason)
		}
	}
}

func TestThePromptIsNotUsedLineShowsOnCodexSwitchedOrOwn(t *testing.T) {
	h := newHost()
	own := pickerOn(h, newReviewRepo(t), promptRole(codexRole("gpt-x")))
	if info := strings.Join(own.PickerView().Info, " | "); !strings.Contains(info, "prompt is not used") || strings.Contains(info, "Effort") {
		t.Errorf("a role on Codex by itself: %q", info)
	}
	tab(own, h) // to Claude Code: the prompt is used
	if info := strings.Join(own.PickerView().Info, " "); strings.Contains(info, "prompt is not used") {
		t.Errorf("on Claude Code: %q", info)
	}
	plain := pickerOn(h, newReviewRepo(t), codexRole("gpt-x")) // no prompt
	if info := plain.PickerView().Info; len(info) != 0 {
		t.Errorf("a role with no prompt: %q", info)
	}
	file := pickerOn(h, newReviewRepo(t), workspace.Role{Name: "F", Kind: workspace.RoleReview, Backend: workspace.BackendCodex, PromptFile: "p.md"})
	if info := strings.Join(file.PickerView().Info, " "); !strings.Contains(info, "prompt is not used") {
		t.Errorf("a prompt file: %q", info)
	}
}
