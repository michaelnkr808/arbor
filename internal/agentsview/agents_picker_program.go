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
	return programName(runWordOf(program, identity))
}

const claudeWord = "claude"

const unpickedWord = "?"

func anyProgram(identity *AgentChoice) bool { return identity != nil && identity.Role.Backend == "" }

func (c AgentChoice) unpicked() bool { return c.Identity != nil && c.runWord() == unpickedWord }

func (p *agentPicker) unpicked() bool { return p.Identity != nil && p.runWord() == unpickedWord }

func pickProgramReason(identity string) string {
	return common.CleanLine(identity, 24) + " runs on any program: pick one on the Program line (Enter moves to the next), then its model"
}

const pickProgramFirst = "Pick a program on the Program line first"

func runWordOf(word string, identity *AgentChoice) string {
	if identity == nil {
		return word
	}
	switch word {
	case "":
		if anyProgram(identity) {
			return unpickedWord
		}
		return pickerWord(programs.ByID(identity.Role.Backend))
	case claudeWord:
		return ""
	}
	return word
}

func identityWord(run string, identity *AgentChoice) string {
	switch {
	case identity == nil:
		return run
	case run == runWordOf("", identity):
		return ""
	case run == "":
		return claudeWord
	}
	return run
}

func (p *agentPicker) runWord() string { return runWordOf(p.pickedProgram, p.Identity) }

func (c AgentChoice) runWord() string { return runWordOf(c.startProgram, c.Identity) }

func (c AgentChoice) programStart() bool {
	return c.Identity == nil && programs.ByProgram(c.startProgram).Known()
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
		label += " · " + modelWord(common.CleanLine(c.rowModel(), 60))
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
}

func (c AgentChoice) rowModel() string {
	l := c.runKind().Launch()
	if !l.ListedEfforts || c.Effort == "" {
		return c.Model
	}
	if c.modelShown != "" {
		return c.modelShown
	}
	for _, level := range l.HelpEfforts {
		if base, ok := strings.CutSuffix(c.Model, "-"+level); ok && base != "" {
			return base
		}
	}
	return c.Model
}

func (c AgentChoice) programDetail() string {
	if c.unpicked() {
		return "none yet: Enter picks one"
	}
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
	if p.unpicked() {
		return pickProgramReason(p.Identity.identityName())
	}
	if !p.picksProgram() && p.Identity == nil && !m.installed(p.pickedProgram) {
		return notInstalledReason(pickerKind(p.pickedProgram))
	}
	if p.Identity != nil {
		k := pickerKind(p.runWord())
		switch {
		case !k.Allows(programs.StartIdentity):
			return k.Rule(programs.StartIdentity).Reason
		case p.Flags != "" && p.FlagsFrom == "" && !k.IsClaudeCode():
			return "Extra flags are for Claude Code agents only. Clear them on the Command line to start " + k.Name + ". " + k.Lacks(programs.ExtraFlags)
		case k.Limited() && m.pickerSkip() && k.SkipFlag() == "":
			return programFixedNote(k, choicePerms)
		}
		if why := p.identityEffortProblem(); why != "" {
			return why
		}
		return m.openCodeModelProblem(p)
	}
	if !p.picksProgram() {
		return ""
	}
	k := programs.ByProgram(p.pickedProgram)
	if ok, why := k.May(programs.StartPicker); !ok {
		return why
	}
	if m.programMissing(p.pickedProgram) {
		return notInstalledReason(k)
	}
	if p.Flags != "" {
		return "Extra flags are for Claude Code agents only. Clear them on the Command line to start " + k.Name + ". " + k.Lacks(programs.ExtraFlags)
	}
	if k.Limited() && m.pickerSkip() && k.SkipFlag() == "" {
		return programFixedNote(k, choicePerms)
	}
	return m.openCodeModelProblem(p)
}

