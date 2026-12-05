package agentsview

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the c key: a small picker for what kind of agent to start,
// then the question for its tmux session name, then the start.
//
// The idea in plain words: c asks "what flavor of agent?". It opens on one
// default row (a plain Claude Code) and "More...". The full list is a few
// lines that shape that default row: Identity (which role to start, if any; a
// role is a job file with a backend, model and prompt, see roles.go), Model,
// Effort and Permissions. Identity, Model and Effort each open a small pop-up
// window on top of the picker (agents_menu.go). The top row is the only line
// that starts a tmux agent; everything below it decides how. "New identity..."
// lives in the Identity pop-up (agents_menu.go), not here.

// LeadPromptVariable is the environment variable that carries the path of an
// agent's prompt file to the agent (and to hooks that run inside it).
const LeadPromptVariable = "ARBOR_LEAD_PROMPT"

// ChoiceKind says what a picker line starts.
type ChoiceKind int

const (
	ChoicePlain    ChoiceKind = iota // a plain Claude Code agent in tmux
	choiceRole                       // a tmux agent set up by a role (an entry of the Identity pop-up)
	choiceMore                       // "more…": opens the full list in place
	choiceIdentity                   // "Identity: none": Enter opens the pop-up of roles
	choiceModel                      // "Model: sonnet": Enter opens the pop-up of models
	choiceEffort                     // "Effort: default": Enter opens the pop-up of effort levels
	choicePerms                      // "Permissions: ask": Enter or Tab switches ask and skip for the agent to start
	choiceFlags                      // "Command": the claude command, then the owner's extra flags; Enter edits them
)

// agentModelChoices are the models of the picker's Model pop-up, in order. ""
// is Claude Code's own default, which is whatever the user has set up there.
// "other…" is not in the list: the pop-up adds it last, and asks for a name.
var agentModelChoices = append(slices.Clone(keys.ClaudeModels), "")

// DefaultAgentModel is the model of the picker when no setting says another.
const DefaultAgentModel = "sonnet"

// modelWord is a model as the picker shows it; "" is Claude Code's own default
// and is shown as "default".
func modelWord(model string) string {
	if model == "" {
		return "default"
	}
	return model
}

// effortWord is an effort as the picker shows it; "" passes no --effort flag
// and is shown as "default".
func effortWord(effort string) string {
	if effort == "" {
		return "default"
	}
	return effort
}

// AgentChoice is one line of the picker.
type AgentChoice struct {
	Kind ChoiceKind
	Role workspace.Role // only for choiceRole
	// Depth is how far a choiceRole line is nested under the role it is a
	// variant of (0 for a plain role), and VariantOf names that role, with
	// " (missing)" when no role has the name. The full list draws a variant
	// right under its parent, indented with a corner.
	Depth     int
	VariantOf string
	// Skip is true when the agent would start without permission prompts,
	// worked out from the resolved options (the role's Skip flag).
	Skip bool
	// Target is the project the agent starts in. The zero value is the open
	// project; c on another project's heading or row sets it (see
	// pickerTarget in agents_projects.go).
	Target startTarget
	// Model is the model a Claude agent starts on; the picker sets it on every
	// line (see agentPicker.Model). ModelSet says the owner changed it in this
	// picker, and then it overrides the model a role names; when it
	// is false a role that names a model keeps it.
	Model    string
	ModelSet bool
	// Effort and EffortSet are the same for the --effort level ("" is no flag).
	// Claude agents only: a Codex agent never gets it.
	Effort    string
	EffortSet bool
	// Identity is the role the default row starts (nil: a plain Claude
	// Code). It is a choiceRole line of agentPicker.Identities,
	// carried on every line so the default row's label and start can read it.
	Identity *AgentChoice
	// PickSkip is the picker's Permissions line: true starts the agent with
	// the permission prompts skipped. Every line carries it, like Model.
	PickSkip bool
	// Flags are the owner's extra flags for claude (the picker's Command line),
	// in tmuxdesk.JoinFlags form, "" for none. Every line carries them, like Model.
	Flags string
	// FlagsFrom is the identity the flags came from (agentPicker.FlagsFrom).
	FlagsFrom string
	// Where is what Enter does with the start, for the default row's label:
	// "new worktree" in a git repo, "project folder" elsewhere.
	Where string
}

// roleChoice is the line for a role: an entry of the Identity pop-up, and what
// the default row starts when that role is the identity.
func roleChoice(r workspace.Role) AgentChoice {
	return AgentChoice{Kind: choiceRole, Role: r}
}

// identityName is the name of the role an identity line stands for.
func (c AgentChoice) identityName() string { return c.Role.Name }

// identityModel and identityEffort are what the identity names for the Model
// and Effort lines, "" for none.
func (c AgentChoice) identityModel() string { return c.Role.Model }

func (c AgentChoice) identityEffort() string { return c.Role.Effort }

