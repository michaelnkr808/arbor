package agentsview

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the c key: a small picker for what kind of agent to start,
// then the question for its tmux session name, then the start.
//
// The idea in plain words: c asks "what flavor of agent?". It opens on one
// default row (a plain agent of the program last started, or the first one
// installed) and "More...". The full list is a few lines that shape that
// default row: Identity (which role to start, if any; a role is a job file
// with a backend, model and prompt, see roles.go), Program, Model, Effort and
// Permissions. The Model and Effort lines offer the program's own choices.
// Identity, Model and Effort each open a small pop-up window on top of the
// picker (agents_menu.go). The top row is the only line
// that starts a tmux agent; everything below it decides how. "New identity..."
// lives in the Identity pop-up (agents_menu.go), not here.

// LeadPromptVariable is the environment variable that carries the path of an
// agent's prompt file to the agent (and to hooks that run inside it).
const LeadPromptVariable = "ARBOR_LEAD_PROMPT"

// ChoiceKind says what a picker line starts.
type ChoiceKind int

const (
	ChoicePlain    ChoiceKind = iota // a plain agent of the Program line's program in tmux
	choiceRole                       // a tmux agent set up by a role (an entry of the Identity pop-up)
	choiceMore                       // "more…": opens the full list in place
	choiceIdentity                   // "Identity: none": Enter opens the pop-up of roles
	choiceModel                      // "Model: sonnet": Enter opens the pop-up of models
	choiceEffort                     // "Effort: default": Enter opens the pop-up of effort levels
	choicePerms                      // "Permissions: ask": Enter or Tab switches ask and skip for the agent to start
	choiceFlags                      // "Command": the claude command, then the owner's extra flags; Enter edits them
	choiceProgram
)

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
	// Model is the model the agent starts on; the picker sets it on every
	// line (see agentPicker.Model). ModelSet says the owner changed it in this
	// picker, and then it overrides the model a role names; when it
	// is false a role that names a model keeps it.
	Model    string
	ModelSet bool
	// Effort and EffortSet are the same for the effort level ("" is no flag),
	// one of the program's own levels.
	Effort    string
	EffortSet bool
	// Identity is the role the default row starts (nil: a plain agent of
	// the Program line's program). It is a choiceRole line of
	// agentPicker.Identities, carried on every line so the default row's
	// label and start can read it.
	Identity *AgentChoice
	// PickSkip is the picker's Permissions line: true starts the agent with
	// the permission prompts skipped. Every line carries it, like Model.
	PickSkip bool
	TabSkip  bool
	// Flags are the owner's extra flags for claude (the picker's Command line),
	// in tmuxdesk.JoinFlags form, "" for none. Every line carries them, like Model.
	Flags string
	// FlagsFrom is the identity the flags came from (agentPicker.FlagsFrom).
	FlagsFrom string
	// Where is what Enter does with the start, for the default row's label:
	// "new worktree" in a git repo, "project folder" elsewhere.
	Where string
	dir   string

	startProgram   string
	onProgram      string
	programMissing bool
	programRefusal string
	modelNote      string
	modelShown     string
	startModel     string
	effortLevels   bool
	from           *agentPicker
	asShown        bool
	effortMisfit   string
	effortNote     string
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
	return !c.PickSkip && c.roleSkips()
}

func startsSkipping(k programs.Kind, picked, role bool) bool {
	return k.Launch().SkipFlag != "" && (picked || role)
}

func (c AgentChoice) roleSkips() bool {
	if c.Identity == nil {
		return false
	}
	if c.unpicked() {
		return c.Identity.Skip
	}
	k := c.runKind()
	return startsSkipping(k, false, c.Identity.Skip || c.Identity.Role.On(k.ID).SkipPermissions)
}

func (c AgentChoice) pickSkips() bool {
	return !c.unpicked() && startsSkipping(c.runKind(), c.PickSkip, false)
}

