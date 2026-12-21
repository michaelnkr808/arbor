package app

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Tokensave: the start picker's model choice, and the
// Identity, Model and Effort pop-ups that shape the default row.

// withSettings gives the test model these settings and opens the picker (c) with
// the full list showing.
func withSettings(t *testing.T, e *deskEnv, set keys.Settings) {
	t.Helper()
	e.m.keys = newKeySetup(&settingsview.State{Settings: set})
	pressC(e.m)
	if !e.m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", e.m.notice)
	}
	openMore(e.m)
}

// startFromDefaultRow presses Enter on the default row, names the session and
// returns the tmux call that started it.
func startFromDefaultRow(t *testing.T, e *deskEnv, session string) string {
	t.Helper()
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, session))
	if started.Err != nil {
		t.Fatal(started.Err)
	}
	_, next := e.m.Update(started)
	feed(e.m, next)
	return strings.Join(e.tmuxCallsNamed(t, "new-session")[0], " ")
}

// defaultRow is the label of the picker's first row.
func defaultRow(m *Model) string { return m.agents.PickerView().Choices[0].Name }

// startPlainWithSetting is a start from the default row on a model whose Agent
// model setting is set, and returns the default row's label too.
func startPlainWithSetting(t *testing.T, setting string) (label, args string) {
	t.Helper()
	e := newDeskEnv(t)
	set := keys.DefaultSettings()
	set.AgentModel = setting
	withSettings(t, e, set)
	label = defaultRow(e.m)
	return label, startFromDefaultRow(t, e, "plain-one")
}

func TestAgentModelSettingStartsThePickerAndShowsOnTheDefaultRow(t *testing.T) {
	label, args := startPlainWithSetting(t, "opus")
	// (the team lines add a prompt file after the model: agents_team.go)
	if !strings.Contains(label, "opus") || !strings.Contains(args+" ", " --model opus ") {
		t.Errorf("opus: label %q, tmux %s", label, args)
	}
	label, args = startPlainWithSetting(t, keys.AgentModelDefault)
	if !strings.Contains(label, "default") || strings.Contains(args, "--model") {
		t.Errorf("default: label %q, tmux %s (no --model wanted)", label, args)
	}
	label, _ = startPlainWithSetting(t, "sonnet")
	if !strings.HasPrefix(label, "Claude Code · sonnet · ") {
		t.Errorf("label %q", label)
	}
	// a full name saved in settings works the same
	label, args = startPlainWithSetting(t, "claude-opus-4-1")
	if !strings.Contains(label, "claude-opus-4-1") || !strings.Contains(args+" ", " --model claude-opus-4-1 ") {
		t.Errorf("full name: label %q, tmux %s", label, args)
	}
}

// startPlainPicking opens the picker, picks a model in the Model pop-up (when
// model is not empty) and an effort in the Effort pop-up (when effort is not
// empty), starts the default row and returns the tmux call.
func startPlainPicking(t *testing.T, model, effort string) string {
	t.Helper()
	e := newDeskEnv(t)
	pressC(e.m)
	if !e.m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", e.m.notice)
	}
	openMore(e.m)
	if model != "" {
		if note := menuPick(t, e.m, "Model", model); note != "" || menuView(e.m) != nil {
			t.Fatalf("picking the model %q: note %q, pop-up open %v", model, note, menuView(e.m) != nil)
		}
	}
	if effort != "" {
		if note := menuPick(t, e.m, "Effort", effort); note != "" || menuView(e.m) != nil {
			t.Fatalf("picking the effort %q: note %q, pop-up open %v", effort, note, menuView(e.m) != nil)
		}
	}
	return startFromDefaultRow(t, e, "plain-one")
}

func TestPickerStartsOnSonnetByDefault(t *testing.T) {
	if args := startPlainPicking(t, "", ""); !strings.HasSuffix(args, "--model sonnet --name plain-one") || strings.Contains(args, "--effort") {
		t.Errorf("tmux call = %s, want it to end with --model sonnet --name plain-one and have no --effort", args)
	}
}

func TestPickerModelPopupChangesTheModelOfTheStart(t *testing.T) {
	for _, model := range []string{"opus", "fable", "haiku", "sonnet"} {
		if args := startPlainPicking(t, model, ""); !strings.HasSuffix(args, "--model "+model+" --name plain-one") {
			t.Errorf("%s: %s", model, args)
		}
	}
	// "default" is Claude Code's own: no --model at all
	if args := startPlainPicking(t, "default", ""); strings.Contains(args, "--model") {
		t.Errorf("Claude Code's own model still passed --model: %s", args)
	}
}