// sameIdentity says two identity lines are the same role.
func sameIdentity(a, b AgentChoice) bool {
	return a.Kind == b.Kind && a.Role.File == b.Role.File && a.Role.Name == b.Role.Name
}

// sourceNote is the dim words after the Model, Effort and Permissions lines
// that say where the value came from. roleValue is what the chosen identity
// names for that line ("" when it names nothing or there is no identity), and
// value is what the line holds now. A value taken from the role says "from
// <role>"; one the owner changed in this picker says what the role said
// instead, "(<role> says <roleValue>)".
func (c AgentChoice) sourceNote(roleValue, value string, changed bool) string {
	if c.Identity == nil || roleValue == "" {
		return ""
	}
	name := common.CleanLine(c.Identity.identityName(), 24)
	if changed && value != roleValue {
		return "(" + name + " says " + roleValue + ")"
	}
	return "from " + name
}

// rolePermsSkip says the Permissions line is on skip only because the chosen
// identity's role sets skip_permissions (the picker's own switch is on ask).
func (c AgentChoice) rolePermsSkip() bool {
	return c.Identity != nil && c.Identity.Skip && !c.PickSkip
}

// Label is the name shown in the picker.
func (c AgentChoice) Label() string {
	switch c.Kind {
	case ChoicePlain:
		// the identity, model, effort and place are on the row, so nothing is
		// a surprise at Enter
		name := "Claude Code"
		if c.Identity != nil {
			name = common.CleanLine(c.Identity.identityName(), 34)
		}
		label := name + " · " + modelWord(c.Model)
		if c.Effort != "" {
			label += " · " + c.Effort
		}
		if c.Where != "" {
			label += " · " + c.Where
		}
		if c.PickSkip {
			label += " · " + skipPermsWord
		}
		return label
	case choiceMore:
		return "More…"
	case choiceIdentity:
		if c.Identity == nil {
			return "Identity: none"
		}
		return "Identity: " + common.CleanLine(c.Identity.identityName(), 34)
	case choiceModel:
		return "Model: " + modelWord(c.Model)
	case choiceEffort:
		return "Effort: " + effortWord(c.Effort)
	case choicePerms:
		return "Permissions: " + permsWord(c.PickSkip || c.rolePermsSkip())
	case choiceFlags:
		return "Command"
	case choiceRole:
		label := common.CleanLine(c.Role.Name, 34)
		if c.Depth > 0 {
			label = strings.Repeat("  ", c.Depth-1) + "└ " + label
		}
		return label
	}
	return ""
}

// Detail is the faint note after the name.
func (c AgentChoice) Detail() string {
	switch c.Kind {
	case ChoicePlain:
		return ""
	case choiceIdentity:
		if c.Identity == nil {
			return "plain Claude Code"
		}
		return c.Identity.Detail()
	case choiceModel:
		if c.Identity != nil && c.Identity.identityModel() != "" {
			return c.sourceNote(c.Identity.identityModel(), c.Model, c.ModelSet)
		}
		if c.Model == "" {
			return "Claude Code's own"
		}
		return ""
	case choiceEffort:
		if c.Identity != nil && c.Identity.identityEffort() != "" {
			return c.sourceNote(c.Identity.identityEffort(), c.Effort, c.EffortSet)
		}
		return "Claude only"
	case choicePerms:
		if c.rolePermsSkip() {
			return "from " + common.CleanLine(c.Identity.identityName(), 24)
		}
		return "skip = no prompts"
	case choiceFlags:
		return c.commandWord()
	case choiceMore:
		return "identity · model · effort · permissions · command"
	case choiceRole:
		if c.VariantOf != "" {
			return "variant of " + common.CleanLine(c.VariantOf, 30)
		}
		return common.RoleDetail(c.Role)
	}
	return ""
}

// identityFlags fills the Command line from the identity just picked (its
// extra_flags line), after chooseIdentity. Flags the owner typed always stay
// (the identity's are then named on the bottom line, not added); flags an
// earlier identity gave go. Flags that
// would be refused are put on the line as written and said at once: the
// start refuses them as it refuses typed ones, so the owner fixes them on
// the line (Enter edits).
func (m *State) identityFlags(p *agentPicker) {
	text := ""
	if p.Identity != nil {
		text = p.Identity.Role.ExtraFlags
	}
	if text == "" {
		if p.FlagsFrom != "" {
			p.Flags, p.FlagsFrom = "", ""
		}
		return
	}
	name := common.CleanLine(p.Identity.identityName(), 24)
	if p.FlagsFrom == "" && p.Flags != "" { // the owner's own flags are never replaced
		m.host.SetNotice("Kept the flags you typed; " + name + "'s extra_flags (" + common.CleanLine(text, 60) + ") were not added: clear the Command line and pick " + name + " again to use them")
		return
	}
	p.FlagsFrom = p.Identity.identityName()
	words, why := m.extraFlagWords(text)
	if why != "" {
		p.Flags = text // the picker says why under its list (pickerView)
		m.host.SetNotice(name + "'s extra_flags can't be used as they are; Enter on the Command line edits them. " + why)
		return
	}
	p.Flags = tmuxdesk.JoinFlags(words)
}

