package agentsview

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the small pop-up windows of the c picker: the lists you get
// from Enter on the Identity, Model and Effort lines.
//
// The idea in plain words: those three lines are choices with several answers,
// so each opens a short list on top of the picker. j and k move, Enter picks
// and closes it, Esc closes it and changes nothing. The Identity list is none,
// the roles, then "New identity...": picking a role only sets what the top row
// will start. The Model list also has "other...", which asks for a full
// model name in a text box inside the pop-up.

// menuItem is one line of a pop-up.
type menuItem struct {
	name, detail string
	dim          bool   // the line can't be picked
	refusal      string // why it can't be picked ("" when it can)
	value        string // a model or an effort ("" is the default)
	identity     int    // the index into agentPicker.Identities, -1 for none
	other        bool   // "other...": asks for a model name
	newIdentity  bool   // "New identity...": makes a role, see agents_newagent.go
	// depth is how far a variant is nested under its base (0 for a base, none
	// and New identity); kids is true on a line that has variants under it.
	depth int
	kids  bool
	label string // the name without the fold mark
}

// pickerMenu is the pop-up while it is open.
type pickerMenu struct {
	kind   ChoiceKind // choiceIdentity, choiceModel or choiceEffort
	items  []menuItem // the lines drawn (the identity list leaves out a closed base's variants)
	cursor int
	// all, open and shown are the identity pop-up's whole list, the bases whose
	// variants are showing (by index into Identities) and, for each line of
	// items, its index in all. Other pop-ups use items alone.
	all   []menuItem
	open  map[int]bool
	shown []int
	// typing is true while the Model pop-up asks for a full model name.
	typing bool
	input  textinput.Model
	note   string // why the last pick or typed name was refused
}

// otherModelLabel is the last line of the Model pop-up.
const otherModelLabel = "other…"

// newIdentityLabel is the last line of the Identity pop-up.
const newIdentityLabel = "New identity…"

// openMenu opens the pop-up for the Identity, Model or Effort line, with the
// cursor on what is chosen now.
func (m *State) openMenu(p *agentPicker, kind ChoiceKind) {
	mn := &pickerMenu{kind: kind}
	switch kind {
	case choiceIdentity:
		mn.all = m.identityItems(p)
		mn.open = map[int]bool{}
		chosen := -1
		if p.Identity != nil {
			for i, it := range mn.all {
				if it.identity >= 0 && sameIdentity(p.Identities[it.identity], *p.Identity) {
					chosen = i
				}
			}
		}
		if chosen >= 0 { // the chosen variant's bases are open, so the choice is visible
			for d, i := mn.all[chosen].depth, chosen; d > 0 && i >= 0; i-- {
				if mn.all[i].depth < d {
					mn.open[mn.all[i].identity] = true
					d = mn.all[i].depth
				}
			}
		}
		mn.rebuild(chosen)
	case choiceModel, choiceEffort:
		if kind == choiceModel && p.onOpenCode() {
			mn.items = m.listedModelItems(p)
			mn.cursor = listedModelCursor(mn.items, p.OCModel)
			p.Menu = mn
			return
		}
		if kind == choiceModel {
			mn.items = modelItems(pickerKind(p.runWord()))
		} else {
			mn.items = p.effortItems()
		}
		if why := p.fixedNote(kind); p.Identity != nil && why != "" {
			mn.items = []menuItem{{name: "doesn't apply", dim: true, refusal: why, detail: pickerKind(p.runWord()).Name, identity: -1}}
			p.Menu = mn
			return
		}
		if kind == choiceEffort {
			mn.cursor = max(0, slices.IndexFunc(mn.items, func(it menuItem) bool { return !it.dim && it.value == p.Effort }))
			break
		}
		if p.listsModels() {
			mn.items = m.listedModelItems(p)
		}
		mn.cursor = slices.IndexFunc(mn.items, func(it menuItem) bool { return !it.other && it.value == p.Model })
		if mn.cursor < 0 { // a model typed in earlier: the cursor rests on "other…"
			mn.cursor = len(mn.items) - 1
		}
	default:
		return // the other lines open no pop-up
	}
	p.Menu = mn
}