func (m *State) openCodeModelProblem(p *agentPicker) string {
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
	perProgram := p.starts != nil
	if perProgram && len(to) == 0 {
		p.keepPick()
	}
	for range pickerPrograms {
		run := p.runWord()
		next := identityWord(pickerPrograms[(slices.Index(pickerPrograms, run)+1)%len(pickerPrograms)], p.Identity)
		if len(to) > 0 {
			next = to[0]
		}
		p.pickedProgram = next
		if len(to) > 0 {
			break
		}
		if k := pickerKind(p.runWord()); k.Limited() && m.programMissing(p.runWord()) {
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
	if p.Note == pickProgramFirst && refusal != "" {
		return joinNotes(p.Note+".", refusal)
	}
	return joinNotes(p.Note, refusal)
}

func (p *agentPicker) warning() string {
	return pickerKind(p.runWord()).Warning
}

func (p *agentPicker) fixedNote(kind ChoiceKind) string {
	if p.unpicked() && (kind == choiceModel || kind == choiceEffort || kind == choicePerms) {
		return pickProgramFirst
	}
	k := pickerKind(p.runWord())
	if k.IsClaudeCode() {
		return ""
	}
	return programFixedNote(k, kind)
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
			return "Arbor knows no model flag for " + k.Name + ", so it starts on its own model"
		}
	case choicePerms:
		switch {
		case !k.AsksByDefault:
			return k.Name + "'s permissions can't be changed here: " + k.Warning
		case l.SkipFlag == "":
			return k.Name + " has no flag Arbor knows for skipping its permission prompts, so it keeps its own permission mode"
		}
	default:
	}
	return ""
}

func (m *State) programLine(c AgentChoice, pc *ui.PickerChoice) {
	if !c.programStart() && c.Identity == nil {
		return
	}
	if c.unpicked() {
		if c.Kind == ChoicePlain {
			pc.Warn = ""
		}
		return
	}
	k := pickerKind(c.runWord())
	switch c.Kind {
	case ChoicePlain:
		pc.Warn = ""
		switch {
		case c.programRefusal != "":
			pc.Warn = cantStartWord
		case !k.AsksByDefault:
			pc.Warn = noAskWord
		case c.pickSkips():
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
	for _, k := range []programs.Kind{programs.ByProgram(c.runWord()), c.startsKind()} {
		if k.Known() && !k.AsksByDefault {
			return k
		}
	}
	return programs.Kind{}
}

func (c AgentChoice) startsKind() programs.Kind {
	switch {
	case c.Kind == choiceRole && c.onProgram != "":
		return programs.ByID(c.onProgram)
	case c.Kind == choiceRole:
		return programs.ByID(c.Role.Backend)
	case c.Identity != nil:
		return pickerKind(c.runWord())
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
	if c.from == nil || c.runWord() == "" || !m.programMissing(c.runWord()) {
		return ""
	}
	return notInstalledReason(programs.ByProgram(c.runWord()))
}

func notInstalledReason(k programs.Kind) string {
	return k.Name + " is not installed (not found on your PATH), so " + strings.ToLower(k.Article()) + " " + k.Name + " agent can't start"
}

func (m *State) notePickerBack(name string, c AgentChoice) {
	m.starts.choose(name, c.skipChosen())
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
		note := mayHaveStarted + keptNote(msg.Err)
		if session, runs := tmuxdesk.RunsIn(msg.Err); runs {
			note = " runs, in tmux session " + common.CleanLine(session, common.MaxTitleRunes) + ", though tmux did not say so in time; its row follows it in a moment"
		}
		m.host.SetNotice(common.CleanLine(msg.Requested, common.MaxTitleRunes) + note)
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

func (p *agentPicker) onOpenCode() bool { return programs.ByProgram(p.runWord()).IsOpenCode() }

func (p *agentPicker) onBasic() bool { return programs.ByProgram(p.runWord()).Limited() }

func (c AgentChoice) onBasic() bool { return programs.ByProgram(c.runWord()).Limited() }

func (c AgentChoice) identityProgram() (programs.Kind, bool) {
	if c.Identity == nil {
		return programs.Kind{}, false
	}
	k := pickerKind(c.runWord())
	return k, !k.IsClaudeCode()
}

func (c AgentChoice) identityOn() workspace.Role {
	return c.Identity.Role.On(pickerKind(c.runWord()).ID)
}

func (p *agentPicker) picksProgram() bool { return programs.ByProgram(p.pickedProgram).Known() }

func (c AgentChoice) onOpenCode() bool { return programs.ByProgram(c.runWord()).IsOpenCode() }