// commandWord is the claude command the picker's start will run, shortened:
// the program, the flags the Model, Effort and Permissions lines give, and an
// ellipsis for the ones Arbor adds itself (the agent's name, its prompt, the
// status line). The owner's extra flags are drawn after it, not here. A Codex
// identity runs codex, which takes no extra flags.
func (c AgentChoice) commandWord() string {
	if c.Identity != nil && c.Identity.Role.Backend == workspace.BackendCodex {
		return "codex …"
	}
	words := []string{"claude"}
	if c.Model != "" {
		words = append(words, "--model", c.Model)
	}
	if c.Effort != "" {
		words = append(words, "--effort", c.Effort)
	}
	if c.PickSkip || c.rolePermsSkip() {
		words = append(words, "--dangerously-skip-permissions")
	}
	return strings.Join(append(words, "…"), " ")
}

// skipPermsWord is what the default row says when permission prompts are skipped.
const skipPermsWord = "skip perms"

// permsWord is the Permissions line's value in words.
func permsWord(skip bool) string {
	if skip {
		return "skip"
	}
	return "ask"
}

// skips reports whether the choice starts an agent without permission prompts:
// its own role says so, or the picker's Permissions line does.
func (c AgentChoice) skips() bool {
	return c.Skip || c.PickSkip && c.Kind == choiceRole
}

// pickerSkip is the picker's Permissions line now: this run's choice, or the
// default_permissions setting when none was made. It is never true unless the
// owner pressed Tab or set default_permissions=skip.
func (m *State) pickerSkip() bool {
	if m.agents.PickerSkip != nil {
		return *m.agents.PickerSkip
	}
	return m.host.DefaultSkipSetting()
}

// syncPicker puts the picker's own choices (Identity, Model, Effort and the
// Permissions line) on every line, so the default row's label and the start
// read them from the line. Call it after any of them changes.
func (m *State) syncPicker(p *agentPicker) {
	skip := m.pickerSkip()
	for _, list := range [][]AgentChoice{p.Choices, p.Full} {
		for i := range list {
			c := &list[i]
			c.Model, c.ModelSet, c.Effort, c.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
			c.Identity, c.PickSkip, c.Flags, c.FlagsFrom = p.Identity, skip, p.Flags, p.FlagsFrom
			if c.Kind == ChoicePlain { // the default row skips when its role does
				c.Skip = p.Identity != nil && p.Identity.Skip
			}
		}
	}
}

// togglePickerSkip is Tab: switch ask and skip for the rest of this run of
// Arbor (it is not saved; default_permissions is the only way to make skip
// the starting point).
func (m *State) togglePickerSkip(p *agentPicker) {
	skip := !m.pickerSkip()
	m.agents.PickerSkip = &skip
	m.syncPicker(p)
}

// markSkips sets the skip tag of every role choice from the options it would
// really start with (a dry run: nothing is written).
func (m *State) markSkips(choices []AgentChoice) {
	for i, c := range choices {
		if c.Kind == choiceRole {
			opts, _ := m.host.CheckAgentStart(c.Role.Name)
			choices[i].Skip = opts.SkipPermissions
		}
	}
}

// agentPicker is the state of the picker while it is open.
type agentPicker struct {
	Choices []AgentChoice
	// Full is the whole list when the picker opened with one default row and
	// "more…"; enter on "more…" swaps it in.
	Full []AgentChoice
	// Model is the model the agent will start on (the "Model:" line changes
	// it); every line carries it in AgentChoice.Model. ModelSet is true once
	// the owner picked one in this picker (it then overrides a role's own).
	Model    string
	ModelSet bool
	// DefaultModel and DefaultEffort are the Settings values the lines start from,
	// and go back to when the identity is none or names none.
	DefaultModel, DefaultEffort string
	// Effort and EffortSet are the same for the Effort line ("" is no flag).
	Effort    string
	EffortSet bool
	// Flags are the extra flags typed on the Command line (tmuxdesk.JoinFlags form).
	Flags string
	// FlagsFrom names the identity Flags came from (its extra_flags line),
	// "" when the owner typed them or there are none: picking another
	// identity replaces only flags an identity gave.
	FlagsFrom string
	// Identities are the roles the Identity pop-up lists (startsAsAgent), in the
	// order it draws them (a variant right under its parent). Identity is the one
	// chosen; nil means none, a plain Claude Code. It starts at none every
	// time the picker opens.
	Identities []AgentChoice
	Identity   *AgentChoice
	// Menu is the pop-up window on top of the picker, nil when none is open.
	Menu   *pickerMenu
	Cursor int
	Target startTarget // the project it starts in; zero is the open project
}

