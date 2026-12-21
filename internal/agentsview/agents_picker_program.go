package agentsview

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var pickerPrograms = pickerProgramWords()

func pickerProgramWords() []string {
	var out []string
	for _, k := range programs.All() {
		if k.Allows(programs.StartPicker) {
			out = append(out, pickerWord(k))
		}
	}
	return out
}

const (
	effortNotApplicable  = "doesn't apply"
	effortLevelsUnlisted = "no levels listed"
	cantStartWord        = "can't start"
	noAskWord            = "does not ask"
	notInstalled         = "not installed"
)

func programName(program string) string { return pickerKind(program).Name }

func (c AgentChoice) shownProgram() string { return shownProgramFor(c.startProgram, c.Identity) }

func shownProgramFor(program string, identity *AgentChoice) string {
	if program == "" && identity != nil && identity.Role.Backend == workspace.BackendCodex {
		return programName(tmuxdesk.ProgramCodex)
	}
	if k := programs.ByID(backendOf(identity)); program == "" && (k.Limited() || k.IsOpenCode()) {
		return k.Name
	}
	return programName(program)
}

func (c AgentChoice) programStart() bool {
	if !programs.ByProgram(c.startProgram).Known() {
		return false
	}
	codexRole := c.Identity != nil && c.Identity.Role.Backend == workspace.BackendCodex
	openCodeRole := c.Identity != nil && c.Identity.Role.Backend == workspace.BackendOpenCode
	return !(programs.ByProgram(c.startProgram).IsCodex() && codexRole) && !(programs.ByProgram(c.startProgram).IsOpenCode() && openCodeRole)
}

func (c AgentChoice) programLabel() string {
	k := programs.ByProgram(c.startProgram)
	label := k.Name
	switch {
	case c.programRefusal != "":
		label += " · " + cantStartWord
	case !k.AsksByDefault:
		label += " · " + noAskWord
	}
	if c.modelShown != "" {
		label += " · " + c.modelShown
	} else {
		label += " · " + modelWord(common.CleanLine(c.Model, 60))
	}
	if c.Effort != "" {
		label += " · " + c.Effort
	}
	if c.Where != "" {
		label += " · " + c.Where
	}
	if k.Limited() && c.PickSkip {
		label += " · " + skipPermsWord
	}
	return label
}

func (c AgentChoice) programDetail() string {
	switch k := programs.ByProgram(c.startProgram); {
	case !k.Known():
		return ""
	case c.programMissing:
		return notInstalled
	}
	return ""
}

func (m *State) programMissing(program string) bool {
	if m.desk == nil {
		return true
	}
	_, err := m.desk.FindProgram(program)
	return err != nil
}

func (m *State) programProblem(p *agentPicker) string {
	if !p.picksProgram() && p.Identity == nil && !m.installed(p.pickedProgram) {
		return notInstalledReason(pickerKind(p.pickedProgram))
	}
	if !p.picksProgram() {
		return ""
	}
	k := programs.ByProgram(p.pickedProgram)
	switch {
	case k.IsCodex() && p.Identity != nil && !m.identityIsCodex(*p.Identity):
		own := shownProgramFor("", p.Identity)
		return common.CleanLine(p.Identity.identityName(), 24) + " starts " + own + ", not Codex: set Program back to " + own + " to start it"
	case k.IsCodex() && p.Identity != nil:
		return ""
	case k.IsOpenCode() && p.Identity != nil && backendOf(p.Identity) != workspace.BackendOpenCode:
		own := shownProgramFor("", p.Identity)
		return common.CleanLine(p.Identity.identityName(), 24) + " starts " + own + ", not OpenCode: set Program back to " + own + " to start it"
	case k.IsOpenCode() && p.Identity != nil:
		return ""
	case p.Identity != nil && k.Limited():
		return common.CleanLine(p.Identity.identityName(), 24) + " starts " + shownProgramFor("", p.Identity) + ": " + strings.ToLower(k.Article()) + " " + k.Name + " agent starts from an identity whose backend is " + k.ID + ", so set Program back to start this one"
	case p.Identity != nil:
		return k.Rule(programs.StartIdentity).Reason
	}
	if ok, why := k.May(programs.StartPicker); !ok {
		return why
	}
	if m.programMissing(p.pickedProgram) {
		return notInstalledReason(k)
	}
	if p.Flags != "" {
		return "Extra flags are for Claude Code agents only. Clear them on the Command line to start " + k.Name
	}
	if k.Limited() && m.pickerSkip() && k.SkipFlag() == "" {
		return programFixedNote(k, choicePerms)
	}
	if p.onOpenCode() && p.OCModel != "" {
		if err := tmuxdesk.CheckOpenCodeModel(p.OCModel); err != nil {
			return err.Error()
		}
	}
	return ""
}

