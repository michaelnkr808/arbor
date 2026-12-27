package agentsview

import (
	"regexp"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var listedEffortWord = regexp.MustCompile(`^[a-z]{1,20}$`)

// programPick is what the Model and Effort lines hold for one program of the
// Program line. ModelSet and EffortSet say the person picked the value (in
// this picker, or in an earlier one that remembered it).
type programPick struct {
	Model, Effort       string
	ModelSet, EffortSet bool
}

// pickerWord is the Program line's word for k: "" for Claude Code, whose start
// options name no program, else the program's file name.
func pickerWord(k programs.Kind) string {
	if k.IsClaudeCode() {
		return ""
	}
	return k.Program
}

// pickerKind is the program a Program line word names.
func pickerKind(word string) programs.Kind {
	if word == "" {
		return programs.ByID(programs.IDClaudeCode)
	}
	return programs.ByProgram(word)
}

// installed reports whether the program of a Program line word is on the
// PATH.
func (m *State) installed(word string) bool {
	if pickerKind(word).IsClaudeCode() {
		return m.claudeEnabled() && m.claude.Available()
	}
	return !m.programMissing(word)
}

// installedPrograms are the programs on the PATH, in the table's order.
func (m *State) installedPrograms() []programs.Kind {
	var out []programs.Kind
	for _, word := range pickerPrograms {
		if m.installed(word) {
			out = append(out, pickerKind(word))
		}
	}
	return out
}

// pickerMemory is the picker's memory from Arbor's home.
func (m *State) pickerMemory() workspace.PickerMemory {
	if ws := m.host.Workspace(); ws != nil {
		return ws.PickerMemory()
	}
	return workspace.PickerMemory{}
}

// openingProgram is the program the picker opens on: the one the person last
// started a plain agent of, while it is installed; else the first installed
// program in the table's order.
func (m *State) openingProgram(mem workspace.PickerMemory) string {
	if k := programs.ByID(mem.Program); k.Allows(programs.StartPicker) && m.installed(pickerWord(k)) {
		return pickerWord(k)
	}
	for _, word := range pickerPrograms {
		if m.installed(word) {
			return word
		}
	}
	return ""
}

// pickStarts are the values each program's Model and Effort lines start
// from: what the person picked last for it, else its row's default model and
// no effort flag. Claude Code's defaults are the New agent model and effort
// settings.
func (p *agentPicker) pickStarts(mem workspace.PickerMemory) {
	p.starts = map[string]programPick{}
	for _, word := range pickerPrograms {
		k := pickerKind(word)
		s := programPick{Model: k.Launch().Models.Default}
		if k.IsClaudeCode() {
			s.Model, s.Effort = p.DefaultModel, p.DefaultEffort
		}
		if v, ok := mem.Models[k.ID]; ok && usableModel(k, v) {
			s.Model, s.ModelSet = v, true
		}
		if v, ok := mem.Efforts[k.ID]; ok && (v == "" || slices.Contains(k.Launch().Efforts, v) || k.Launch().ListedEfforts && listedEffortWord.MatchString(v)) {
			s.Effort, s.EffortSet = v, true
		}
		p.starts[word] = s
	}
}

// usableModel reports whether a remembered model name can go to k.
func usableModel(k programs.Kind, name string) bool {
	switch {
	case name == "":
		return true
	case k.IsOpenCode():
		return tmuxdesk.CheckOpenCodeModel(name) == nil
	}
	return k.Launch().ModelFlag != "" && typedModelName(k, name)
}

func typedModelName(k programs.Kind, name string) bool {
	cat, _ := k.ModelCatalog()
	return keys.ValidAgentModelName(name) || cat.Slashes && programs.ValidListedName(name)
}

// keepPick puts the Model and Effort lines away under the picked program.
func (p *agentPicker) keepPick() {
	if p.kept == nil {
		p.kept = map[string]programPick{}
	}
	pick := programPick{Model: p.Model, Effort: p.Effort, ModelSet: p.ModelSet, EffortSet: p.EffortSet}
	if p.onOpenCode() {
		pick.Model = p.OCModel
	}
	p.kept[p.runWord()] = pick
}

// loadPick sets the Model and Effort lines to the picked program's: what
// they held when this picker last showed it, else where they start.
func (p *agentPicker) loadPick() {
	pick, ok := p.kept[p.runWord()]
	if !ok {
		pick = p.starts[p.runWord()]
		if p.Identity != nil {
			pick = p.identityPick()
		}
	}
	p.Model, p.Effort, p.ModelSet, p.EffortSet = pick.Model, pick.Effort, pick.ModelSet, pick.EffortSet
	if p.onOpenCode() {
		p.OCModel, p.Model = pick.Model, ""
	}
}

// rememberPick keeps a plain start's program, and the model and effort the
// person picked for it, for the next picker. A start from an identity keeps
// nothing. It returns what the start's answer adds to its notice when the pick could
// not be saved, or picker.json was damaged and a fresh one started, else "".
func (m *State) rememberPick(c AgentChoice) string {
	ws := m.host.Workspace()
	if c.Kind != ChoicePlain || c.Identity != nil || ws == nil {
		return ""
	}
	k := pickerKind(c.startProgram)
	err := ws.ChangePickerMemory(func(mem *workspace.PickerMemory) {
		mem.Program = k.ID
		if c.ModelSet {
			mem.Models = withEntry(mem.Models, k.ID, c.Model)
		}
		if c.EffortSet {
			mem.Efforts = withEntry(mem.Efforts, k.ID, c.Effort)
		}
	})
	if err != nil {
		return "The picker could not save this pick: " + common.CleanLine(err.Error(), 160)
	}
	return ws.TakePickerSetAside()
}

func withPickNote(cmd tea.Cmd, note string) tea.Cmd {
	if cmd == nil || note == "" {
		return cmd
	}
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case AgentStartedMsg:
			msg.PickNote = note
			return msg
		case PromptSentMsg:
			msg.PickNote = note
			return msg
		default:
			return msg
		}
	}
}

func (m *State) addToNotice(note string) {
	if note != "" {
		m.host.SetNotice(strings.TrimRight(m.host.Notice(), ". ") + ". " + note)
	}
}

func withEntry(in map[string]string, key, value string) map[string]string {
	if in == nil {
		in = map[string]string{}
	}
	in[key] = value
	return in
}