// agentPickerOpen reports whether the picker covers the app.
func (m *State) agentPickerOpen() bool { return m.agents.Picker != nil }

// pickerRefusalFor explains why c can't open the picker for a target project,
// or returns "". Another project has a folder by the time it is a target, so only the open project can be
// Personal.
func (m *State) pickerRefusalFor(t startTarget) string {
	switch {
	case !m.claudeEnabled() || !m.claude.Available():
		return "Claude Code wasn't found on PATH, so an agent can't start"
	case t.Dir == "" && m.host.Project().IsPersonal():
		return personalNoFolder
	}
	return ""
}

// beginAgentPicker is c: open the picker, unless nothing can start here. In
// the Agents view it starts into the project the cursor is in; elsewhere, and
// on the open project, into the open project.
func (m *State) beginAgentPicker() tea.Cmd {
	target, why := m.pickerTarget()
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	return m.openPickerFor(target)
}

// openPickerFor opens the picker for a target (zero is the open project).
func (m *State) openPickerFor(target startTarget) tea.Cmd {
	if reason := m.pickerRefusalFor(target); reason != "" {
		m.host.SetNotice(reason)
		return nil
	}
	roles, _, err := m.host.Workspace().LoadRoles() // files that can't be loaded are shown in Settings
	if err != nil {
		m.host.SetNotice("Could not read the roles: " + err.Error())
		return nil
	}
	choices := m.BuildChoices()
	identities := m.BuildIdentities(roles)
	where := "project folder"
	if isGitRepo(m.orOpen(target).Dir) {
		where = "new worktree"
	}
	for _, list := range [][]AgentChoice{choices, identities} {
		for i := range list {
			list[i].Target = target
			list[i].Where = where
		}
	}
	m.markSkips(choices)
	m.markSkips(identities)
	p := &agentPicker{Full: choices, Identities: identities, Target: target}
	p.DefaultModel, p.DefaultEffort = m.host.AgentModelSetting(), m.agentEffortSetting()
	p.Model, p.Effort = p.DefaultModel, p.DefaultEffort
	// One default row and "more…": the first row is the right answer almost
	// every time, so the picker should not look like a decision.
	p.Choices = []AgentChoice{choices[0], {Kind: choiceMore}}
	m.syncPicker(p)
	m.agents.Picker = p
	return nil
}

// effortSettingHost is the one question about the "New agent effort" setting.
// It is a small interface of its own, checked with a type assertion, so a Host
// that has no such setting (a test's fake) needs nothing added.
type effortSettingHost interface {
	// AgentEffortSetting is the --effort level a new Claude agent starts with
	// ("" passes no flag).
	AgentEffortSetting() string
}

// agentEffortSetting is the effort the picker's Effort line starts from.
func (m *State) agentEffortSetting() string {
	if h, ok := m.host.(effortSettingHost); ok {
		return h.AgentEffortSetting()
	}
	return ""
}

// BuildChoices lists the full picker: the plain agent (the only line that
// starts a tmux agent), then the lines that shape it (Identity, Model, Effort,
// Permissions).
func (m *State) BuildChoices() []AgentChoice {
	return []AgentChoice{
		{Kind: ChoicePlain}, {Kind: choiceIdentity}, {Kind: choiceModel}, {Kind: choiceEffort}, {Kind: choicePerms}, {Kind: choiceFlags},
	}
}

// foldRoleName is Arbor's own folding role (agentops/roleprovider.go): a
// headless role the folder runs, never an agent to start.
const foldRoleName = "Fold"

// startsAsAgent says a role can be picked in the Identity pop-up: an agent role,
// or any Claude Code role that is not a review (a headless one such as Worker
// starts as an ordinary interactive Claude Code agent here). Fold is Arbor's
// internal folder and is never listed.
func startsAsAgent(r workspace.Role) bool {
	if strings.EqualFold(r.Name, foldRoleName) {
		return false
	}
	switch r.Kind {
	case workspace.RoleAgent:
		return true
	case workspace.RoleHeadless:
		return r.Backend == workspace.BackendClaudeCode
	case workspace.RoleReview:
		// reviews are started with R, not here
	}
	return false
}

// BuildIdentities lists a line for every role the Identity pop-up offers (see
// startsAsAgent), each variant right under the role it was made from.
func (m *State) BuildIdentities(roles []workspace.Role) []AgentChoice {
	var out []AgentChoice
	listed := map[int]bool{} // roles index -> a line was made for it
	for _, slot := range workspace.ArrangeRoles(roles) {
		role := roles[slot.Index]
		if !startsAsAgent(role) {
			continue
		}
		choice := roleChoice(role)
		if slot.Parent >= 0 && listed[slot.Parent] {
			choice.Depth = slot.Depth
			choice.VariantOf = roles[slot.Parent].Name
		} else if role.VariantOf != "" && slot.Parent < 0 {
			choice.VariantOf = role.VariantOf + " (missing)"
		}
		listed[slot.Index] = true
		out = append(out, choice)
	}
	return out
}