// rebuild makes items from all: a closed base hides the variants under it, and
// a base that has variants says so with a mark. The cursor goes to the line
// that is all[keep] (the first line when keep is -1 or hidden).
func (mn *pickerMenu) rebuild(keep int) {
	anyKids := false
	for _, it := range mn.all {
		anyKids = anyKids || it.kids
	}
	mn.items, mn.shown = nil, nil
	hideBelow := -1
	for i, it := range mn.all {
		if hideBelow >= 0 && it.depth > hideBelow {
			continue
		}
		hideBelow = -1
		it.name = it.label
		if anyKids {
			switch {
			case it.kids && mn.open[it.identity]:
				it.name = "▾ " + it.label
			case it.kids:
				it.name = "▸ " + it.label
			default:
				it.name = "  " + it.label
			}
		}
		if it.kids && !mn.open[it.identity] {
			hideBelow = it.depth
		}
		mn.items = append(mn.items, it)
		mn.shown = append(mn.shown, i)
	}
	mn.cursor = max(0, slices.Index(mn.shown, keep))
}

// foldKey is space, l, h and the arrows on the Identity pop-up: they open or
// close the variants of the base under the cursor (on a variant, close its
// base and go to it). The bool is false when the key means nothing here, and
// the pop-up handles it as before.
func (mn *pickerMenu) foldKey(key string) bool {
	if mn.kind != choiceIdentity || mn.cursor >= len(mn.shown) {
		return false
	}
	at := mn.shown[mn.cursor]
	it := mn.all[at]
	base := -1 // the line whose variants the key opens or closes
	switch key {
	case " ", "l", "right":
		if it.kids {
			base = at
		} else if key == " " && it.depth > 0 {
			base = mn.parentOf(at)
		}
	case "h", "left":
		if it.kids && mn.open[it.identity] {
			base = at
		} else if it.depth > 0 {
			base = mn.parentOf(at)
		}
	}
	if base < 0 {
		return false
	}
	id := mn.all[base].identity
	switch key {
	case " ":
		mn.open[id] = !mn.open[id]
	case "l", "right":
		mn.open[id] = true
	default:
		mn.open[id] = false
	}
	if mn.open[id] {
		mn.rebuild(at)
	} else {
		mn.rebuild(base)
	}
	return true
}

// parentOf is the line of all that the variant at i hangs under.
func (mn *pickerMenu) parentOf(i int) int {
	for j := i - 1; j >= 0; j-- {
		if mn.all[j].depth < mn.all[i].depth {
			return j
		}
	}
	return -1
}

// hasFolds says some line has variants under it.
func (mn *pickerMenu) hasFolds() bool {
	for _, it := range mn.all {
		if it.kids {
			return true
		}
	}
	return false
}

// identityItems lists "none", then every agent role (each variant under its
// parent), then "New identity...". A role that would be refused (a placeholder
// prompt, a backend that can't run agents, a program that isn't installed) is
// dim, with the reason in place of its details, and can't be picked.
func (m *State) identityItems(p *agentPicker) []menuItem {
	items := []menuItem{{label: "none (plain " + plainProgramName(p.runWord()) + ")", identity: -1}}
	for i, c := range p.Identities {
		it := menuItem{label: c.Label(), detail: c.Detail(), identity: i, depth: c.Depth}
		if i+1 < len(p.Identities) && p.Identities[i+1].Depth > c.Depth {
			it.kids = true
		}
		if reason := m.identityRefusal(c); reason != "" {
			it.dim, it.refusal, it.detail = true, reason, common.CleanLine(reason, 60)
		}
		items = append(items, it)
	}
	return append(items, menuItem{label: newIdentityLabel, detail: "make a new identity and write its prompt", identity: -1, newIdentity: true})
}

// identityRefusal is why starting the role can't work, or "". It is the same
// check Enter makes before it asks for a session name (askAgentName).
func (m *State) identityRefusal(c AgentChoice) string {
	if c.Role.Backend == "" {
		return m.anyProgramRefusal(c)
	}
	opts, problem := m.host.CheckAgentStart(c.Role.Name)
	if problem != "" {
		return problem
	}
	return m.tmuxRefusalFor(opts.Program)
}

func (m *State) anyProgramRefusal(c AgentChoice) string {
	first := ""
	for _, k := range m.installedPrograms() {
		if !k.Allows(programs.StartIdentity) {
			continue
		}
		opts, problem := m.checkRoleOn(c.Role.Name, k.ID)
		if problem == "" {
			problem = m.tmuxRefusalFor(opts.Program)
		}
		if problem == "" {
			return ""
		}
		if first == "" {
			first = problem
		}
	}
	if first == "" {
		return noProgramReason()
	}
	return first
}