// Label is the name shown in the picker.
func (c AgentChoice) Label() string {
	switch c.Kind {
	case ChoicePlain:
		if c.programStart() || c.Identity != nil && c.runWord() != runWordOf("", c.Identity) {
			return c.programLabel()
		}
		// the identity, model, effort and place are on the row, so nothing is
		// a surprise at Enter
		name := programName(c.startProgram)
		if c.Identity != nil {
			name = common.CleanLine(c.Identity.identityName(), 34)
		}
		if c.unpicked() {
			return name + " · " + strings.ToLower(pickProgramFirst[:1]) + pickProgramFirst[1:]
		}
		if c.effortMisfit != "" {
			name += " · " + cantStartWord
		}
		label := name + " · " + modelWord(c.rowModel())
		if k, ok := c.identityProgram(); ok && (k.IsCodex() || k.IsOpenCode() || k.Limited()) && c.Model == "" {
			label = name + " · " + k.Name
		}
		if c.Effort != "" {
			label += " · " + c.Effort
		}
		if c.Where != "" {
			label += " · " + c.Where
		}
		if c.pickSkips() {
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
		if c.unpicked() {
			return "Model: after the program"
		}
		if c.modelShown != "" {
			return "Model: " + c.modelShown
		}
		return "Model: " + modelWord(c.Model)
	case choiceEffort:
		if c.unpicked() {
			return "Effort: after the program"
		}
		if c.runKind().Launch().EffortFlag == "" {
			return "Effort: " + effortNotApplicable
		}
		if c.noEffortLevels() && c.Effort == "" {
			return "Effort: " + effortLevelsUnlisted
		}
		return "Effort: " + effortWord(c.Effort)
	case choicePerms:
		if c.onOpenCode() {
			return "Permissions: " + programs.ByProgram(c.runWord()).Warning
		}
		if k := c.startsKind(); k.IsOpenCode() {
			return "Permissions: " + k.Warning
		}
		skip := c.PickSkip || c.rolePermsSkip()
		if c.unpicked() && !skip {
			return "Permissions: after the program"
		}
		if mode := c.identityMode(); mode != "" && !skip {
			return "Permissions: " + mode
		}
		return "Permissions: " + c.runKind().PermissionWord(skip)
	case choiceFlags:
		return "Command"
	case choiceProgram:
		if c.unpicked() {
			return "Program: "
		}
		if logo := ui.ProgramLogo(programIDNamed(c.shownProgram())); logo != "" {
			return "Program: " + logo + " " + c.shownProgram()
		}
		return "Program: " + c.shownProgram()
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
			return "plain " + plainProgramName(c.startProgram)
		}
		if c.Identity.VariantOf != "" {
			return c.Identity.Detail()
		}
		return common.RoleDetail(c.identityOn())
	case choiceModel:
		if c.unpicked() {
			return ""
		}
		if k, ok := c.identityProgram(); c.onOpenCode() || ok && k.IsCodex() && c.Model == "" || c.modelNote != "" {
			return c.modelNote
		}
		if c.Identity != nil && c.identityOn().Model != "" {
			return c.sourceNote(c.identityOn().Model, c.Model, c.ModelSet)
		}
		if c.Model == "" {
			return c.runKind().Name + "'s own"
		}
		return ""
	case choiceEffort:
		if c.unpicked() {
			return ""
		}
		if c.effortMisfit != "" {
			return c.effortMisfit
		}
		if c.effortNote != "" {
			return c.effortNote
		}
		if c.Identity != nil && c.identityOn().Effort != "" {
			return c.sourceNote(c.identityOn().Effort, c.Effort, c.EffortSet)
		}
		k, ok := c.identityProgram()
		if !ok {
			k = c.runKind()
		}
		if len(k.Launch().Efforts) == 0 && !c.listsEffortLevels(k) {
			return k.Name
		}
		if c.Effort == "" {
			return k.Name + "'s own"
		}
		return ""
	case choicePerms:
		k := c.runKind()
		if stays := c.modeStays(); stays != "" {
			return stays
		}
		if c.programStart() && !k.AsksByDefault || c.startsKind().IsOpenCode() {
			return "fixed"
		}
		if c.programStart() && k.Limited() {
			if k.SkipFlag() == "" {
				return "fixed"
			}
			return "skip = " + k.SkipFlag()
		}
		if c.rolePermsSkip() {
			return "from " + common.CleanLine(c.Identity.identityName(), 24)
		}
		if k.IsCodex() {
			return "skip = no approvals, no sandbox"
		}
		if k.Limited() {
			if k.SkipFlag() == "" {
				return "fixed"
			}
			return "skip = " + k.SkipFlag()
		}
		return "skip = no prompts"
	case choiceFlags:
		return c.commandWord()
	case choiceProgram:
		return c.programDetail()
	case choiceMore:
		return "identity · program · model · effort · permissions · command"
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
		m.host.SetNotice("Kept the flags you typed; " + name + "'s extra_flags (" + common.CleanLine(flagwords.Shown(text), 60) + ") were not added: clear the Command line and pick " + name + " again to use them")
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

// programOptions are the start options of a plain agent of the Program
// line's program (any but Claude Code): its model, its effort and the
// permissions choice when the program asks by default.
func (c AgentChoice) programOptions() tmuxdesk.StartOptions {
	k := programs.ByProgram(c.startProgram)
	o := tmuxdesk.StartOptions{Program: c.startProgram, Model: c.Model}
	if c.startModel != "" {
		o.Model = c.startModel
	}
	if slices.Contains(k.Launch().Efforts, c.Effort) {
		o.Effort = c.Effort
	}
	o.SkipPermissions = startsSkipping(k, c.PickSkip, false)
	if !o.SkipPermissions {
		o.Sandbox = k.Launch().AskSandbox
	}
	return o
}

// runKind is the program the choice starts: an identity's own (Codex or a
// limited program) when it names one, else the Program line's.
func (c AgentChoice) runKind() programs.Kind {
	if k, ok := c.identityProgram(); ok {
		return k
	}
	return pickerKind(c.startProgram)
}

// commandWord is the claude command the picker's start will run, shortened:
// the program, the flags the Model, Effort and Permissions lines give, and an
// ellipsis for the ones Arbor adds itself (the agent's name, its prompt, the
// status line). The owner's extra flags are drawn after it, not here. A Codex
// identity runs codex, which takes no extra flags.
func (c AgentChoice) commandWord() string {
	if c.unpicked() {
		return ""
	}
	if c.programStart() {
		o := c.programOptions()
		o.Dir = c.dir
		return strings.Join(tmuxdesk.PickerProgramWords(o, c.Where == "new worktree"), " ")
	}
	if k, ok := c.identityProgram(); ok {
		if c.pickSkips() || c.roleSkips() {
			return k.Program + " " + k.Launch().SkipFlag + " …"
		}
		return k.Program + " …"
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
	} else if c.Identity != nil && c.identityOn().Permission != "" {
		words = append(words, c.runKind().Launch().PermissionFlag, common.CleanLine(c.identityOn().Permission, 20))
	}
	return strings.Join(append(words, "…"), " ")
}

// skipPermsWord is what the default row says when permission prompts are skipped.
const skipPermsWord = "skip perms"

func (c AgentChoice) identityMode() string {
	if c.Identity == nil || c.unpicked() {
		return ""
	}
	mode := c.identityOn().Permission
	if mode == "" || mode == "manual" {
		return ""
	}
	return common.CleanLine(mode, 20) + " mode"
}

func (c AgentChoice) modeStays() string {
	if c.Identity == nil || c.unpicked() || c.PickSkip {
		return ""
	}
	return c.Identity.Role.ModeStays(c.runKind().ID)
}

func (c AgentChoice) permissionSwitch() string {
	if mode := c.identityMode(); mode != "" {
		return mode + "/skip"
	}
	return c.runKind().PermissionSwitch()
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

func (p *agentPicker) namesMode() bool {
	return p.Identity != nil && p.Identity.Role.Permission != ""
}

func (m *State) skipOn(p *agentPicker) bool {
	if p.namesMode() {
		return p.skipFor == p.Identity.identityName()
	}
	return m.pickerSkip()
}

func (m *State) tabSkips(p *agentPicker) bool {
	return m.skipOn(p) && (p.namesMode() || m.agents.PickerSkip != nil)
}

func (c AgentChoice) skipChosen() bool { return c.TabSkip && !c.Role.SkipPermissions }

// syncPicker puts the picker's own choices (Identity, Model, Effort and the
// Permissions line) on every line, so the default row's label and the start
// read them from the line. Call it after any of them changes.
func (m *State) syncPicker(p *agentPicker) {
	p.foldIdentityVariant()
	p.fitEffort()
	skip := m.skipOn(p)
	missing := p.runWord() != "" && m.programMissing(p.runWord())
	refusal := m.programProblem(p)
	for _, list := range [][]AgentChoice{p.Choices, p.Full} {
		for i := range list {
			c := &list[i]
			c.Model, c.ModelSet, c.Effort, c.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
			c.Identity, c.PickSkip, c.Flags, c.FlagsFrom = p.Identity, skip, p.Flags, p.FlagsFrom
			c.startProgram, c.programMissing, c.programRefusal = p.pickedProgram, missing, refusal
			c.effortMisfit, c.effortNote = p.identityEffortMisfit(), p.effortUnchecked()
			if p.onOpenCode() {
				c.Model, c.modelNote = p.OCModel, listedModelNote(p, p.OCModel)
			} else if p.listsModels() {
				c.modelNote = listedModelNote(p, p.Model)
			} else {
				c.modelNote = ""
			}
			c.modelShown, c.startModel, c.effortLevels = "", "", false
			if p.modelsFor == p.runWord() {
				_, _, _, _, c.effortLevels = p.catalogEfforts()
				c.startModel = variantModel(p.models, c.Model, c.Effort)
			}
			if programs.ByProgram(p.runWord()).Launch().ListedEfforts && c.startModel == "" && c.effortMisfit == "" && (p.Identity == nil || p.dropsListedEffort()) {
				c.Effort = ""
			}
			if lm, ok := p.listedModel(c.Model); ok && !p.onOpenCode() && lm.Display != "" {
				c.modelShown = common.CleanLine(lm.Display, 34)
			}
			if c.Kind == ChoicePlain { // the default row skips when its role does
				c.Skip = c.roleSkips()
			}
		}
	}
}

// togglePickerSkip is Tab: switch ask and skip for the rest of this run of
// Arbor (it is not saved; default_permissions is the only way to make skip
// the starting point). On an identity that names a mode it switches for this
// picker and that identity alone.
func (m *State) togglePickerSkip(p *agentPicker) {
	skip := !m.skipOn(p)
	switch {
	case !p.namesMode():
		m.agents.PickerSkip = &skip
	case skip:
		p.skipFor = p.Identity.identityName()
	default:
		p.skipFor = ""
	}
	m.syncPicker(p)
}

// markSkips sets the skip tag of every role choice from the options it would
// really start with (a dry run: nothing is written).
func (m *State) markSkips(choices []AgentChoice) {
	for i, c := range choices {
		if c.Kind == choiceRole {
			opts, _ := m.host.CheckAgentStart(c.Role.Name)
			choices[i].Skip = opts.SkipPermissions || anyProgram(&c) && c.Role.SkipPermissions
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
	// chosen; nil means none, a plain agent of the Program line's program. It
	// starts at none every time the picker opens.
	Identities []AgentChoice
	Identity   *AgentChoice
	// Menu is the pop-up window on top of the picker, nil when none is open.
	Menu   *pickerMenu
	Cursor int
	Target startTarget // the project it starts in; zero is the open project

	pickedProgram string
	programSet    bool
	OCModel       string
	starts, kept  map[string]programPick
	Note          string
	models        listedModels
	modelsFor     string
	parked        map[string]listedModels
	fetches       int
	epoch         int
	fetchCtx      context.Context
	fetchCancel   context.CancelFunc
	cameBack      bool
	armInputs     int
	armKey        string
	armPasted     bool
	skipFor       string
}

// agentPickerOpen reports whether the picker covers the app.
func (m *State) agentPickerOpen() bool { return m.agents.Picker != nil }

// pickerRefusalFor explains why c can't open the picker for a target project,
// or returns "". Another project has a folder by the time it is a target, so only the open project can be
// Personal.
func (m *State) pickerRefusalFor(t startTarget) string {
	switch {
	case !m.claudeEnabled():
		return "Claude Code wasn't found on PATH, so an agent can't start"
	case len(m.installedPrograms()) == 0:
		return noProgramReason()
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
		m.host.SetNotice("Could not read the identities: " + err.Error())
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
			list[i].dir = m.orOpen(target).Dir
		}
	}
	m.markSkips(choices)
	m.markSkips(identities)
	p := &agentPicker{Full: choices, Identities: identities, Target: target}
	p.DefaultModel, p.DefaultEffort = m.host.AgentModelSetting(), m.agentEffortSetting()
	mem := m.pickerMemory()
	p.pickStarts(mem)
	// One default row and "more…": the first row is the right answer almost
	// every time, so the picker should not look like a decision.
	p.Choices = []AgentChoice{choices[0], {Kind: choiceMore}}
	cmd := m.cycleProgram(p, m.openingProgram(mem))
	m.agents.Picker.stopFetches()
	m.agents.Picker = p
	return cmd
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
		{Kind: ChoicePlain}, {Kind: choiceIdentity}, {Kind: choiceProgram}, {Kind: choiceModel}, {Kind: choiceEffort}, {Kind: choicePerms}, {Kind: choiceFlags},
	}
}

// foldRoleName is Arbor's own folding role (agentops/roleprovider.go): a
// headless role the folder runs, never an agent to start.
const foldRoleName = "Fold"

// startsAsAgent says a role can be picked in the Identity pop-up: an agent role,
// or any Claude Code role that is not a review (a headless one starts as an
// ordinary interactive Claude Code agent here). Fold is Arbor's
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
	case workspace.RoleWorker:
		return false
	}
	return false
}

// BuildIdentities lists a line for every role the Identity pop-up offers (see
// startsAsAgent) and the Worker, each variant right under the role it was made from.
func (m *State) BuildIdentities(roles []workspace.Role) []AgentChoice {
	var out []AgentChoice
	listed := map[int]bool{} // roles index -> a line was made for it
	worker, _ := workspace.WorkerOf(roles)
	for _, slot := range workspace.ArrangeRoles(roles) {
		role := roles[slot.Index]
		if !startsAsAgent(role) && (role.File != worker.File || !role.HasPlaceLine()) {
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
			env, flags := tmuxdesk.SplitEnvText(c.Flags)
			pc.Pre, pc.Tail = flagwords.Shown(env), flagwords.Shown(flags)
			if k := pickerKind(c.runWord()); c.FlagsFrom != "" && k.Known() && !k.IsClaudeCode() {
				pc.Detail += " · extra_flags apply to Claude Code only, not " + k.Name
			}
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
			view.PermsSwitch = c.permissionSwitch()
		case choiceMore:
			pc.Lead, pc.Enter = " ", "↵ more"
		case choicePerms:
			pc.Enter = "↵/Tab " + c.permissionSwitch()
		case choiceRole:
			pc.Lead, pc.Enter = "", "↵ start"
		case choiceFlags:
			switch k := pickerKind(c.runWord()); {
			case k.Has(programs.ExtraFlags):
				pc.Enter = "↵ edit flags"
			case p.Flags != "" && p.FlagsFrom == "":
				pc.Enter = "↵ clear flags"
			default:
				pc.Enter = "↵ why no flags"
			}
		case choiceProgram:
			pc.Enter = "↵ next program"
		case choiceIdentity, choiceModel, choiceEffort:
			// the setting lines: a pop-up changes them
		}
		m.programLine(c, &pc)
		pc.Detail = programKeysDetail(c, pc.Detail)
		pc.Gap = i > 0 && isSettingKind(c.Kind) && !isSettingKind(p.Choices[i-1].Kind)
		view.Choices = append(view.Choices, pc)
	}
	view.Perms = !p.onOpenCode()
	view.Menu = m.menuView(p)
	if p.Flags != "" { // flags the start would refuse (an identity's extra_flags) say why in the picker itself
		if _, why := m.extraFlagWords(p.Flags); why != "" {
			view.Note = why + " (Enter on Command edits them)"
		}
	}
	view.Note = joinNotes(view.Note, m.programNote(p))
	if why := p.listFailure(); why != "" && p.Cursor < len(p.Choices) && p.Choices[p.Cursor].Kind == choiceModel {
		view.Note = joinNotes(view.Note, why)
	}
	if p.Cursor < len(p.Choices) && p.Choices[p.Cursor].Kind == choicePerms && p.Choices[p.Cursor].modeStays() != "" {
		c := p.Choices[p.Cursor]
		view.Note = joinNotes(view.Note, c.Identity.Role.ModeElsewhere(c.runKind().ID)+".")
	}
	view.Warning = p.warning()
	return view
}

// keysDetail is what the Program line says of a program that keeps the
// person's keys (programs.Launch.KeepsKeys) when it says nothing else.
const keysDetail = "gets your API key variables"

func programKeysDetail(c AgentChoice, detail string) string {
	if c.Kind == choiceProgram && detail == "" && programs.ByID(programIDNamed(c.shownProgram())).Launch().KeepsKeys {
		return keysDetail
	}
	return detail
}

// isSettingKind says a line shapes the agent to start instead of starting
// something: the lines drawn apart from the start lines.
func isSettingKind(k ChoiceKind) bool {
	return k == choiceIdentity || k == choiceProgram || k == choiceModel || k == choiceEffort || k == choicePerms || k == choiceFlags
}

// skipWarnWord is the part of a row's label drawn in the warning colour.
func skipWarnWord(c AgentChoice) string {
	if c.Kind == choicePerms {
		return c.runKind().PermissionWord(true)
	}
	return skipPermsWord
}

// HandlePickerKey handles a key while the picker is open.
func (m *State) HandlePickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.agents.Picker
	p.cameBack = false
	if p.Menu != nil { // a pop-up is open on top of the picker: it takes every key
		return m.menuKey(p, msg)
	}
	p.Note = ""
	if cmd, used := m.pickerMotion(msg); used {
		return cmd
	}
	switch msg.String() {
	case "esc":
		m.closePicker()
	case "j", "down":
		p.Cursor = min(p.Cursor+1, len(p.Choices)-1)
	case "k", "up":
		p.Cursor = max(p.Cursor-1, 0)
	case "tab": // ask or skip permissions
		if note := p.fixedNote(choicePerms); note != "" {
			p.Note = note
			return nil
		}
		m.togglePickerSkip(p)
	case "enter":
		return m.pickerEnter(p)
	}
	return nil
}