// pickerView turns the picker state into what ui draws.
func (m *State) pickerView() ui.AgentPicker {
	p := m.agents.Picker
	where := m.orOpen(p.Target)
	view := ui.AgentPicker{Cursor: p.Cursor, Folder: common.DisplayPath(where.Dir, m.host.UserHome()), Project: where.Name}
	for i, c := range p.Choices {
		pc := ui.PickerChoice{Name: c.Label(), Detail: c.Detail(), Skip: c.Skip}
		if c.Kind == choiceFlags { // the environment settings before "claude", the flags after it
			pc.Pre, pc.Tail = tmuxdesk.SplitEnvText(c.Flags)
		}
		if c.PickSkip && (c.Kind == ChoicePlain || c.Kind == choicePerms) || c.Kind == choicePerms && c.rolePermsSkip() {
			pc.Warn = skipWarnWord(c) // the amber part of the row
		} else if c.skips() {
			pc.Skip = true
		}
		pc.Lead, pc.Enter = " ", "↵ change"
		switch c.Kind {
		case ChoicePlain:
			pc.Lead, pc.Enter = "▶ Start ", "↵ start"
		case choiceMore:
			pc.Lead, pc.Enter = " ", "↵ more"
		case choicePerms:
			pc.Enter = "↵/Tab ask/skip"
		case choiceRole:
			pc.Lead, pc.Enter = "", "↵ start"
		case choiceFlags:
			pc.Enter = "↵ edit flags"
		case choiceIdentity, choiceModel, choiceEffort:
			// the setting lines: a pop-up changes them
		}
		pc.Gap = i > 0 && isSettingKind(c.Kind) && !isSettingKind(p.Choices[i-1].Kind)
		view.Choices = append(view.Choices, pc)
	}
	view.Perms = true
	view.Menu = m.menuView(p)
	if p.Flags != "" { // flags the start would refuse (an identity's extra_flags) say why in the picker itself
		if _, why := m.extraFlagWords(p.Flags); why != "" {
			view.Note = why + " (Enter on Command edits them)"
		}
	}
	return view
}

// isSettingKind says a line shapes the agent to start instead of starting
// something: the lines drawn apart from the start lines.
func isSettingKind(k ChoiceKind) bool {
	return k == choiceIdentity || k == choiceModel || k == choiceEffort || k == choicePerms || k == choiceFlags
}

// skipWarnWord is the part of a row's label drawn in the warning colour.
func skipWarnWord(c AgentChoice) string {
	if c.Kind == choicePerms {
		return permsWord(true)
	}
	return skipPermsWord
}

// HandlePickerKey handles a key while the picker is open.
func (m *State) HandlePickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.agents.Picker
	if p.Menu != nil { // a pop-up is open on top of the picker: it takes every key
		return m.menuKey(p, msg)
	}
	if cmd, used := m.pickerMotion(msg); used {
		return cmd
	}
	switch msg.String() {
	case "esc":
		m.agents.Picker = nil
	case "j", "down":
		p.Cursor = min(p.Cursor+1, len(p.Choices)-1)
	case "k", "up":
		p.Cursor = max(p.Cursor-1, 0)
	case "tab": // ask or skip permissions
		m.togglePickerSkip(p)
	case "enter":
		return m.pickerEnter(p)
	}
	return nil
}

// pickerEnter is Enter on the line under the cursor.
func (m *State) pickerEnter(p *agentPicker) tea.Cmd {
	choice := p.Choices[p.Cursor]
	switch choice.Kind {
	case choicePerms: // switch in place; the picker stays open
		m.togglePickerSkip(p)
		return nil
	case choiceMore:
		p.Choices, p.Full, p.Cursor = p.Full, nil, 0
		return nil
	case choiceFlags: // a text box on top of the picker
		m.openFlagsBox(p)
		return nil
	case choiceIdentity, choiceModel, choiceEffort: // a pop-up window opens on top of the picker
		m.openMenu(p, choice.Kind)
		return nil
	case ChoicePlain:
		if p.Identity != nil { // the default row starts the chosen role
			chosen := *p.Identity
			chosen.Target, chosen.Where = choice.Target, choice.Where
			choice = chosen
		}
	default:
		// a role line starts the agent directly
	}
	choice.Model, choice.ModelSet, choice.Effort, choice.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
	choice.PickSkip = m.pickerSkip()
	choice.Flags = p.Flags // the Command line's flags go with a role too (the identity's own copy never carried them)
	m.agents.Picker = nil
	return m.chooseAgent(choice)
}