func TestPickerEffortPopupPutsTheFlagOnAClaudeAgent(t *testing.T) {
	for _, level := range keys.AgentEffortLevels {
		if args := startPlainPicking(t, "", level); !strings.HasSuffix(args, "--effort "+level) {
			t.Errorf("%s: %s", level, args)
		}
	}
	if args := startPlainPicking(t, "", "default"); strings.Contains(args, "--effort") {
		t.Errorf("default effort still passed a flag: %s", args)
	}
}

func TestModelAndEffortPopupsListTheirChoices(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	openMore(e.m)
	pickerLine(t, e.m, "Model")
	press(e.m, "enter")
	if got, want := menuNames(t, e.m), []string{"sonnet", "opus", "fable", "haiku", "default", "other…"}; !slices.Equal(got, want) {
		t.Errorf("models = %v, want %v", got, want)
	}
	press(e.m, "esc")
	pickerLine(t, e.m, "Effort")
	press(e.m, "enter")
	if got, want := menuNames(t, e.m), []string{"default", "low", "medium", "high", "xhigh", "max"}; !slices.Equal(got, want) {
		t.Errorf("efforts = %v, want %v", got, want)
	}
}

func TestEscInAPopupLeavesEverythingAsItWas(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nmodel: opus\n---\nBe a lead.\n")
	pressC(e.m)
	openMore(e.m)
	before := pickerLabels(e.m)
	rowBefore := defaultRow(e.m)
	for _, line := range []string{"Identity", "Model", "Effort"} {
		pickerLine(t, e.m, line)
		press(e.m, "enter")
		if menuView(e.m) == nil {
			t.Fatalf("Enter on %s opened no pop-up", line)
		}
		press(e.m, "j") // move, then give up
		press(e.m, "esc")
		if menuView(e.m) != nil || !e.m.agentPickerOpen() {
			t.Fatalf("Esc on the %s pop-up: pop-up open %v, picker open %v", line, menuView(e.m) != nil, e.m.agentPickerOpen())
		}
	}
	if got := pickerLabels(e.m); !slices.Equal(got, before) || defaultRow(e.m) != rowBefore {
		t.Errorf("after Esc: %v (default row %q), before: %v", got, defaultRow(e.m), before)
	}
	// and Esc with no pop-up still closes the picker
	press(e.m, "esc")
	if e.m.agentPickerOpen() {
		t.Error("Esc left the picker open")
	}
}

// typeName replaces whatever is in the open pop-up's text box with text.
func typeName(m *Model, text string) {
	send(m, tea.KeyMsg{Type: tea.KeyCtrlU}) // clears the box
	if text != "" {
		press(m, text)
	}
}

func TestOtherModelAsksForANameAndChecksIt(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	openMore(e.m)
	pickerLine(t, e.m, "Model")
	press(e.m, "enter")
	for menuView(e.m).Cursor < len(menuView(e.m).Choices)-1 {
		press(e.m, "j")
	}
	press(e.m, "enter") // other…
	if mn := menuView(e.m); mn == nil || !mn.Typing {
		t.Fatalf("other… did not ask for a name: %+v", mn)
	}
	// empty, spaces, shell characters and a leading dash are all refused, and
	// the box stays open with a note
	for _, bad := range []string{"", "   ", "two words", "a;b", "$(x)", "-flag", "x'y", "[1m]", "a|b", "a&b", "a>b", "a`b"} {
		typeName(e.m, bad)
		press(e.m, "enter")
		if mn := menuView(e.m); mn == nil || !mn.Typing || mn.Note == "" {
			t.Errorf("%q was accepted: %+v", bad, mn)
		}
	}
	// Esc goes back to the list, nothing changed
	press(e.m, "esc")
	if mn := menuView(e.m); mn == nil || mn.Typing {
		t.Fatalf("Esc did not go back to the list: %+v", mn)
	}
	if got := e.m.agents.PickerView().Choices[3].Name; got != "Model: sonnet" {
		t.Errorf("the model changed: %q", got)
	}
	press(e.m, "enter") // other… again; the name is trimmed
	typeName(e.m, "  claude-opus-4-1 ")
	press(e.m, "enter")
	if menuView(e.m) != nil {
		t.Fatalf("a good name left the pop-up open: %+v", menuView(e.m))
	}
	if got := e.m.agents.PickerView().Choices[3].Name; got != "Model: claude-opus-4-1" {
		t.Errorf("model line = %q", got)
	}
	if args := startFromDefaultRow(t, e, "plain-one"); !strings.HasSuffix(args, "--model claude-opus-4-1 --name plain-one") {
		t.Errorf("tmux call = %s", args)
	}
}

