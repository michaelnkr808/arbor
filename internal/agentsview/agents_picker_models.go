package agentsview

import (
	"context"
	"errors"
	"slices"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const openCodeModelPrompt = "OpenCode model, written provider/model (such as opencode/big-pickle)"

var listModels = func(ctx context.Context, k programs.Kind) (modellist.Result, error) {
	return modellist.Listed(ctx, k)
}

func SetListModels(list func(context.Context, programs.Kind) (modellist.Result, error)) (restore func()) {
	was := listModels
	listModels = list
	return func() { listModels = was }
}

type modelFetch int

const (
	fetchNone modelFetch = iota
	fetchLoading
	fetchDone
	fetchFailed
)

type listedModels struct {
	state    modelFetch
	names    []string
	models   []modellist.Model
	builtin  bool
	err      string
	signIn   string
	leftOut  int
	gen      int
	epoch    int
	retrying bool
	shown    bool
}

type listedModelsMsg struct {
	picker  *agentPicker
	program string
	gen     int
	res     modellist.Result
	err     error
}

func (p *agentPicker) listsModels() bool {
	_, ok := programs.ByProgram(p.runWord()).ModelCatalog()
	return ok
}

func (p *agentPicker) switchModels() {
	if p.modelsFor == p.runWord() {
		return
	}
	if p.parked == nil {
		p.parked = map[string]listedModels{}
	}
	p.parked[p.modelsFor] = p.models
	p.models = p.parked[p.runWord()]
	p.modelsFor = p.runWord()
}

func (m *State) fetchModels(p *agentPicker) tea.Cmd {
	p.switchModels()
	if !p.listsModels() || m.programMissing(p.runWord()) {
		return nil
	}
	p.fetches++
	dead := p.models.epoch != p.epoch
	switch {
	case p.models.state == fetchNone, p.models.state == fetchLoading && dead:
		p.models = listedModels{state: fetchLoading, gen: p.fetches, epoch: p.epoch}
	case p.models.state == fetchFailed && (!p.models.retrying || dead):
		p.models.gen, p.models.epoch, p.models.retrying = p.fetches, p.epoch, true
	default:
		p.fetches--
		return nil
	}
	gen, ctx, program := p.fetches, m.pickerContext(p), p.runWord()
	k := programs.ByProgram(program)
	return func() tea.Msg {
		res, err := listModels(ctx, k)
		return listedModelsMsg{picker: p, program: program, gen: gen, res: res, err: err}
	}
}

func (m *State) handleListedModels(msg listedModelsMsg) {
	p := msg.picker
	if p == nil {
		return
	}
	current := msg.program == p.modelsFor
	was := p.parked[msg.program]
	if current {
		was = p.models
	}
	if (was.state != fetchLoading && !was.retrying) || msg.gen != was.gen {
		return
	}
	got := listedFrom(programs.ByProgram(msg.program), msg.res, msg.err)
	got.gen = was.gen
	if !current {
		p.parked[msg.program] = got
		return
	}
	p.models = got
	if p.Model == "" && !p.ModelSet && p.Identity == nil && programs.ByProgram(msg.program).Launch().ListedEfforts {
		if at := slices.IndexFunc(got.models, func(lm modellist.Model) bool { return lm.Saved }); at >= 0 {
			p.Model = got.models[at].Name
		}
	}
	if p != m.agents.Picker {
		return
	}
	m.syncPicker(p)
	if mn := p.Menu; mn != nil && mn.kind == choiceModel && !mn.typing {
		keep := ""
		if mn.cursor < len(mn.items) && !mn.items[mn.cursor].other {
			keep = mn.items[mn.cursor].value
		}
		mn.items = m.listedModelItems(p)
		mn.cursor = listedModelCursor(mn.items, keep)
	}
	if mn := p.Menu; mn != nil && mn.kind == choiceEffort {
		mn.items = p.effortItems()
		mn.cursor = max(0, slices.IndexFunc(mn.items, func(it menuItem) bool { return !it.dim && it.value == p.Effort }))
	}
}

// listedFrom is what a list read that answered res and err leaves the
// picker with: the names Arbor may pass to k, with what k's catalog says of
// each, or why there are none.
func listedFrom(k programs.Kind, res modellist.Result, err error) listedModels {
	got := listedModels{state: fetchDone, builtin: res.Builtin}
	cat, _ := k.ModelCatalog()
	if cat.Slashes {
		got.leftOut = res.Refused
	}
	switch {
	case errors.Is(err, context.Canceled):
		return listedModels{}
	case err != nil && !errors.Is(err, modellist.ErrNoModels):
		got.state, got.err = fetchFailed, err.Error()
		var out *modellist.SignedOutError
		if errors.As(err, &out) {
			got.signIn = out.SignIn
		}
		return got
	}
	for i, n := range res.Names {
		if !usableModel(k, n) {
			if cat.Slashes {
				got.leftOut++
			}
			continue
		}
		got.names = append(got.names, n)
		if i < len(res.Models) && res.Models[i].Name == n {
			got.models = append(got.models, res.Models[i])
		}
	}
	if len(got.models) != len(got.names) {
		got.models = nil
	}
	return got
}

// passedModel is the name the start passes for m at effort: the name of the
// level when the list gives one name per level, else m's own name.
func passedModel(m modellist.Model, effort string) string {
	if len(m.Variants) == 0 {
		return m.Name
	}
	if slug := m.Variants[effort]; slug != "" {
		return slug
	}
	return m.Variants[m.DefaultEffort]
}

// variantModel is the name to pass to the start for model at effort when
// k's list gives one name per level, "" when it does not.
func variantModel(ms listedModels, model, effort string) string {
	lm, ok := catalogModel(ms, model)
	if !ok || len(lm.Variants) == 0 {
		return ""
	}
	return passedModel(lm, effort)
}

func (p *agentPicker) dropsListedEffort() bool {
	return p.modelsFor == p.runWord() && programs.ByProgram(p.runWord()).Launch().ListedEfforts &&
		(p.models.state == fetchDone || p.models.state == fetchFailed) && !p.models.retrying
}

func (c AgentChoice) listsEffortLevels(k programs.Kind) bool {
	return k.Launch().ListedEfforts && c.effortLevels
}

func (c AgentChoice) noEffortLevels() bool {
	k := c.runKind()
	return len(k.Launch().Efforts) == 0 && !c.listsEffortLevels(k)
}

func (m *State) listedModelItems(p *agentPicker) []menuItem {
	return modelMenu(programs.ByProgram(p.runWord()), p.models, p.Effort)
}

// modelMenu is the Model pop-up of a program that lists its models, in the
// state ms.
func modelMenu(k programs.Kind, ms listedModels, effort string) []menuItem {
	items := []menuItem{{name: "default", detail: k.Name + "'s own", value: ""}}
	if line, why := listedModelsLine(k, ms); line != "" {
		items = append(items, menuItem{name: line, dim: true, refusal: why, identity: -1})
	}
	for i, n := range ms.names {
		it := menuItem{name: cleanModelName(n), value: n}
		if i < len(ms.models) && ms.models[i].Display != "" {
			it.name = cleanModelName(ms.models[i].Display)
			it.detail = cleanModelName(k.Launch().ModelFlag + " " + passedModel(ms.models[i], effort))
		}
		items = append(items, it)
	}
	if ms.leftOut > 0 {
		why := k.Name + " listed " + leftOutNames(ms.leftOut) + " Arbor can't pass to it: a model name is letters, digits and . - _ : @ /, with no spaces"
		items = append(items, menuItem{name: leftOutNames(ms.leftOut) + " left out", dim: true, refusal: why, identity: -1})
	}
	return append(items, menuItem{name: otherModelLabel, detail: "a full model name", other: true})
}

func listedModelsLine(k programs.Kind, ms listedModels) (line, why string) {
	switch {
	case ms.state == fetchLoading || ms.retrying:
		return "loading " + k.Name + "'s models…", k.Name + "'s models are still loading; default and other… work now"
	case ms.state == fetchFailed && ms.signIn != "":
		return "sign in with \"" + ms.signIn + "\" to see models", common.CleanLine(ms.err, 120)
	case ms.state == fetchFailed:
		return "could not list models", k.Name + "'s models could not be listed: " + common.CleanLine(ms.err, 120)
	case ms.state == fetchDone && len(ms.names) == 0:
		return "no models listed", k.Name + " listed no models Arbor may use; default and other… still work"
	case ms.state == fetchDone && ms.builtin:
		return "built-in list, may be out of date", k.Name + " could not refresh its model list, so these are the models built into the installed " + k.Name + "; the list may be out of date"
	}
	return "", ""
}

func leftOutNames(n int) string {
	if n == 1 {
		return "1 name"
	}
	return strconv.Itoa(n) + " names"
}

func listedModelNote(p *agentPicker, model string) string {
	note := baseModelNote(p, model)
	if ms := p.models; ms.state == fetchDone && ms.leftOut > 0 && note != "" {
		note += ", " + strconv.Itoa(ms.leftOut) + " left out"
	}
	return note
}

func baseModelNote(p *agentPicker, model string) string {
	k := programs.ByProgram(p.runWord())
	ms := p.models
	switch {
	case ms.state == fetchLoading || ms.retrying:
		return "loading " + k.Name + "'s models…"
	case ms.state == fetchFailed && ms.signIn != "":
		return common.CleanLine(ms.err, 120)
	case ms.state == fetchFailed:
		return k.Name + "'s models could not be listed: " + common.CleanLine(ms.err, 120)
	case ms.state == fetchDone && len(ms.names) == 0:
		return k.Name + " listed no models Arbor may use"
	case ms.state == fetchDone && model == "" && ms.builtin:
		return k.Name + "'s own; " + strconv.Itoa(len(ms.names)) + " on its built-in list"
	case ms.state == fetchDone && model == "":
		return k.Name + "'s own; " + strconv.Itoa(len(ms.names)) + " listed"
	case ms.state == fetchDone && ms.builtin:
		return strconv.Itoa(len(ms.names)) + " on " + k.Name + "'s built-in list"
	case ms.state == fetchDone:
		return strconv.Itoa(len(ms.names)) + " listed by " + k.Name
	case model == "":
		return k.Name + "'s own"
	}
	return ""
}

// listFailure is why the picked program's models could not be listed,
// whole, for the note under the picker's list; "" when they were.
func (p *agentPicker) listFailure() string {
	if p.modelsFor != p.runWord() || p.models.state != fetchFailed || p.models.retrying || !p.listsModels() {
		return ""
	}
	return listedModelNote(p, p.Model)
}

func listedModelCursor(items []menuItem, model string) int {
	for i, it := range items {
		if !it.other && !it.dim && it.value == model {
			return i
		}
	}
	return len(items) - 1
}

func cleanModelName(name string) string { return common.CleanLine(name, 60) }

// listedModel is what the picked program's catalog says of the model name.
func (p *agentPicker) listedModel(name string) (modellist.Model, bool) {
	if p.modelsFor != p.runWord() {
		return modellist.Model{}, false
	}
	return catalogModel(p.models, name)
}

func catalogModel(ms listedModels, name string) (modellist.Model, bool) {
	if name == "" || ms.state != fetchDone {
		return modellist.Model{}, false
	}
	at := slices.IndexFunc(ms.models, func(m modellist.Model) bool { return m.Name == name })
	if at < 0 {
		return modellist.Model{}, false
	}
	return ms.models[at], true
}

// catalogLevels are the levels the Effort pop-up offers for model, read from
// k's catalog in ms: a listed model's own levels and default; for default and
// a name the catalog doesn't list, the levels any listed model takes, with
// mixed true when some model takes fewer. ok is false when there is no
// catalog with levels to read.
func catalogLevels(k programs.Kind, ms listedModels, model string) (levels []string, def, shown string, mixed, ok bool) {
	if ms.state != fetchDone || !slices.ContainsFunc(ms.models, func(m modellist.Model) bool { return len(m.Efforts) > 0 }) {
		return nil, "", "", false, false
	}
	if m, found := catalogModel(ms, model); found && len(m.Efforts) > 0 {
		return modellist.Efforts(k, m), m.DefaultEffort, m.Shown(), false, true
	}
	if k.Launch().ListedEfforts {
		return nil, "", "", false, false
	}
	levels = modellist.AnyEfforts(k, ms.models)
	for _, m := range ms.models {
		mixed = mixed || len(modellist.Efforts(k, m)) < len(levels)
	}
	return levels, "", "", mixed, true
}

// catalogEfforts is catalogLevels for the picker's Model line, when the
// picker starts a plain agent of the program its list is for.
func (p *agentPicker) catalogEfforts() (levels []string, def, shown string, mixed, ok bool) {
	if p.modelsFor != p.runWord() {
		return nil, "", "", false, false
	}
	return catalogLevels(pickerKind(p.runWord()), p.models, p.Model)
}

// effortItems are the lines of the picker's Effort pop-up.
func (p *agentPicker) effortItems() []menuItem {
	k := pickerKind(p.runWord())
	if p.modelsFor != p.runWord() {
		return effortItems(k)
	}
	return effortMenu(k, p.models, p.Model, p.Effort)
}

// effortMenu is the Effort pop-up for model, with effort picked, when k's
// list is in the state ms: while a catalog loads, default, the picked level
// (not yet checked) and a line saying the levels are loading; once read, the
// levels the model takes; with no catalog, the row's own levels.
func effortMenu(k programs.Kind, ms listedModels, model, effort string) []menuItem {
	if cat, _ := k.ModelCatalog(); cat.Levels && (ms.state == fetchLoading || ms.retrying) {
		why := k.Name + "'s levels come with its model list, which is still loading; default works now"
		items := []menuItem{{name: "default", detail: "no flag", value: ""}}
		if effort != "" {
			items = append(items, menuItem{name: effort, detail: "picked; not checked until the list lands", value: effort})
		}
		return append(items, menuItem{name: "levels are loading…", dim: true, refusal: why, identity: -1})
	}
	levels, def, shown, mixed, ok := catalogLevels(k, ms, model)
	if !ok {
		return effortItems(k)
	}
	first := menuItem{name: "default", detail: "no flag", value: ""}
	if def != "" {
		first.detail = common.CleanLine(shown, 40) + "'s default: " + def
	}
	items := []menuItem{first}
	for _, level := range levels {
		items = append(items, menuItem{name: level, value: level})
	}
	if mixed {
		why := "Arbor doesn't know which levels this model takes: these are the levels " + k.Name + "'s listed models take, and not every one takes them all"
		items = append(items, menuItem{name: "not every model takes every level", dim: true, refusal: why, identity: -1})
	}
	return items
}

// fitEffort puts the Effort line back to default when the Model line's
// model does not take its level, and says so under the list. An identity's
// own level stays, and the start is refused (identityEffortProblem).
func (p *agentPicker) fitEffort() {
	why := p.effortMisfit()
	if why == "" || p.effortFromIdentity() {
		return
	}
	p.Note = why + ", so Effort is back to default"
	p.Effort = ""
}

func (p *agentPicker) effortMisfit() string {
	if p.Effort == "" {
		return ""
	}
	levels, _, shown, _, ok := p.catalogEfforts()
	name := pickerKind(p.runWord()).Name
	switch {
	case !ok && p.dropsListedEffort():
		return "No levels are listed for " + name + "'s model"
	case !ok || slices.Contains(levels, p.Effort):
		return ""
	case shown != "":
		return common.CleanLine(shown, 40) + " doesn't take " + p.Effort
	}
	return "No model " + name + " lists takes " + p.Effort
}

func (p *agentPicker) effortFromIdentity() bool {
	return p.Identity != nil && !p.EffortSet && p.Effort != "" && p.Identity.Role.On(pickerKind(p.runWord()).ID).Effort == p.Effort
}

func (p *agentPicker) identityEffortMisfit() string {
	if !p.effortFromIdentity() {
		return ""
	}
	why := p.effortMisfit()
	if why != "" && p.models.state == fetchFailed {
		return pickerKind(p.runWord()).Name + "'s models could not be listed, so Arbor can't tell whether the model takes " + common.CleanLine(p.Effort, 20)
	}
	return why
}

func (p *agentPicker) effortUnchecked() string {
	k := pickerKind(p.runWord())
	cat, _ := k.ModelCatalog()
	if p.Effort == "" || !cat.Levels || k.Launch().ListedEfforts || p.modelsFor != p.runWord() || p.models.state != fetchFailed || p.models.retrying {
		return ""
	}
	return "not checked: Arbor couldn't read " + k.Name + "'s model list"
}

func (p *agentPicker) identityEffortProblem() string {
	why := p.identityEffortMisfit()
	if why == "" {
		return ""
	}
	return common.CleanLine(p.Identity.identityName(), 24) + " asks for effort " + common.CleanLine(p.Effort, 20) + ". " + why + ". Pick another level or default on the Effort line to start"
}

// PickerLine is one line of a picker pop-up as Arbor shows it. Value is what
// the line passes to the start: a model flag's name or an effort level, ""
// for default.
type PickerLine struct {
	Name, Detail string
	Dim, Other   bool
	Value        string
	Why          string
}

// ProgramLists are a program's Model and Effort pop-ups as the picker shows
// them for a plain start once the program's list read answered res and err.
// Efforts holds the Effort pop-up for each Model line's Value; Other is the
// Effort pop-up for a name typed under other….
type ProgramLists struct {
	Models  []PickerLine
	Efforts map[string][]PickerLine
	Other   []PickerLine
}

// ListsFor is ProgramLists for k, made by the code the picker draws its
// pop-ups with.
func ListsFor(k programs.Kind, res modellist.Result, err error) ProgramLists {
	ms := listedFrom(k, res, err)
	out := ProgramLists{Efforts: map[string][]PickerLine{}}
	for _, it := range modelMenu(k, ms, "") {
		out.Models = append(out.Models, pickerLine(it))
		if it.dim || it.other {
			continue
		}
		for _, e := range effortMenu(k, ms, it.value, "") {
			out.Efforts[it.value] = append(out.Efforts[it.value], pickerLine(e))
		}
	}
	for _, e := range effortMenu(k, ms, otherModelLabel, "") {
		out.Other = append(out.Other, pickerLine(e))
	}
	return out
}

func pickerLine(it menuItem) PickerLine {
	return PickerLine{Name: it.name, Detail: it.detail, Dim: it.dim, Other: it.other, Value: it.value, Why: it.refusal}
}

func (m *State) pickerContext(p *agentPicker) context.Context {
	if p.fetchCtx == nil {
		base := m.agents.Ctx
		if base == nil {
			base = context.Background()
		}
		p.fetchCtx, p.fetchCancel = context.WithCancel(base)
	}
	return p.fetchCtx
}

func (p *agentPicker) stopFetches() {
	if p == nil || p.fetchCancel == nil {
		return
	}
	p.fetchCancel()
	p.fetchCtx, p.fetchCancel = nil, nil
	p.epoch++
}

func (m *State) closePicker() {
	m.agents.Picker.stopFetches()
	m.agents.Picker = nil
}