// modelItems are the models of k's Model pop-up: the names its row lists,
// "default" (no model flag: the program's own), then "other…" when the
// program takes a model on its command line.
func modelItems(k programs.Kind) []menuItem {
	l := k.Launch()
	var items []menuItem
	for _, model := range l.Models.Fixed {
		items = append(items, menuItem{name: modelWord(model), value: model})
	}
	items = append(items, menuItem{name: modelWord(""), detail: k.Name + "'s own", value: ""})
	if l.ModelFlag == "" {
		return items
	}
	return append(items, menuItem{name: otherModelLabel, detail: "a full model name", other: true})
}

// effortItems are the efforts of k's Effort pop-up: "default" passes no
// flag, then the levels its row lists.
func effortItems(k programs.Kind) []menuItem {
	items := []menuItem{{name: "default", detail: "no flag", value: ""}}
	for _, level := range k.Launch().Efforts {
		items = append(items, menuItem{name: level, value: level})
	}
	return items
}

// menuTitle is the title in the pop-up's top border.
func menuTitle(kind ChoiceKind) string {
	switch kind {
	case choiceIdentity:
		return "Identity"
	case choiceModel:
		return "Model"
	case choiceEffort:
		return "Effort"
	case choiceFlags:
		return "Command"
	default:
		return ""
	}
}

// menuView is what ui draws on top of the picker, nil when no pop-up is open.
func (m *State) menuView(p *agentPicker) *ui.PickerMenu {
	mn := p.Menu
	if mn == nil {
		return nil
	}
	view := &ui.PickerMenu{Title: menuTitle(mn.kind), Cursor: mn.cursor, Note: mn.note}
	if mn.kind == choiceEffort && mn.note == "" {
		view.Note = pickerKind(p.runWord()).Launch().EffortNote
	}
	if mn.hasFolds() {
		view.Fold = "space open/close"
	}
	if mn.typing {
		view.Typing, view.Prompt, view.Input = true, "Full model name (letters, digits, . - _ : @)", mn.input.View()
		if mn.kind == choiceFlags {
			view.Prompt = flagsPrompt
		} else if p.onOpenCode() {
			view.Prompt = openCodeModelPrompt
		}
		return view
	}
	for _, it := range mn.items {
		view.Choices = append(view.Choices, ui.PickerChoice{Name: it.name, Detail: it.detail, Dim: it.dim})
	}
	return view
}

// menuKey handles a key while a pop-up is open.
func (m *State) menuKey(p *agentPicker, msg tea.KeyMsg) tea.Cmd {
	mn := p.Menu
	if mn.typing && mn.kind == choiceFlags {
		return m.flagsTypingKey(p, msg)
	}
	if mn.typing {
		return m.menuTypingKey(p, msg)
	}
	if mn.foldKey(msg.String()) {
		mn.note = ""
		return nil
	}
	labels := make([]string, len(mn.items))
	for i, it := range mn.items {
		labels[i] = it.name
	}
	if cmd, used := m.host.OverlayMotion(msg, labels, &mn.cursor, func() tea.Cmd { return m.menuKey(p, enterPress) }); used {
		mn.note = ""
		return cmd
	}
	switch msg.String() {
	case "esc":
		p.Menu = nil // back to the picker, nothing changed
		p.Cursor = 0
	case "j", "down":
		mn.cursor = min(mn.cursor+1, len(mn.items)-1)
		mn.note = ""
	case "k", "up":
		mn.cursor = max(mn.cursor-1, 0)
		mn.note = ""
	case "enter":
		return m.menuPick(p, mn.items[mn.cursor])
	}
	return nil
}

// menuPick takes the line Enter was pressed on.
func (m *State) menuPick(p *agentPicker, it menuItem) tea.Cmd {
	mn := p.Menu
	var pickCmd tea.Cmd
	switch {
	case it.refusal != "":
		mn.note = it.refusal // stays open: pick another or Esc
		return nil
	case it.newIdentity:
		return m.askNewIdentityName(p)
	case it.other:
		in := ui.NewInput()
		in.Prompt = "> "
		in.Width = 40
		if p.onOpenCode() {
			if !slices.ContainsFunc(mn.items, func(it menuItem) bool { return !it.other && !it.dim && it.value == p.OCModel }) {
				in.SetValue(p.OCModel)
				in.CursorEnd()
			}
		} else if mn.cursor == len(mn.items)-1 && !slices.ContainsFunc(mn.items, func(it menuItem) bool { return !it.other && it.value == p.Model }) {
			in.SetValue(p.Model) // start from the name typed before
			in.CursorEnd()
		}
		in.Focus()
		mn.typing, mn.input, mn.note = true, in, ""
		return nil
	}
	switch mn.kind {
	case choiceIdentity:
		pickCmd = m.takeIdentity(p, it.identity)
	case choiceModel:
		if p.onOpenCode() {
			p.OCModel, p.ModelSet = it.value, true
		} else {
			p.Model, p.ModelSet = it.value, true
		}
	case choiceEffort:
		p.Effort, p.EffortSet = it.value, true
	default:
		// no other pop-up exists
	}
	p.Menu = nil
	p.Cursor = 0 // back on the start line: Enter starts the agent as set up
	m.syncPicker(p)
	return pickCmd
}