func TestTheDefaultRowTextFollowsTheChoices(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	openMore(e.m)
	want := func(label string) {
		t.Helper()
		if got := defaultRow(e.m); got != label {
			t.Errorf("default row = %q, want %q", got, label)
		}
	}
	want("Claude Code · sonnet · new worktree")
	menuPick(t, e.m, "Model", "fable")
	want("Claude Code · fable · new worktree")
	menuPick(t, e.m, "Effort", "xhigh")
	want("Claude Code · fable · xhigh · new worktree")
	menuPick(t, e.m, "Model", "default")
	want("Claude Code · default · xhigh · new worktree")
	pickerLine(t, e.m, "Permissions")
	press(e.m, "enter") // skip permissions
	want("Claude Code · default · xhigh · new worktree · skip perms")
	press(e.m, "enter") // and back to ask
	menuPick(t, e.m, "Effort", "default")
	menuPick(t, e.m, "Model", "other…")
	typeName(e.m, "my-model.v2")
	press(e.m, "enter")
	want("Claude Code · my-model.v2 · new worktree")
}

// line is the picker line that starts with label, as ui draws it.
func line(t *testing.T, m *Model, label string) (name, detail string) {
	t.Helper()
	for _, c := range m.agents.PickerView().Choices {
		if c.Name == label || strings.HasPrefix(c.Name, label+":") {
			return c.Name, c.Detail
		}
	}
	t.Fatalf("no picker line %q", label)
	return "", ""
}

func TestPickingAnIdentityFillsTheLinesAndSaysWhereTheyCameFrom(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\n---\nBe a lead.\n")
	e.writeRole(t, "skipper.md", "---\nname: Skipper\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nBe quick.\n")
	e.writeRole(t, "plain-role.md", "---\nname: Plainrole\nkind: agent\nbackend: claudecode\n---\nBe plain.\n")
	pressC(e.m)
	openMore(e.m)
	check := func(line_, wantName, wantDetail string) {
		t.Helper()
		if name, detail := line(t, e.m, line_); name != wantName || detail != wantDetail {
			t.Errorf("%s line = %q / %q, want %q / %q", line_, name, detail, wantName, wantDetail)
		}
	}
	check("Model", "Model: sonnet", "")
	check("Effort", "Effort: default", "Claude Code's own")
	menuPick(t, e.m, "Identity", "Lead")
	check("Model", "Model: opus", "from Lead")
	check("Effort", "Effort: high", "from Lead")
	if got := defaultRow(e.m); got != "Lead · opus · high · new worktree" {
		t.Errorf("default row = %q", got)
	}
	// A role that names nothing leaves the Settings values and says nothing.
	menuPick(t, e.m, "Identity", "Plainrole")
	check("Model", "Model: sonnet", "")
	check("Effort", "Effort: default", "Claude Code's own")
	if got := defaultRow(e.m); got != "Plainrole · sonnet · new worktree" {
		t.Errorf("default row = %q", got)
	}
	// A role that sets skip_permissions shows it on the Permissions line.
	check("Permissions", "Permissions: ask", "skip = no prompts")
	menuPick(t, e.m, "Identity", "Skipper")
	check("Permissions", "Permissions: skip", "from Skipper")
	menuPick(t, e.m, "Identity", "none (plain Claude Code)")
	check("Permissions", "Permissions: ask", "skip = no prompts")
}