func (m *State) cycleProgram(p *agentPicker, to ...string) tea.Cmd {
	shown := func() string { return shownProgramFor(p.pickedProgram, p.Identity) }
	was := shown()
	perProgram := p.Identity == nil && p.starts != nil
	if perProgram && len(to) == 0 {
		p.keepPick()
	}
	for range pickerPrograms {
		next := pickerPrograms[(slices.Index(pickerPrograms, p.pickedProgram)+1)%len(pickerPrograms)]
		if len(to) > 0 {
			next = to[0]
		}
		p.pickedProgram = next
		if len(to) > 0 {
			break
		}
		if programs.ByProgram(p.pickedProgram).Limited() && (p.Identity != nil || m.programMissing(p.pickedProgram)) {
			continue
		}
		if m.claudeMissing() && m.missingInCycle(p) {
			continue
		}
		if shown() != was || p.Identity != nil && p.pickedProgram == "" && m.claudeMissing() {
			break
		}
	}
	if perProgram {
		p.loadPick()
	}
	cmd := m.fetchModels(p)
	m.syncPicker(p)
	return cmd
}

func (m *State) programNote(p *agentPicker) string {
	refusal := ""
	if len(p.Choices) > 0 {
		refusal = p.Choices[0].programRefusal
	}
	return joinNotes(p.Note, refusal)
}

func (p *agentPicker) warning() string {
	if k := programs.ByID(backendOf(p.Identity)); k.IsOpenCode() && (p.pickedProgram == "" || p.onOpenCode()) {
		return k.Warning
	}
	if !p.picksProgram() {
		return ""
	}
	return programs.ByProgram(p.pickedProgram).Warning
}

func (p *agentPicker) fixedNote(kind ChoiceKind) string {
	if k := programs.ByID(backendOf(p.Identity)); k.IsOpenCode() && p.pickedProgram == "" {
		return programFixedNote(k, kind)
	}
	if !p.picksProgram() {
		return ""
	}
	return programFixedNote(programs.ByProgram(p.pickedProgram), kind)
}

func programFixedNote(k programs.Kind, kind ChoiceKind) string {
	l := k.Launch()
	switch kind {
	case choiceEffort:
		switch {
		case len(l.Efforts) > 0, l.ListedEfforts:
		case l.EffortFlag == "":
			return "Effort doesn't apply to " + k.Name
		default:
			return k.Name + " has an effort flag, but its docs list no levels, so it starts on its own effort"
		}
	case choiceModel:
		if l.ModelFlag == "" && l.ModelConfigEnv == "" {
			return k.Name + " starts on its own model: Arbor doesn't set one for it"
		}
	case choicePerms:
		switch {
		case !k.AsksByDefault:
			return k.Name + "'s permissions can't be changed here: " + k.Warning
		case l.SkipFlag == "":
			return k.Name + " has no flag Arbor knows for skipping its permission prompts, so it always asks"
		}
	default:
	}
	return ""
}

func basicFixedNote(k programs.Kind, kind ChoiceKind) string {
	switch kind {
	case choiceEffort:
		return "Effort doesn't apply to " + k.Name
	case choiceModel:
		return k.Name + " starts on its own model: Arbor doesn't set one for it"
	case choicePerms:
		if k.SkipFlag() == "" {
			return k.Name + " has no flag Arbor knows for skipping its permission prompts, so it always asks"
		}
	default:
	}
	return ""
}

func (m *State) programLine(c AgentChoice, pc *ui.PickerChoice) {
	if !c.programStart() {
		return
	}
	k := programs.ByProgram(c.startProgram)
	switch c.Kind {
	case ChoicePlain:
		pc.Warn = ""
		switch {
		case c.programRefusal != "":
			pc.Warn = cantStartWord
		case !k.AsksByDefault:
			pc.Warn = noAskWord
		case c.PickSkip:
			pc.Warn = skipPermsWord
		}
	case choicePerms:
		if !k.AsksByDefault {
			pc.Warn = k.Warning
		}
		if programFixedNote(k, c.Kind) != "" {
			pc.Enter = "fixed"
		}
	case choiceModel, choiceEffort:
		if programFixedNote(k, c.Kind) != "" {
			pc.Enter = "fixed"
		}
	default:
	}
}

func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

func (m *State) refuseBack(c AgentChoice, why string) tea.Cmd {
	m.host.SetNotice(why)
	p := c.from
	if p == nil || p.armInputs != m.agents.inputs || p.armKey != m.agents.CursorKey {
		return nil
	}
	return m.reopenPicker(p, why)
}

func (m *State) reopenPicker(p *agentPicker, why string) tea.Cmd {
	if m.agents.Picker != nil {
		return nil
	}
	p.Menu, p.Note, p.cameBack = nil, why, true
	m.agents.Picker = p
	cmd := m.fetchModels(p)
	m.syncPicker(p)
	return cmd
}