// pickerEnter is Enter on the line under the cursor.
func (m *State) pickerEnter(p *agentPicker) tea.Cmd {
	choice := p.Choices[p.Cursor]
	if note := p.fixedNote(choice.Kind); note != "" {
		p.Note = note
		return nil
	}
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
		var cmd tea.Cmd
		if choice.Kind == choiceModel {
			if p.models.state == fetchFailed && !p.models.shown {
				p.models.shown = true
			} else {
				cmd = m.fetchModels(p)
			}
		}
		m.openMenu(p, choice.Kind)
		return cmd
	case choiceProgram:
		p.programSet = true
		return m.cycleProgram(p)
	case ChoicePlain:
		if why := m.programProblem(p); why != "" {
			p.Note = why
			m.host.SetNotice(why)
			return nil
		}
		if choice.onOpenCode() && choice.programStart() {
			choice.Model, choice.from = p.OCModel, p
			m.armPicker(choice)
			m.closePicker()
			return m.chooseAgent(choice)
		}
		if choice.programStart() {
			choice.Model, choice.ModelSet, choice.Effort, choice.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
			choice.PickSkip, choice.TabSkip, choice.from = m.pickerSkip(), m.tabSkips(p), p
			m.armPicker(choice)
			m.closePicker()
			return m.chooseAgent(choice)
		}
		if p.Identity != nil { // the default row starts the chosen role, on the Program line's program
			chosen := *p.Identity
			chosen.Target, chosen.Where = choice.Target, choice.Where
			chosen.onProgram, chosen.startModel, chosen.asShown = pickerKind(p.runWord()).ID, choice.startModel, true
			choice = chosen
		}
	default:
		// a role line starts the agent directly
	}
	choice.Model, choice.ModelSet, choice.Effort, choice.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
	if p.onOpenCode() {
		choice.Model = p.OCModel
	}
	choice.PickSkip, choice.TabSkip = m.skipOn(p), m.tabSkips(p)
	choice.Flags, choice.FlagsFrom = p.Flags, p.FlagsFrom // the Command line's flags go with a role too (the identity's own copy never carried them)
	if choice.startsKind().IsOpenCode() {
		choice.from = p
		m.armPicker(choice)
	}
	m.closePicker()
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
	case choiceProgram:
		return nil
	case ChoicePlain, choiceRole:
		// these start a tmux agent, below
	}
	return m.askAgentName(c)
}