func TestChangingAnIdentityLineOverridesItAndBothAreShown(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nmodel: fable\neffort: high\n---\nBe a lead.\n")
	e.writeRole(t, "plain-role.md", "---\nname: Plainrole\nkind: agent\nbackend: claudecode\n---\nBe plain.\n")
	pressC(e.m)
	openMore(e.m)
	menuPick(t, e.m, "Identity", "Lead")
	menuPick(t, e.m, "Model", "opus")
	if name, detail := line(t, e.m, "Model"); name != "Model: opus" || detail != "(Lead says fable)" {
		t.Errorf("Model line = %q / %q", name, detail)
	}
	menuPick(t, e.m, "Effort", "low")
	if name, detail := line(t, e.m, "Effort"); name != "Effort: low" || detail != "(Lead says high)" {
		t.Errorf("Effort line = %q / %q", name, detail)
	}
	if got := defaultRow(e.m); got != "Lead · opus · low · new worktree" {
		t.Errorf("default row = %q", got)
	}
	// choosing what the role says again is not an override
	menuPick(t, e.m, "Model", "fable")
	if _, detail := line(t, e.m, "Model"); detail != "from Lead" {
		t.Errorf("Model detail = %q", detail)
	}
	menuPick(t, e.m, "Model", "opus")
	// Picking a different identity starts over: the lines take the new
	// identity's values (here the Settings ones), and picking Lead again gives
	// Lead's own, not the earlier override.
	menuPick(t, e.m, "Identity", "Plainrole")
	if got := defaultRow(e.m); got != "Plainrole · sonnet · new worktree" {
		t.Errorf("default row after switching = %q", got)
	}
	menuPick(t, e.m, "Identity", "Lead")
	if got := defaultRow(e.m); got != "Lead · fable · high · new worktree" {
		t.Errorf("default row after coming back = %q", got)
	}
	menuPick(t, e.m, "Model", "opus")
	menuPick(t, e.m, "Identity", "none (plain Claude Code)")
	if got := defaultRow(e.m); got != "Claude Code · sonnet · new worktree" {
		t.Errorf("default row for none = %q", got)
	}
}

func TestARoleKeepsItsOwnModelAndEffortAtStartUnlessTheLinesWereChanged(t *testing.T) {
	roleText := "---\nname: Lead\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\n---\nBe a lead.\n"
	cases := []struct {
		name          string
		model, effort string // picked in the pop-ups before the start; "" leaves the line alone
		want          []string
		wantNot       []string
	}{
		{"untouched", "", "", []string{"--model opus", "--effort high"}, nil},
		{"model changed", "haiku", "", []string{"--model haiku", "--effort high"}, []string{"opus"}},
		{"effort changed", "", "low", []string{"--model opus", "--effort low"}, []string{"high"}},
		{"both changed", "fable", "max", []string{"--model fable", "--effort max"}, []string{"opus", "high"}},
		{"effort set to default", "", "default", []string{"--model opus"}, []string{"--effort"}},
		{"model set to default", "default", "", []string{"--effort high"}, []string{"--model"}},
	}
	for _, c := range cases {
		e := newDeskEnv(t)
		e.writeRole(t, "lead.md", roleText)
		pressC(e.m)
		openMore(e.m)
		menuPick(t, e.m, "Identity", "Lead")
		if c.model != "" {
			menuPick(t, e.m, "Model", c.model)
		}
		if c.effort != "" {
			menuPick(t, e.m, "Effort", c.effort)
		}
		args := startFromDefaultRow(t, e, "lead-one")
		for _, w := range c.want {
			if !strings.Contains(args, w) {
				t.Errorf("%s: tmux call lacks %q:\n%s", c.name, w, args)
			}
		}
		for _, w := range c.wantNot {
			if strings.Contains(args, w) {
				t.Errorf("%s: tmux call has %q:\n%s", c.name, w, args)
			}
		}
	}
}

func TestAnIdentityPicksANewStartEachTimeThePickerOpens(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\n---\nBe a lead.\n")
	pressC(e.m)
	openMore(e.m)
	menuPick(t, e.m, "Identity", "Lead")
	menuPick(t, e.m, "Effort", "max")
	if got := defaultRow(e.m); !strings.HasPrefix(got, "Lead · ") {
		t.Fatalf("default row = %q", got)
	}
	press(e.m, "esc")
	pressC(e.m)
	if got := defaultRow(e.m); got != "Claude Code · sonnet · new worktree" {
		t.Errorf("a reopened picker kept a choice: %q", got)
	}
}

func TestAgentEffortSettingStartsThePickerAndRolesKeepTheirOwn(t *testing.T) {
	e := newDeskEnv(t)
	set := keys.DefaultSettings()
	set.AgentEffort = "max"
	withSettings(t, e, set)
	if got := defaultRow(e.m); got != "Claude Code · sonnet · max · new worktree" {
		t.Errorf("default row = %q", got)
	}
	if got := e.m.agents.PickerView().Choices[4].Name; got != "Effort: max" {
		t.Errorf("effort line = %q", got)
	}
	if args := startFromDefaultRow(t, e, "plain-one"); !strings.HasSuffix(args, "--effort max") {
		t.Errorf("tmux call = %s", args)
	}
	// a word that is not an effort level (a hand-edited file) passes no flag
	e2 := newDeskEnv(t)
	bad := keys.DefaultSettings()
	bad.AgentEffort = "extreme"
	withSettings(t, e2, bad)
	if args := startFromDefaultRow(t, e2, "plain-one"); strings.Contains(args, "--effort") {
		t.Errorf("a bad effort setting passed a flag: %s", args)
	}
}