func (m *State) takeIdentity(p *agentPicker, i int) tea.Cmd {
	setByOwner, was, wasUnpicked := p.programSet, p.runWord(), p.unpicked()
	p.chooseIdentity(i)
	var fetches []tea.Cmd
	if p.Identity != nil {
		to := ""
		if setByOwner && !wasUnpicked {
			to = identityWord(was, p.Identity)
		}
		fetches = append(fetches, m.cycleProgram(p, to))
	}
	if p.Identity == nil && (wasUnpicked || !m.installed(p.pickedProgram)) {
		fetches = append(fetches, m.cycleProgram(p, m.openingProgram(m.pickerMemory())))
	}
	m.identityFlags(p) // its extra_flags fill the Command line
	return tea.Batch(fetches...)
}

// chooseIdentity makes the role at index i of Identities the identity
// (-1 is none). The Model and Effort lines take its values, or go back to the
// Settings values for none and for one that names none, and whatever the owner
// changed in this picker is forgotten: picking an identity starts over.
func (p *agentPicker) chooseIdentity(i int) {
	p.Identity, p.kept = nil, nil
	p.Model, p.Effort = p.DefaultModel, p.DefaultEffort
	p.ModelSet, p.EffortSet = false, false
	if i < 0 {
		if _, ok := p.starts[p.pickedProgram]; ok {
			p.loadPick()
		}
		return
	}
	chosen := p.Identities[i]
	p.Identity = &chosen
	p.loadPick()
}

func (p *agentPicker) identityPick() programPick {
	k := pickerKind(p.runWord())
	pick := programPick{Model: k.Launch().Models.Default}
	if k.IsClaudeCode() || p.unpicked() {
		pick.Model, pick.Effort = p.DefaultModel, p.DefaultEffort
	}
	on := p.Identity.Role.On(k.ID)
	if on.Model != "" {
		pick.Model = on.Model
	}
	if on.Effort != "" {
		pick.Effort = on.Effort
	}
	return pick
}

// menuTypingKey handles a key while the Model pop-up asks for a model name:
// Esc goes back to the list, Enter checks the name and uses it, anything else
// is typed.
func (m *State) menuTypingKey(p *agentPicker, msg tea.KeyMsg) tea.Cmd {
	mn := p.Menu
	switch msg.String() {
	case "esc":
		mn.typing, mn.note = false, ""
		return nil
	case "enter":
		name := strings.TrimSpace(mn.input.Value())
		if p.onOpenCode() {
			if err := tmuxdesk.CheckOpenCodeModel(name); err != nil {
				mn.note = err.Error()
				return nil
			}
			p.OCModel, p.ModelSet = name, true
			p.Menu = nil
			p.Cursor = 0
			m.syncPicker(p)
			return nil
		}
		if len(name) > programs.MaxModelName {
			mn.note = fmt.Sprintf("Not a model name: at most %d characters", programs.MaxModelName)
			return nil
		}
		if !typedModelName(pickerKind(p.runWord()), name) {
			mn.note = "Not a model name: use letters, digits and . - _ : @ only, no spaces"
			if cat, _ := pickerKind(p.runWord()).ModelCatalog(); cat.Slashes {
				mn.note = "Not a model name: use letters, digits and . - _ : @ /, no spaces"
			}
			return nil
		}
		if why := workspace.CheckProgramModel(pickerKind(p.runWord()).ID, name); why != "" {
			mn.note = why
			return nil
		}
		p.Model, p.ModelSet = name, true
		p.Menu = nil
		p.Cursor = 0
		m.syncPicker(p)
		return nil
	}
	mn.note = ""
	var cmd tea.Cmd
	mn.input, cmd = mn.input.Update(msg)
	return cmd
}