// pickerMotion gives a key to the vim motions of the picker's list (the shell
// owns the motions). The bool is true when a motion used the key; enter in a
// motion presses enter on the choice under the cursor.
func (m *State) pickerMotion(msg tea.KeyMsg) (tea.Cmd, bool) {
	p := m.agents.Picker
	labels := make([]string, len(p.Choices))
	for i, c := range p.Choices {
		labels[i] = c.Label()
	}
	return m.host.OverlayMotion(msg, labels, &p.Cursor, func() tea.Cmd {
		return m.HandlePickerKey(enterPress)
	})
}

// enterPress is the enter key, for a motion that accepts the choice.
var enterPress = tea.KeyMsg{Type: tea.KeyEnter}

// chooseAgent acts on the picked line: the question for a tmux session name.
func (m *State) chooseAgent(c AgentChoice) tea.Cmd {
	switch c.Kind {
	case choiceMore:
		return nil // opens the full list in HandlePickerKey, never chosen
	case choiceIdentity, choiceModel, choiceEffort:
		return nil // open a pop-up in HandlePickerKey, never chosen
	case choicePerms:
		return nil // switches in HandlePickerKey, never chosen
	case choiceFlags:
		return nil // opens a text box in HandlePickerKey, never chosen
	case ChoicePlain, choiceRole:
		// these start a tmux agent, below
	}
	return m.askAgentName(c)
}

// askAgentName checks a tmux agent can start, then asks for its session name,
// pre-filled with the project folder's name.
func (m *State) askAgentName(c AgentChoice) tea.Cmd {
	if reason := m.pickerRefusalFor(c.Target); reason != "" {
		m.host.SetNotice(reason)
		return nil
	}
	if reason := m.tmuxRefusal(); reason != "" {
		m.host.SetNotice(reason)
		return nil
	}
	// A role that can't start says so now, before the name is asked for.
	if c.Kind == choiceRole {
		opts, problem := m.host.CheckAgentStart(c.Role.Name)
		if problem == "" {
			problem = m.tmuxRefusalFor(opts.Program)
		}
		if problem != "" {
			m.host.SetNotice(problem)
			return nil
		}
	}
	m.agents.Prompt.agent = &c // before the prompt opens, so its label can tell worktree from folder
	return m.host.OpenClaudePrompt(StageAgentName, m.generatedAgentName())
}

// AgentNameLabel is the label of the name question. In a git repo Enter starts
// the agent in its own worktree and ^F in the project folder; elsewhere there
// is only the folder.
func (m *State) AgentNameLabel() string {
	if c := m.agents.Prompt.agent; c != nil && isGitRepo(m.orOpen(c.Target).Dir) {
		return "Name (↵ new worktree, ^F project folder): "
	}
	return "Name it: "
}

// acceptAgentName takes the typed name and starts the agent in its own
// worktree (in a git repo). A name tmux would refuse keeps the question open.
func (m *State) acceptAgentName(text string) tea.Cmd { return m.acceptAgentNameIn(text, false) }

// AcceptAgentNameInFolder is ^F on the name question: start in the project
// folder instead of a new worktree.
func (m *State) AcceptAgentNameInFolder(text string) tea.Cmd { return m.acceptAgentNameIn(text, true) }

func (m *State) acceptAgentNameIn(text string, inFolder bool) tea.Cmd {
	choice := m.agents.Prompt.agent
	name := tmuxdesk.SanitizeName(text)
	if !tmuxdesk.ValidName(name) {
		m.host.SetNotice("A session name uses letters, digits, - and _, starts with a letter or digit, up to 41 characters")
		return nil
	}
	m.host.CloseClaudePrompt()
	if choice == nil {
		return nil
	}
	if inFolder {
		return m.startAgent(*choice, name)
	}
	return m.askWhere(*choice, name)
}

// AgentOptions builds the exact tmuxdesk options for a choice. The target
// project's folder (the open project's unless c was pressed on another
// project) is where the agent works. A role adds its prompt file,
// model, effort, permission mode and skip flag (see resolveAgentStart). The
// second result is the reason the agent can't start, or "".
func (m *State) AgentOptions(c AgentChoice, name string) (tmuxdesk.StartOptions, string) {
	dir := m.orOpen(c.Target).Dir
	if c.Kind != choiceRole {
		opts := tmuxdesk.StartOptions{Name: name, Dir: dir, Model: c.Model, Args: tmuxdesk.WithClaudeEffort(nil, c.Effort), SkipPermissions: c.PickSkip}
		flags, problem := m.extraFlagWords(c.Flags)
		opts.ExtraFlags = flags
		return opts, problem
	}
	opts, problem := m.host.ResolveAgentStart(c.Role.Name)
	if problem == "" && c.Flags != "" && opts.Program == tmuxdesk.ProgramCodex {
		return opts, "Extra flags are for Claude Code agents only. Clear them on the Command line to start " + common.CleanLine(c.Role.Name, 24)
	}
	if problem == "" {
		opts.ExtraFlags, problem = m.extraFlagWords(c.Flags)
	}
	if c.PickSkip { // the picker's Permissions line turns skip on for a role too; it never turns it off
		opts.SkipPermissions = true
		if opts.Program == tmuxdesk.ProgramCodex {
			opts.Sandbox = "" // the Codex bypass flag and --sandbox can't be given together
		}
	}
	opts.Name = name
	opts.Dir = dir                             // resolveAgentStart sets no folder: the target project's
	if opts.Program != tmuxdesk.ProgramCodex { // the Claude model and effort never go to Codex
		// A line the owner changed in this picker wins over what the role
		// names; one they left alone only fills in what it left empty.
		if c.ModelSet || opts.Model == "" {
			opts.Model = c.Model
		}
		if c.EffortSet || !slices.Contains(opts.Args, "--effort") {
			opts.Args = tmuxdesk.WithClaudeEffort(opts.Args, c.Effort)
		}
	}
	return opts, problem
}