func TestThePickerEffortNeverReachesACodexAgent(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nmodel: gpt-6-luna\neffort: low\n---\nYou are Cx.\n")
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	setCapture(t, idleScreen)
	pressC(e.m)
	openMore(e.m)
	menuPick(t, e.m, "Identity", "Cx")
	// The lines show what the Codex role really starts with.
	if got := defaultRow(e.m); got != "Cx · gpt-6-luna · low · new worktree" {
		t.Errorf("default row = %q", got)
	}
	if name, detail := line(t, e.m, "Effort"); name != "Effort: low" || detail != "from Cx" {
		t.Errorf("Effort line = %q / %q", name, detail)
	}
	// The Claude lists don't apply to a Codex role: the pop-up says so and
	// changes nothing.
	for _, l := range []string{"Model", "Effort"} {
		pickerLine(t, e.m, l)
		press(e.m, "enter")
		press(e.m, "enter")
		if mn := menuView(e.m); mn == nil || !strings.Contains(mn.Note, "Codex identity") {
			t.Fatalf("%s pop-up for a Codex role: %+v", l, mn)
		}
		press(e.m, "esc")
	}
	if got := defaultRow(e.m); got != "Cx · gpt-6-luna · low · new worktree" {
		t.Errorf("default row after the pop-ups = %q", got)
	}
	args := startFromDefaultRow(t, e, "cx-one")
	for _, want := range []string{"-m gpt-6-luna", "-c model_reasoning_effort=low"} {
		if !strings.Contains(args, want) {
			t.Errorf("codex call lacks %q:\n%s", want, args)
		}
	}
	for _, bad := range []string{"--effort", "--model", "opus"} {
		if strings.Contains(args, bad) {
			t.Errorf("codex call has %q:\n%s", bad, args)
		}
	}
}

func TestTheIdentityPopupNestsVariantsAndGreysOutRefusedRoles(t *testing.T) {
	e, _ := roleEnv(t) // the built-in Lead role and friends
	e.writeRole(t, "research-lead.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nvariant_of: Lead\n---\nFocus on research.\n")
	e.writeRole(t, "fresh.md", workspace.RoleTemplate("Fresh", workspace.RoleAgent)) // an unedited template: refused
	pressC(e.m)
	openMore(e.m)
	pickerLine(t, e.m, "Identity")
	press(e.m, "enter")
	mn := menuView(e.m)
	if mn.Title != "Identity" || strings.TrimLeft(mn.Choices[0].Name, " ") != "none (plain Claude Code)" {
		t.Fatalf("pop-up = %+v", mn)
	}
	// Variants start folded under their base: Lead shows a closed mark and
	// Research lead is not listed until space opens it.
	has := func(want string) bool {
		for _, n := range menuNames(t, e.m) {
			if strings.TrimLeft(n, " ▸▾└") == want {
				return true
			}
		}
		return false
	}
	if !has("Lead") || has("Research lead") || !slices.Contains(menuNames(t, e.m), "▸ Lead") {
		t.Fatalf("Lead should be folded with a ▸ mark: %v", menuNames(t, e.m))
	}
	pickerMenuTo(t, e.m, "▸ Lead")
	press(e.m, " ")
	mn = menuView(e.m)
	names := map[string]ui.PickerChoice{}
	var order []string
	for _, c := range mn.Choices {
		names[strings.TrimLeft(c.Name, " ▸▾└")] = c
		order = append(order, strings.TrimLeft(c.Name, " ▸▾└"))
	}
	if i, j := slices.Index(order, "Lead"), slices.Index(order, "Research lead"); i < 0 || j != i+1 {
		t.Errorf("the variant is not right under its parent: %v", order)
	}
	if c := names["Research lead"]; !strings.Contains(c.Name, "└ ") || c.Detail != "variant of Lead" {
		t.Errorf("variant line = %+v", c)
	}
	press(e.m, "esc")
	for _, refused := range []string{"Fresh"} {
		if c := names[refused]; !c.Dim || c.Detail == "" {
			t.Errorf("%s should be dim with its reason: %+v", refused, c)
		}
		if note := menuPick(t, e.m, "Identity", refused); note == "" {
			t.Errorf("%s was picked", refused)
		}
		press(e.m, "esc")
	}
	// the refused picks changed nothing
	if got := defaultRow(e.m); got != "Claude Code · sonnet · new worktree" {
		t.Errorf("default row = %q", got)
	}
}