func (m *State) armPicker(c AgentChoice) {
	if c.from != nil {
		c.from.armInputs, c.from.armKey, c.from.armPasted = m.agents.inputs, m.agents.CursorKey, m.keyPasted
	}
}

func (m *State) SetKeyPasted(pasted bool) { m.keyPasted = pasted }

func (c AgentChoice) startsWithoutAsking() bool {
	return c.noAskKind().Known()
}

func (c AgentChoice) noAskKind() programs.Kind {
	for _, k := range []programs.Kind{programs.ByProgram(c.startProgram), c.startsKind()} {
		if k.Known() && !k.AsksByDefault {
			return k
		}
	}
	return programs.Kind{}
}

func (c AgentChoice) startsKind() programs.Kind {
	switch {
	case c.Kind == choiceRole && c.Role.Backend != "":
		return programs.ByID(c.Role.Backend)
	case c.Identity != nil && c.startProgram == "":
		return programs.ByID(c.Identity.Role.Backend)
	}
	return programs.ByProgram(c.startProgram)
}

func pastedStartNote(c AgentChoice) string {
	return "Not started: that key came in a paste. Press it yourself to start, since " + c.noAskKind().Warning
}

func (m *State) pasteRefusal(c *AgentChoice) string {
	if c == nil || !c.startsWithoutAsking() || !m.keyPasted {
		return ""
	}
	return pastedStartNote(*c)
}

func (m *State) PickerCameBack() bool { return m.agents.Picker != nil && m.agents.Picker.cameBack }

func (m *State) NameQuestionWarning() string {
	if c := m.agents.Prompt.agent; c != nil && c.onOpenCode() {
		return programs.ByProgram(c.startProgram).Warning
	}
	if c := m.agents.Prompt.agent; c != nil && c.startsKind().IsOpenCode() {
		return c.startsKind().Warning
	}
	return ""
}

func (m *State) OpenCodeStartInView() bool {
	if p := m.agents.Picker; p != nil {
		return p.onOpenCode()
	}
	return m.agents.Prompt.Stage == StageAgentName && m.NameQuestionWarning() != ""
}

const mayHaveStarted = " may have started anyway: tmux did not answer in time. Look for it in the list before you start another"

func (m *State) pickedStartProblem(c AgentChoice) string {
	if c.startsWithoutAsking() && (c.from == nil || c.from.armPasted) {
		return pastedStartNote(c)
	}
	if c.from == nil || c.startProgram == "" || !m.programMissing(c.startProgram) {
		return ""
	}
	return notInstalledReason(programs.ByProgram(c.startProgram))
}

func notInstalledReason(k programs.Kind) string {
	return k.Name + " is not installed (not found on your PATH), so " + strings.ToLower(k.Article()) + " " + k.Name + " agent can't start"
}

func (m *State) notePickerBack(name string, c AgentChoice) {
	if c.from == nil {
		return
	}
	if m.agents.backs == nil {
		m.agents.backs = map[string]startPick{}
	}
	m.agents.backs[name] = startPick{key: m.agents.CursorKey, inputs: m.agents.inputs, back: c.from}
}

func (m *State) backToPicker(msg AgentStartedMsg) tea.Cmd {
	b, ok := m.agents.backs[msg.Requested]
	delete(m.agents.backs, msg.Requested)
	if tmuxdesk.StartMayHaveRun(msg.Err) {
		m.host.SetNotice(common.CleanLine(msg.Requested, common.MaxTitleRunes) + mayHaveStarted + keptNote(msg.Err))
		return nil
	}
	if !ok {
		return nil
	}
	if b.inputs != m.agents.inputs || b.key != m.agents.CursorKey {
		return nil
	}
	return m.reopenPicker(b.back, m.host.StartFailure("agent", msg.Err))
}

func (p *agentPicker) onOpenCode() bool { return programs.ByProgram(p.pickedProgram).IsOpenCode() }

func (p *agentPicker) onBasic() bool { return programs.ByProgram(p.pickedProgram).Limited() }

func (c AgentChoice) onBasic() bool { return programs.ByProgram(c.startProgram).Limited() }

func (c AgentChoice) identityProgram() (programs.Kind, bool) {
	if c.Identity == nil || c.startProgram != "" {
		return programs.Kind{}, false
	}
	k := programs.ByID(backendOf(c.Identity))
	return k, k.Limited() || k.IsCodex() || k.IsOpenCode()
}

func (p *agentPicker) picksProgram() bool { return programs.ByProgram(p.pickedProgram).Known() }

func (c AgentChoice) onOpenCode() bool { return programs.ByProgram(c.startProgram).IsOpenCode() }