// askAgentName checks a tmux agent can start, then asks for its session name,
// pre-filled with the project folder's name.
func (m *State) askAgentName(c AgentChoice) tea.Cmd {
	if reason := m.pickerRefusalFor(c.Target); reason != "" {
		return m.refuseBack(c, reason)
	}
	if c.Kind != choiceRole {
		if reason := m.tmuxRefusalFor(c.startProgram); reason != "" {
			return m.refuseBack(c, reason)
		}
	}
	// A role that can't start says so now, before the name is asked for.
	if c.Kind == choiceRole {
		if c.onProgram == "" && c.Role.Backend == "" {
			m.host.SetNotice(pickProgramReason(c.Role.Name))
			return nil
		}
		opts, problem := m.checkRoleOn(c.Role.Name, c.onProgram)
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

// AgentNameLabel is the label of the name question's text box.
func (m *State) AgentNameLabel() string { return "Name: " }

// NamePromptView is the name question as the box that replaces the picker
// draws it. In a git repo Enter starts the agent in its own worktree and ^F in
// the project folder; elsewhere Enter starts it in the folder. Both apply to
// every program, OpenCode included (acceptAgentNameIn does not look at it).
func (m *State) NamePromptView() ui.NamePrompt {
	view := ui.NamePrompt{Input: m.agents.Prompt.Input.View(), Warning: m.NameQuestionWarning(), Hints: ui.Hints("Esc cancel", "↵ start")}
	if c := m.agents.Prompt.agent; c != nil {
		where := m.orOpen(c.Target)
		view.Where = "in " + ui.OneLine(common.DisplayPath(where.Dir, m.host.UserHome()))
		if where.Name != "" {
			view.Where = "Start in: " + ui.OneLine(where.Name) + "  " + ui.OneLine(common.DisplayPath(where.Dir, m.host.UserHome()))
		}
		if isGitRepo(where.Dir) {
			view.Hints = ui.Hints("Esc cancel", "↵ new worktree", "^F project folder")
		}
	}
	return view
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
	if why := m.pasteRefusal(choice); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	m.host.CloseClaudePrompt()
	if choice == nil {
		return nil
	}
	m.armPicker(*choice)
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
	opts, problem := m.agentOptions(c, name)
	// Every fresh Claude start names its conversation after the tmux session it
	// lands in (--name), so the Arbor name is the agent's name from the first
	// minute and other agents message it by that name. A Codex start ignores it.
	opts.NameAsSession = opts.Program != tmuxdesk.ProgramCodex && !programs.ByProgram(opts.Program).IsOpenCode() && !programs.ByProgram(opts.Program).Limited()
	return opts, problem
}

func (m *State) agentOptions(c AgentChoice, name string) (tmuxdesk.StartOptions, string) {
	dir := m.orOpen(c.Target).Dir
	if c.Kind != choiceRole && c.startProgram != "" {
		if ok, why := programs.ByProgram(c.startProgram).May(programs.StartPicker); !ok {
			return tmuxdesk.StartOptions{}, why
		}
		opts := tmuxdesk.StartOptions{Program: c.startProgram, Name: name, Dir: dir}
		pick := c.programOptions()
		opts.Model, opts.Effort, opts.SkipPermissions, opts.Sandbox = pick.Model, pick.Effort, pick.SkipPermissions, pick.Sandbox
		return opts, ""
	}
	if c.Kind != choiceRole {
		opts := tmuxdesk.StartOptions{Name: name, Dir: dir, Model: c.Model, Args: tmuxdesk.WithClaudeEffort(nil, c.Effort), SkipPermissions: c.pickSkips()}
		flags, problem := m.extraFlagWords(c.Flags)
		opts.ExtraFlags = flags
		return opts, problem
	}
	resolve := m.host.ResolveAgentStart
	if c.onProgram != "" {
		resolve = func(role string) (tmuxdesk.StartOptions, string) { return m.resolveRoleOn(role, c.onProgram) }
	}
	opts, problem := resolve(c.Role.Name)
	claude := opts.Program != tmuxdesk.ProgramCodex && !programs.ByProgram(opts.Program).Limited() && !programs.ByProgram(opts.Program).IsOpenCode()
	switch {
	case problem != "":
	case c.Flags != "" && !claude && c.FlagsFrom == "":
		return opts, "Extra flags are for Claude Code agents only. Clear them on the Command line to start " + common.CleanLine(c.Role.Name, 24)
	case claude:
		opts.ExtraFlags, problem = m.extraFlagWords(c.Flags)
	}
	if startsSkipping(pickerKind(opts.Program), c.PickSkip, false) { // the picker's Permissions line turns skip on for a role too; it never turns it off
		opts.SkipPermissions, opts.Permission = true, ""
		if opts.Program == tmuxdesk.ProgramCodex {
			opts.Sandbox = "" // the Codex bypass flag and --sandbox can't be given together
		}
	}
	opts.Name = name
	opts.Dir = dir // resolveAgentStart sets no folder: the target project's
	if k := programs.ByProgram(opts.Program); (k.IsCodex() || k.IsOpenCode() || k.Limited()) && c.onProgram != "" {
		c.modelAndEffort(&opts, k.Launch())
	}
	if k := programs.ByProgram(opts.Program); !k.IsCodex() && !k.Limited() && !k.IsOpenCode() { // the Claude model and effort never go to Codex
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

func (c AgentChoice) modelAndEffort(opts *tmuxdesk.StartOptions, l programs.Launch) {
	on := c.Role.On(c.onProgram)
	if c.ModelSet || opts.Model == "" || c.asShown && c.Model != on.Model {
		opts.Model = c.Model
	}
	known := l.ListedEfforts || slices.Contains(l.Efforts, c.Effort)
	switch {
	case c.asShown && (c.EffortSet || c.Effort != on.Effort) && (c.Effort == "" || known), c.Effort != "" && known && (c.EffortSet || opts.Effort == ""):
		opts.Effort = c.Effort
	}
	if l.ListedEfforts && c.ModelSet && c.Model == "" && (!c.asShown || c.EffortSet || on.Effort == "") {
		opts.Effort = ""
	}
	if c.startModel != "" {
		opts.Model, opts.Effort = c.startModel, ""
	}
}

// startAgent starts the tmux session as a command, since it takes a moment.
// Its result comes back as agentStartedMsg.
func (m *State) startAgent(c AgentChoice, name string) tea.Cmd {
	opts, problem := m.AgentOptions(c, name)
	if problem == "" {
		problem = m.pickedStartProblem(c)
	}
	if problem != "" {
		return m.refuseBack(c, problem)
	}
	// A Codex agent has no prompt flag: its prompt is read now and typed in as
	// the first message once the agent is up (see agents_codex.go).
	first, cut, problem := takeCodexPrompt(&opts)
	if problem != "" {
		return m.refuseBack(c, problem)
	}
	note := m.rememberPick(c)
	m.agents.StartingAgent = true
	m.host.SetNotice("Starting " + common.CleanLine(name, common.MaxTitleRunes) + "...")
	m.notePick(opts.Name)
	m.notePickerBack(opts.Name, c)
	return withPickNote(m.startAgentAt(opts, m.orOpen(c.Target).Id, first, cut, roleOf(c), startPos{named: c.ModelSet}, nil), note)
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
	msg.Effort = opts.Effort
	if opts.Program != tmuxdesk.ProgramCodex {
		msg.Flags = tmuxdesk.JoinFlags(opts.ExtraFlags) // a plain start keeps them too
	}
	if role == "" {
		return msg
	}
	msg.Role = role
	if opts.Program == tmuxdesk.ProgramCodex {
		return msg
	}
	msg.Permission = opts.Permission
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
	return m.startAgentAt(opts, projectID, first, cut, role, startPos{specialist: asSpecialist}, nil)
}

func (m *State) startAgentAt(opts tmuxdesk.StartOptions, projectID, first string, cut bool, role string, pos startPos, wt *worktreeStart) tea.Cmd {
	start, ctx, timeout := m.branchStart(), m.agents.Ctx, m.host.StartTimeout()
	identify := m.Identifier()
	requested := opts.Name // the name the pick and an approval were saved under
	opts.Name = m.freeName(opts.Name)
	m.givenNames(&opts, requested)
	opts.ProjectID = projectID // written to the tmux session, so a restarted Arbor knows it
	var g gitOps
	if wt != nil {
		var err error
		if g, err = m.branchGit(); err != nil {
			return func() tea.Msg { return AgentStartedMsg{ProjectID: projectID, Requested: requested, Err: err} }
		}
		timeout += time.Minute
	}
	return func() tea.Msg {
		began := time.Now()
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		opts, err := listedEffortModel(callCtx, opts)
		if err != nil {
			return AgentStartedMsg{ProjectID: projectID, Requested: requested, Err: err}
		}
		plain := first == "" && len(opts.Args) == 0 && handsLines(programs.ByProgram(opts.Program))
		first, cut := first, cut
		opts, first, cut = m.placedFirst(opts, projectID, role, first, cut, pos)
		briefedOpts, left, linesCut := m.briefedCut(opts, projectID, pos)
		typed, typedLeft, typedCut := m.typedBriefedAt(opts, first, projectID, pos, true)
		left, linesCut = firstText(left, typedLeft), firstText(linesCut, typedCut)
		var st tmuxdesk.Started
		var made *WorktreeMade
		note := AgentStartedMsg{Program: opts.Program, Skip: opts.SkipPermissions, Model: opts.Model, Dir: opts.Dir, ProjectID: projectID, Requested: requested, Began: began}.withRole(role, opts)
		if wt != nil {
			note.Runtime, note.Wt = programs.ByProgram(programOf(opts.Program)).Runtime, &WorktreeMade{Title: wt.title, ParentName: wt.parent}
		}
		note.ModelFrom = m.startedModelFrom(callCtx, opts, role, pos)
		note.SpecialistRequest, note.SpecialistAttempt, note.Worker = pos.request, pos.attempt, pos.worker
		asked := &newStart{msg: note, first: firstMessageOf(typed, pos.worker)}
		startCtx := linesOnly(withNewStart(callCtx, asked), opts, briefedOpts)
		if wt == nil {
			st, err = startNamed(startCtx, start, briefedOpts)
		} else {
			made, st, err = startInOwnWorktree(startCtx, g, start, projectID, *wt, briefedOpts)
		}
		final := st.Name
		msg := AgentStartedMsg{RulesLeft: left, Name: final, Pane: st.Pane, PID: st.PID, Program: opts.Program, Skip: opts.SkipPermissions, Model: opts.Model, Dir: opts.Dir, ProjectID: projectID, FirstMessage: tmuxdesk.CleanSendText(typed), PromptCut: cut, LinesCut: linesCut, Requested: requested, Err: err, Began: began, first: asked.first, late: asked.late, plain: plain}.withRole(role, opts)
		msg.ModelFrom = note.ModelFrom
		if err == nil {
			asked.first.lines = plain
			m.noteTold(asked.first, typed != "", opts, projectID, st, pos, linesCut)
			msg.Start, msg.Server = identify(callCtx, st.PID)
			msg.Conv = st.SessionID
		}
		if made != nil {
			made.Start, made.Server = msg.Start, msg.Server
			msg.Wt, msg.Dir, msg.Runtime = made, made.Path, opts.Program
		}
		return msg
	}
}

// HandleAgentStarted reports the result of a start. The log line has the
// session name only, never the prompt file, model or folder.
func (m *State) HandleAgentStarted(msg AgentStartedMsg) tea.Cmd {
	m.agents.StartingAgent, m.agents.startFailed = false, msg.Err != nil
	if strings.Contains(m.host.Notice(), agentStarting) {
		defer func() { m.addToNotice(keyMissedNote) }()
	}
	msg.SkipChosen = m.starts.takeChosen(msg.Requested) || msg.SkipChosen
	var finish tea.Cmd // an approved specialist's outcome, written off the UI thread (agents_specialists.go)
	switch {
	case msg.SpecialistRequest != "" && msg.Worker != nil:
		finish = m.finishWorker(msg)
	case msg.SpecialistRequest != "":
		finish = m.finishSpecialist(msg)
	}
	if refused := copyRefusedIn(msg.Err); refused != nil {
		if !m.agents.Stopped {
			m.tellRefused(msg, refused)
		}
		m.remoteStarted(msg)
		return finish
	}
	if msg.Err != nil {
		m.host.SetNotice(m.host.StartFailure("agent", msg.Err))
		back := m.backToPicker(msg)
		m.addToNotice(msg.PickNote)
		m.remoteStarted(msg)
		return tea.Batch(finish, back)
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
	delete(m.agents.backs, msg.Requested)
	m.agents.Started[msg.Name] = msg.startedAgent()
	m.host.LogEventIn(msg.ProjectID, "Agent "+common.Quoted(msg.Name)+" started") // filed under the project it was started for
	notice := StartedNotice(msg)
	if msg.SpecialistRequest == "" {
		notice = workspace.WithRulesLeft(notice, common.CleanLine(msg.Name, common.MaxTitleRunes), msg.RulesLeft)
	}
	m.host.SetNotice(notice)
	m.addToNotice(msg.PickNote)
	if p, ok := m.agents.picks[msg.Requested]; ok {
		delete(m.agents.picks, msg.Requested)
		if msg.SpecialistRequest == "" && p.inputs == m.agents.inputs && p.key == m.agents.CursorKey {
			m.pointAtStarted(msg.Name)
		}
	}
	m.remoteStarted(msg)
	m.nameHelperNotes(msg.Name)
	if msg.FirstMessage != "" {
		if m.agents.typingFirst == nil {
			m.agents.typingFirst = map[string]bool{}
		}
		m.agents.typingFirst[msg.Name] = true
		send := m.sendFirstMessageCmd(msg.Name, msg.FirstMessage, msg.PromptCut, msg.LinesCut, msg.Worker != nil, msg.plain, msg.first)
		if programs.ByProgram(msg.Program).MakesCopyWorktree() {
			send = m.sendFirstReplyCmd(msg)
		}
		return tea.Batch(m.pollNow(), withPickNote(send, msg.PickNote), finish)
	}
	return tea.Batch(m.pollNow(), finish)
}

func (msg AgentStartedMsg) startedAgent() StartedAgent {
	program := msg.Program
	if program == "" {
		program = programOf(msg.Runtime)
	}
	return StartedAgent{At: time.Now(), Began: msg.Began, Skip: msg.Skip, SkipChosen: msg.Skip && msg.SkipChosen, ProjectID: msg.ProjectID, Pane: msg.Pane, PID: msg.PID, Start: msg.Start, Server: msg.Server, Program: program, Model: msg.Model, ModelFrom: msg.ModelFrom, Dir: msg.Dir, Role: msg.Role, Effort: msg.Effort, Permission: msg.Permission, Flags: msg.Flags, Lost: msg.Lost, Asked: msg.Requested, Conv: msg.Conv}
}

// startPick is a start the user made with c: the cursor's key and the count
// of the user's input when it was asked for.
type startPick struct {
	key    string
	inputs int
	back   *agentPicker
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
	if msg.PromptCut && msg.FirstMessage == "" && msg.LinesCut != "" {
		return "Started " + name + " with only the start of its identity's prompt and without its " + msg.LinesCut + " (they did not fit); stuck? Enter shows it"
	}
	if msg.PromptCut && msg.FirstMessage == "" {
		return "Started " + name + " with only the start of its identity's prompt (the rest did not fit); stuck? Enter shows it"
	}
	if msg.LinesCut != "" && msg.plain {
		return "Started " + name + ", but " + cutWords(msg.LinesCut) + " did not fit; stuck? Enter shows it"
	}
	if msg.LinesCut != "" && !msg.PromptCut {
		return "Started " + name + " with its whole identity prompt, but " + cutWords(msg.LinesCut) + " did not fit; stuck? Enter shows it"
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

func programIDNamed(name string) string {
	for _, k := range programs.All() {
		if k.Name == name {
			return k.ID
		}
	}
	return ""
}