// startAgent starts the tmux session as a command, since it takes a moment.
// Its result comes back as agentStartedMsg.
func (m *State) startAgent(c AgentChoice, name string) tea.Cmd {
	opts, problem := m.AgentOptions(c, name)
	if problem != "" {
		m.host.SetNotice(problem)
		return nil
	}
	// A Codex agent has no prompt flag: its prompt is read now and typed in as
	// the first message once the agent is up (see agents_codex.go).
	first, cut, problem := takeCodexPrompt(&opts)
	if problem != "" {
		m.host.SetNotice(problem)
		return nil
	}
	m.agents.StartingAgent = true
	m.host.SetNotice("Starting " + common.CleanLine(name, common.MaxTitleRunes) + "...")
	m.notePick(opts.Name)
	return m.startAgentWith(opts, m.orOpen(c.Target).Id, first, cut, roleOf(c))
}

// roleOf is the identity a choice starts, "" for a plain start.
func roleOf(c AgentChoice) string {
	if c.Kind != choiceRole {
		return ""
	}
	return c.Role.Name
}

// withRole records the identity an agent was started with, and its effort and
// permission mode, so a resume or restore can give it the identity's prompt
// again (agents_lead.go). A plain start records nothing.
func (msg AgentStartedMsg) withRole(role string, opts tmuxdesk.StartOptions) AgentStartedMsg {
	if opts.Program != tmuxdesk.ProgramCodex {
		msg.Flags = tmuxdesk.JoinFlags(opts.ExtraFlags) // a plain start keeps them too
	}
	if role == "" || opts.Program == tmuxdesk.ProgramCodex {
		return msg
	}
	msg.Role, msg.Permission = role, opts.Permission
	for i, a := range opts.Args {
		if a == "--effort" && i+1 < len(opts.Args) {
			msg.Effort = opts.Args[i+1]
		}
	}
	return msg
}

// startAgentWith is the command that starts the tmux session for ready
// options, in opts.Dir. first, when it is not empty, is typed in as the
// agent's first message (Codex only, see takeCodexPrompt). The result
// comes back as agentStartedMsg.
func (m *State) startAgentWith(opts tmuxdesk.StartOptions, projectID, first string, cut bool, role string) tea.Cmd {
	return m.startAgentAs(opts, projectID, first, cut, role, false)
}

// startAgentAs is startAgentWith; asSpecialist composes the prompt as the first
// start of an approved specialist (briefedAsSpecialist).
func (m *State) startAgentAs(opts tmuxdesk.StartOptions, projectID, first string, cut bool, role string, asSpecialist bool) tea.Cmd {
	start, ctx, timeout := m.branchStart(), m.agents.Ctx, m.host.StartTimeout()
	identify := m.Identifier()
	requested := opts.Name // the name the pick and an approval were saved under
	opts.Name = m.freeName(opts.Name)
	opts.ProjectID = projectID // written to the tmux session, so a restarted Arbor knows it
	return func() tea.Msg {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		brief := m.briefed
		if asSpecialist {
			brief = m.briefedAsSpecialist
		}
		st, err := start(callCtx, brief(opts, projectID))
		final := st.Name
		msg := AgentStartedMsg{Name: final, Pane: st.Pane, PID: st.PID, Program: opts.Program, Skip: opts.SkipPermissions, Model: opts.Model, Dir: opts.Dir, ProjectID: projectID, FirstMessage: first, PromptCut: cut, Requested: requested, Err: err}.withRole(role, opts)
		if err == nil {
			msg.Start, msg.Server = identify(callCtx, st.PID)
		}
		return msg
	}
}