// An identity's extra_flags fill the picker's Command line when it is
// picked; another identity without them clears them, and flags the start
// would refuse are kept on the line as written and said at once.
func TestPickingAnIdentityFillsTheCommandLineFromItsExtraFlags(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "flagged.md", "---\nname: Flagged\nkind: agent\nbackend: claudecode\nextra_flags: --verbose  --add-dir /tmp\n---\nBe flagged.\n")
	e.writeRole(t, "plain-role.md", "---\nname: Plainrole\nkind: agent\nbackend: claudecode\n---\nBe plain.\n")
	e.writeRole(t, "bad.md", "---\nname: Badflags\nkind: agent\nbackend: claudecode\nextra_flags: --name foo\n---\nBe bad.\n")
	pressC(e.m)
	openMore(e.m)
	flags := func() string { return e.m.agents.Inner().Picker.Flags }
	menuPick(t, e.m, "Identity", "Flagged")
	if got := flags(); got != "--verbose --add-dir /tmp" {
		t.Errorf("Command line flags after Flagged = %q", got)
	}
	menuPick(t, e.m, "Identity", "Plainrole")
	if got := flags(); got != "" {
		t.Errorf("Flagged's flags stayed after Plainrole: %q", got)
	}
	menuPick(t, e.m, "Identity", "Badflags")
	if got := flags(); got != "--name foo" || !strings.Contains(e.m.notice, "can't be added here") {
		t.Errorf("Badflags: flags %q, notice %q", got, e.m.notice)
	}
}

// Flags the owner typed are never replaced by an identity's extra_flags:
// they stay, and the bottom line says what was not added (found in review).
func TestPickingAnIdentityKeepsTypedFlags(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "flagged.md", "---\nname: Flagged\nkind: agent\nbackend: claudecode\nextra_flags: --add-dir /tmp\n---\nBe flagged.\n")
	pressC(e.m)
	openMore(e.m)
	e.m.agents.Inner().Picker.Flags = "--verbose" // typed on the Command line
	menuPick(t, e.m, "Identity", "Flagged")
	if got := e.m.agents.Inner().Picker.Flags; got != "--verbose" {
		t.Errorf("the typed flags became %q", got)
	}
	if !strings.Contains(e.m.notice, "Kept the flags you typed") || !strings.Contains(e.m.notice, "--add-dir /tmp") {
		t.Errorf("notice %q", e.m.notice)
	}
}

// Enter on the start with an identity whose extra_flags are refused starts
// nothing and says why, as typed flags are refused.
func TestStartingAnIdentityWithBadExtraFlagsIsRefused(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "bad.md", "---\nname: Badflags\nkind: agent\nbackend: claudecode\nextra_flags: --name foo\n---\nBe bad.\n")
	pressC(e.m)
	openMore(e.m)
	menuPick(t, e.m, "Identity", "Badflags")
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	feed(e.m, nameAndStart(t, e.m, "bad-one"))
	if !strings.Contains(e.m.notice, "--name can't be added here") {
		t.Errorf("notice %q, want the --name refusal", e.m.notice)
	}
	if n := len(e.tmuxCallsNamed(t, "new-session")); n != 0 {
		t.Errorf("%d agents were started with refused flags", n)
	}
}

// An identity whose extra_flags would be refused says why inside the
// picker, under its list, not only on the bottom line the picker covers.
func TestRefusedIdentityFlagsAreExplainedInThePicker(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "bad.md", "---\nname: Badflags\nkind: agent\nbackend: claudecode\nextra_flags: --name foo\n---\nBe bad.\n")
	pressC(e.m)
	openMore(e.m)
	if note := e.m.agents.PickerView().Note; note != "" {
		t.Fatalf("a note before any flags: %q", note)
	}
	menuPick(t, e.m, "Identity", "Badflags")
	if note := e.m.agents.PickerView().Note; !strings.Contains(note, "--name can't be added here") {
		t.Errorf("picker note %q, want the --name refusal", note)
	}
	if s := strings.Join(strings.Fields(screenOf(e.m)), " "); !strings.Contains(s, "--name can't be added here") {
		t.Errorf("the refusal is not on screen:\n%s", screenOf(e.m))
	}
}