// HandleAgentStarted reports the result of a start. The log line has the
// session name only, never the prompt file, model or folder.
func (m *State) HandleAgentStarted(msg AgentStartedMsg) tea.Cmd {
	m.agents.StartingAgent = false
	var finish tea.Cmd // an approved specialist's outcome, written off the UI thread (agents_specialists.go)
	if msg.SpecialistRequest != "" {
		finish = m.finishSpecialist(msg)
	}
	if msg.Err != nil {
		m.host.SetNotice(m.host.StartFailure("agent", msg.Err))
		return finish
	}
	if msg.Wt != nil {
		m.recordWorktreeStart(msg)
	}
	if msg.Wt != nil && msg.Pane == "" { // a start in a worktree carries the pane in its record
		msg.Pane, msg.PID = msg.Wt.Pane, msg.Wt.PID
	}
	if msg.Program == "" {
		msg.Program = programOf(msg.Runtime)
	}
	if msg.Wt != nil && msg.Dir == "" {
		msg.Dir = msg.Wt.Path
	}
	m.agents.Started[msg.Name] = StartedAgent{At: time.Now(), Skip: msg.Skip, ProjectID: msg.ProjectID, Pane: msg.Pane, PID: msg.PID, Start: msg.Start, Server: msg.Server, Program: msg.Program, Model: msg.Model, Dir: msg.Dir, Role: msg.Role, Effort: msg.Effort, Permission: msg.Permission, Flags: msg.Flags}
	m.host.LogEventIn(msg.ProjectID, "Agent "+common.Quoted(msg.Name)+" started") // filed under the project it was started for
	m.host.SetNotice(StartedNotice(msg))
	if p, ok := m.agents.picks[msg.Requested]; ok {
		delete(m.agents.picks, msg.Requested)
		if msg.SpecialistRequest == "" && p.inputs == m.agents.inputs && p.key == m.agents.CursorKey {
			m.pointAtStarted(msg.Name)
		}
	}
	if msg.FirstMessage != "" {
		return tea.Batch(m.pollNow(), m.sendFirstMessageCmd(msg.Name, msg.FirstMessage, msg.PromptCut), finish)
	}
	return tea.Batch(m.pollNow(), finish)
}

// startPick is a start the user made with c: the cursor's key and the count
// of the user's input when it was asked for.
type startPick struct {
	key    string
	inputs int
}

// notePick records a start the user made with c (the picker's last step),
// so its landing may move the cursor to it (HandleAgentStarted).
func (m *State) notePick(name string) {
	if m.agents.picks == nil {
		m.agents.picks = map[string]startPick{}
	}
	m.agents.picks[name] = startPick{key: m.agents.CursorKey, inputs: m.agents.inputs}
}

// NoteUserInput counts a key or click of the user. A start that lands after
// one does not move the cursor: the user may have picked another agent and be
// about to act on it.
func (m *State) NoteUserInput() { m.agents.inputs++ }

// pointAtStarted puts the cursor on the agent just started with c (its
// "starting" row), so r, Enter or :close pressed next act on it, and the
// cursor follows it to its listed row (followAgent). It runs only for a start
// the user made with c and only when nothing was typed or clicked since
// (HandleAgentStarted): a slow worktree start or a specialist approval never
// takes the cursor from the agent the user picked meanwhile.
func (m *State) pointAtStarted(name string) {
	for i, r := range m.AgentRows() {
		if r.TmuxName == name && r.Remote == nil && !r.Head && !r.Worker {
			a := &m.agents
			a.Cursor, a.CursorKey = i, r.Key
			a.cursorAgent, a.cursorAgentKey = m.rowAgent(r), r.Key
			return
		}
	}
}

// StartedNotice is the short line for the status bar after a start. tmux
// returns as soon as the pane exists, so claude may still be parked on a trust
// prompt (or, with skipped permissions, on the warning for that). The bar is
// one line and gets cut at 80 columns, so this form is short and the name is
// trimmed; startedDetail has the full explanation for the detail pane.
func StartedNotice(msg AgentStartedMsg) string {
	name := common.CleanLine(msg.Name, noticeNameRunes)
	if msg.Snapshot != "" { // an agent branch says which snapshot it came from
		out := "Started " + name + " from the snapshot at " + msg.Snapshot + "; stuck? Enter shows it"
		if msg.SnapWarn != "" {
			out += " Warning: " + msg.SnapWarn + "."
		}
		return out
	}
	return "Started " + name + "; stuck? Enter shows it"
}

// noticeNameRunes is the most of a session name a notice shows. A notice wraps,
// so the whole name fits; only an absurdly long one is cut.
const noticeNameRunes = common.MaxTitleRunes

// startedDetail is the long form of the start notice, shown in the detail
// pane of the agent's row while it is starting or not listed.
func startedDetail(skip bool) string {
	text := "If it doesn't appear in a few seconds, it may be waiting on a trust or permissions prompt: once it is listed, press Enter on it to show it beside Arbor and answer."
	if skip {
		return "Started with permission prompts skipped. " + text
	}
	return "Started. " + text
}
