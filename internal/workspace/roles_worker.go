package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const RoleWorker RoleKind = "worker"

const WhenKey = "when"

const (
	ReplacesKey = "replaces"
	ReplacesOwn = "own"
	ReplacesOff = "off"
)

const MaxWhen = 300

const WhenPlaceholder = "PLACEHOLDER: say in one line when to use this worker"

func (k RoleKind) startsAgents() bool { return k == RoleAgent || k == RoleWorker }

func (r Role) WhenLeft() bool {
	return r.Kind == RoleWorker && strings.HasPrefix(r.When, "PLACEHOLDER")
}

func WhenRefusal(shortName string) string {
	return shortName + ": say when to use this worker first (Settings, Identities, the when line)"
}

func (r Role) TakesPlace() bool { return r.Kind == RoleWorker && r.Replaces == ReplacesOwn }

func (r Role) IsOff() bool { return r.Kind == RoleWorker && r.Replaces == ReplacesOff }

func (r Role) checkReplaces(seen bool) error {
	switch {
	case !seen:
		return nil
	case r.Kind != RoleWorker:
		return errors.New("replaces only applies to kind: worker")
	case r.Replaces != ReplacesOwn && r.Replaces != ReplacesOff:
		return fmt.Errorf("replaces is %s (in place of each program's own worker) or %s (handed to no agent); leave the line out for a worker beside the program's own", ReplacesOwn, ReplacesOff)
	}
	return nil
}

func (r Role) checkWhen(seen bool) error {
	switch {
	case r.Kind != RoleWorker && seen:
		return errors.New("when only applies to kind: worker")
	case r.Kind != RoleWorker:
		return nil
	case r.When == "":
		return errors.New("a worker needs a when line: one line that says when to use it")
	case utf8.RuneCountInString(r.When) > MaxWhen:
		return fmt.Errorf("when is longer than %d characters", MaxWhen)
	case strings.ContainsFunc(r.When, unicode.IsControl):
		return errors.New("when must be plain text on one line")
	}
	return nil
}

func (r Role) checkWorker(seen map[string]bool) error {
	if err := r.checkReplaces(seen[ReplacesKey]); err != nil {
		return err
	}
	if err := r.checkWhen(seen[WhenKey]); err != nil || r.Kind != RoleWorker {
		return err
	}
	for _, key := range []string{"permission", ExtraFlagsKey} {
		if seen[key] {
			return fmt.Errorf("a worker takes no %s line: only you decide what an agent may do without asking", key)
		}
	}
	return nil
}

func settleWhen(file, old, text string, to RoleKind) (changed, notice string, err error) {
	was, err := parseRole(file, old)
	if err != nil || (was.Kind == RoleWorker) == (to == RoleWorker) {
		return text, "", nil
	}
	if to == RoleWorker {
		text, err = replaceHeaderLine(text, WhenKey, WhenPlaceholder)
		return text, "Saved kind. Now say when to use it, on the when line", err
	}
	if text, err = replaceHeaderLine(text, WhenKey, ""); err != nil {
		return text, "", err
	}
	went := "when line went, as only a worker has one"
	if was.Replaces != "" {
		went = "when and replaces lines went, as only a worker has them"
	}
	text, err = replaceHeaderLine(text, ReplacesKey, "")
	return text, "Saved kind. Its " + went + " (the old file is in backups/identities)", err
}

func takesNoEffort(program string) bool {
	return !programs.ByID(program).Has(programs.Effort)
}

func (r Role) WorkerOn(program string) Role {
	on := r.On(program)
	if r.Kind == RoleWorker && takesNoEffort(program) {
		on.Effort = ""
	}
	return on
}

func (r Role) NotUsed(program string) []string {
	if r.Kind != RoleWorker || r.Backend == "" {
		return nil
	}
	other := program != r.Backend
	var out []string
	if r.Model != "" && other && r.Models[program] == "" {
		out = append(out, "model "+cleanOneLine(r.Model, 60))
	}
	if r.Effort != "" && (other && r.Efforts[program] == "" || takesNoEffort(program)) {
		out = append(out, "effort "+cleanOneLine(r.Effort, 20))
	}
	return out
}

func (r Role) NotUsedLine(program string) string {
	parts := r.NotUsed(program)
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " and ") + " not used on " + programs.ByID(program).Name
}

func readyWorker(r Role) bool { return r.Kind == RoleWorker && !r.WhenLeft() && !r.PlaceholderLeft() }

func WorkerRoles(roles []Role) []Role {
	var out []Role
	for _, r := range roles {
		if readyWorker(r) && !r.IsOff() {
			out = append(out, r)
		}
	}
	return out
}

func (w *Workspace) RequestWorkerRole(name string) (Role, error) {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return Role{}, err
	}
	r, ok := FindRole(roles, strings.TrimSpace(name))
	if ok && r.IsOff() && r.IsTheWorker() {
		return Role{}, workerIsOff(r)
	}
	if !ok || r.Kind != RoleWorker {
		return w.requestCraftAmong(name, slices.DeleteFunc(roles, func(r Role) bool { return r.Kind == RoleWorker && !readyWorker(r) }), RoleKind.startsAgents)
	}
	switch short := cleanOneLine(r.Name, 40); {
	case r.WhenLeft():
		return Role{}, errors.New(WhenRefusal(short))
	case r.PlaceholderLeft():
		return Role{}, errors.New(PlaceholderRefusal(short))
	}
	return r, nil
}

type HelperWorker struct {
	File, Worker, Slug, Name, When, Prompt, Model, Effort string
	Native                                                []string
}

func (h HelperWorker) Called() []string {
	if len(h.Native) > 0 {
		return h.Native
	}
	return []string{h.Name}
}

func (h HelperWorker) Under(native []string) HelperWorker {
	h.Native, h.Name = native, nativeNames(native)
	return h
}

func nativeNames(native []string) string { return programs.JoinNames(native, "and") }

func HelperCall(program, worker string) string {
	give, slug := programs.ByID(program).Launch().Helpers, roleSlug(worker)
	if !give.Given() || slug == "" {
		return ""
	}
	return give.Prefix + slug
}

func (r Role) FitsProgram(program string) bool {
	if made := r.madeFor(); made != "" {
		return made == program
	}
	return slices.Contains(RoleBackends(), program)
}

func FieldKeysOf(kind RoleKind) []string {
	if kind != RoleWorker {
		return RoleFieldKeys()
	}
	return []string{"name", "kind", WhenKey, "backend", "model", "effort", "prompt_file"}
}

type HelperLeft struct {
	File, Worker, Why, Print string
	Broken, Filled, InFiles  bool
	Native                   []string
	Own, In, Other           string
	Spare                    *HelperWorker
}

func (l HelperLeft) settingWords(program string) string {
	def := programs.ByID(program).HelperDefaults()
	parts := def.Plain(l.Native)
	switch {
	case len(parts) == 0:
		return ""
	case l.Own != "":
		return "some helpers get your own " + nativeNames(parts)
	case slices.Contains(l.Native, def.Prompt):
		return l.Why
	case l.InFiles:
		return "some helpers go without its " + nativeNames(parts)
	}
	return "without its " + nativeNames(parts)
}

func (l HelperLeft) Line(program string) string {
	name, in := programs.ByID(program).Name, ""
	if l.In != "" {
		in = " in " + l.In
	}
	switch native := nativeNames(l.Native); {
	case native == "" || l.Filled:
		return name + " has no subagent for the worker " + l.Worker + ": " + l.Why
	case l.Other != "":
		return "On " + name + ", " + l.Other + " takes the place of its own " + native + " instead, as it is made for " + name
	case l.settingWords(program) != "":
		return l.settingLine(program, "On "+name+in+", ")
	case l.Own != "":
		return "On " + name + in + ", Arbor hands over nothing as " + native + ": you have your own (" + l.Own + "), and yours is kept"
	default:
		return name + in + " keeps its own " + native + ", not your worker " + l.Worker + ": " + l.Why
	}
}

func (l HelperLeft) settingLine(program, on string) string {
	words, def := l.settingWords(program), programs.ByID(program).HelperDefaults()
	switch {
	case l.Own != "":
		rest := " and the rest of your worker " + l.Worker
		if len(l.Native) == len(def.Keys()) {
			rest = ", not those of your worker " + l.Worker
		}
		return on + words + rest + ": " + nativeNames(l.Native) + " in " + l.Own + ". They are " + def.Beyond
	case slices.Contains(l.Native, def.Prompt):
		return on + words
	case l.InFiles:
		return on + "some helpers get your worker " + l.Worker + " without its " + nativeNames(def.Plain(l.Native)) + ": " + l.Why + ". They are " + def.Beyond
	}
	return on + "helpers get your worker " + l.Worker + " " + words + ": " + l.Why
}

type HelperAnswer struct {
	Calls map[string]string
	Left  map[string]HelperLeft
	Kept  []HelperLeft
	None  string
}

type HelperAnswers struct {
	Roles map[string]string
	On    map[string]HelperAnswer
}

func rolePrint(r Role) string { return fmt.Sprintf("%+v", r) }

func NewHelperAnswers(roles []Role, on map[string]HelperAnswer) HelperAnswers {
	a := HelperAnswers{Roles: map[string]string{}, On: on}
	for _, r := range roles {
		a.Roles[r.File] = rolePrint(r)
	}
	return a
}

func (a HelperAnswers) Knows(r Role) bool {
	print, ok := a.Roles[r.File]
	return ok && len(a.On) > 0 && print == rolePrint(r)
}

const AskingWorks = "; asking Arbor for it still works"

func left(r Role, why string) HelperLeft {
	return HelperLeft{File: r.File, Worker: cleanOneLine(r.Name, 40), Why: why}
}

func leftOn(program string, r Role, why string) HelperLeft {
	l := left(r, why)
	if r.TakesPlace() {
		l.Native = programs.ByID(program).Launch().Helpers.Native
	}
	return l
}

func placeTaker(roles []Role, program string) (taker string, out []HelperLeft) {
	var all, made []Role
	for _, r := range WorkerRoles(roles) {
		if !r.TakesPlace() || !r.FitsProgram(program) {
			continue
		}
		if all = append(all, r); r.madeFor() != "" {
			made = append(made, r)
		}
	}
	first := made
	if len(first) == 0 {
		first = all
	}
	for _, r := range all {
		if len(first) == 1 {
			if r.File != first[0].File {
				l := leftOn(program, r, "")
				l.Other = cleanOneLine(first[0].Name, 40)
				out = append(out, l)
			}
			continue
		}
		var others []string
		for _, o := range first {
			if o.File != r.File {
				others = append(others, cleanOneLine(o.Name, 40))
			}
		}
		out = append(out, leftOn(program, r, "the same place is asked for by "+programs.JoinNames(others, "and")+" too, so none of them gets it"+AskingWorks))
	}
	if len(first) == 1 {
		taker = first[0].File
	}
	return taker, out
}

func helperRoles(roles []Role, program string) (use []Role, out []HelperLeft) {
	if !programs.ByID(program).Has(programs.WorkerHelpers) {
		return nil, nil
	}
	give, taken := programs.ByID(program).Launch().Helpers, map[string]string{}
	taker, out := placeTaker(roles, program)
	for _, r := range WorkerRoles(roles) {
		if !r.FitsProgram(program) {
			continue
		}
		if r.TakesPlace() {
			if r.File == taker {
				use = append(use, r)
			}
			continue
		}
		name := HelperCall(program, r.Name)
		if name == "" {
			out = append(out, left(r, "a subagent's name needs a letter a to z or a digit in it"+AskingWorks))
			continue
		}
		if give.LettersOnly && strings.ContainsAny(name, "0123456789") {
			out = append(out, left(r, programs.ByID(program).Name+" takes a subagent's name only in letters a to z, and "+name+" has a digit"+AskingWorks))
			continue
		}
		if first, ok := taken[name]; ok {
			out = append(out, left(r, "its subagent name "+name+" is already "+first+"'s"+AskingWorks))
			continue
		}
		taken[name] = cleanOneLine(r.Name, 40)
		use = append(use, r)
	}
	return use, out
}

func (w *Workspace) HelperWorkers(program, userHome string) (use []HelperWorker, out []HelperLeft) {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return nil, []HelperLeft{{Worker: "of any name", Why: "the identities can't be read: " + cleanOneLine(err.Error(), 100)}}
	}
	unfit := map[string]error{}
	for _, r := range WorkerRoles(roles) {
		if r.TakesPlace() && r.FitsProgram(program) && programs.ByID(program).Has(programs.WorkerHelpers) {
			if _, err := workerPrompt(r, userHome); err != nil {
				unfit[r.File] = err
			}
		}
	}
	fit, named := helperRoles(slices.DeleteFunc(slices.Clone(roles), func(r Role) bool { return unfit[r.File] != nil }), program)
	broken := map[string]bool{}
	for _, r := range WorkerRoles(roles) {
		if !r.FitsProgram(program) {
			continue
		}
		if err := promptFileProblem(r, userHome); err != nil {
			l := leftOn(program, r, err.Error())
			l.Broken, broken[r.File] = true, true
			out = append(out, l)
		} else if unfit[r.File] != nil {
			out = append(out, leftOn(program, r, unfit[r.File].Error()))
		}
	}
	for _, l := range spared(roles, named, program, userHome) {
		if !broken[l.File] {
			out = append(out, l)
		}
	}
	for _, r := range fit {
		if broken[r.File] {
			continue
		}
		h, err := helperWorker(r, program, userHome)
		if err != nil {
			out = append(out, leftOn(program, r, err.Error()))
			continue
		}
		use = append(use, h)
	}
	return use, out
}

func helperWorker(r Role, program, userHome string) (HelperWorker, error) {
	prompt, err := workerPrompt(r, userHome)
	if err != nil {
		return HelperWorker{}, err
	}
	on := r.WorkerOn(program)
	h := HelperWorker{File: r.File, Worker: cleanOneLine(r.Name, 40), Slug: roleSlug(r.Name), Name: HelperCall(program, r.Name), When: cleanOneLine(r.When, MaxWhen), Prompt: prompt, Model: on.Model, Effort: on.Effort}
	if r.TakesPlace() {
		h = h.Under(programs.ByID(program).Launch().Helpers.Native)
	}
	return h, nil
}

func spared(roles []Role, named []HelperLeft, program, userHome string) []HelperLeft {
	only := -1
	for i, l := range named {
		if l.Other == "" {
			continue
		}
		if only >= 0 {
			return named
		}
		only = i
	}
	if only < 0 {
		return named
	}
	for _, r := range roles {
		if r.File != named[only].File {
			continue
		}
		if h, err := helperWorker(r, program, userHome); err == nil {
			named[only].Spare = &h
		}
	}
	return named
}

func promptFilePath(r Role, userHome string) string {
	if r.PromptFile == "~" || strings.HasPrefix(r.PromptFile, "~/") {
		return filepath.Join(userHome, strings.TrimPrefix(r.PromptFile, "~"))
	}
	return r.PromptFile
}

func promptFileProblem(r Role, userHome string) error {
	if r.PromptFile == "" {
		return nil
	}
	path := promptFilePath(r, userHome)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return errors.New("its prompt file was not found")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("its prompt file can't be read")
	}
	_ = f.Close()
	return nil
}

const maxHelperPrompt = 64 << 10

func workerPrompt(r Role, userHome string) (string, error) {
	base := ""
	if r.PromptFile != "" {
		path := promptFilePath(r, userHome)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("its prompt file was not found")
		}
		if info.Size() > maxHelperPrompt {
			return "", fmt.Errorf("its prompt file is longer than %d KB", maxHelperPrompt>>10)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", errors.New("its prompt file can't be read")
		}
		base = string(data)
	}
	text := strings.TrimSpace(CombinePrompt(base, r.Prompt))
	switch {
	case text == "":
		return "", errors.New("it has no prompt yet")
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return "", errors.New("its prompt is not plain text")
	case len(text) > maxHelperPrompt:
		return "", fmt.Errorf("its prompt is longer than %d KB", maxHelperPrompt>>10)
	}
	return text, nil
}

func byProgram(find func(id string) string) (order []string, on map[string][]string) {
	on = map[string][]string{}
	for _, id := range RoleBackends() {
		what := find(id)
		if what == "" {
			continue
		}
		if on[what] == nil {
			order = append(order, what)
		}
		on[what] = append(on[what], programs.ByID(id).Name)
	}
	return order, on
}

func HelperCalls(a HelperAnswers, r Role) string {
	if !a.Knows(r) {
		return ""
	}
	order, on := byProgram(func(id string) string { return a.On[id].Calls[r.File] })
	var parts []string
	for _, call := range order {
		parts = append(parts, call+" on "+programs.JoinNames(on[call], "and"))
	}
	return strings.Join(parts, ", ")
}

func (a HelperAnswers) Broken(r Role) string {
	if !a.Knows(r) {
		return ""
	}
	for _, id := range RoleBackends() {
		if l := a.On[id].Left[r.File]; l.Broken {
			return l.Why
		}
	}
	return ""
}

func placeGaps(a HelperAnswers, r Role) []string {
	var out []string
	for _, id := range RoleBackends() {
		if !r.FitsProgram(id) {
			continue
		}
		k, on := programs.ByID(id), a.On[id]
		give := k.Launch().Helpers
		if !k.Has(programs.WorkerHelpers) {
			out = append(out, k.Name+" keeps its own worker: "+give.Keeps+". Asking Arbor for this one works there.")
			continue
		}
		if on.None != "" {
			out = append(out, HelperLeft{Worker: cleanOneLine(r.Name, 40), Native: give.Native, Why: on.None}.Line(id)+".")
			continue
		}
		for _, l := range on.Kept {
			if l.File == r.File {
				out = append(out, l.Line(id)+".")
			}
		}
		if on.Calls[r.File] != "" && give.Copies != "" {
			out = append(out, "On "+k.Name+", "+give.Copies+".")
		}
	}
	return out
}

func HelperGaps(a HelperAnswers, r Role) []string {
	if r.Kind != RoleWorker || !readyWorker(r) {
		return nil
	}
	if r.IsOff() {
		return []string{"It is off: each program uses its own worker, and no agent is handed this one. Asking Arbor for it by name works."}
	}
	if !a.Knows(r) {
		return []string{"Arbor is checking which programs get it as a subagent."}
	}
	if why := a.Broken(r); why != "" {
		return []string{"No program gets it as a subagent, and asking Arbor for it is refused: " + why + "."}
	}
	if r.TakesPlace() {
		return placeGaps(a, r)
	}
	var out []string
	switch {
	case r.Backend == "":
		out = append(out, programs.Without(programs.WorkerHelpers))
	case !programs.ByID(r.Backend).Has(programs.WorkerHelpers):
		out = append(out, programs.ByID(r.Backend).Lacks(programs.WorkerHelpers)+".")
	}
	order, on := byProgram(func(id string) string {
		switch {
		case !r.FitsProgram(id) || !programs.ByID(id).Has(programs.WorkerHelpers):
			return ""
		case a.On[id].Left[r.File].Why != "":
			return a.On[id].Left[r.File].Why
		}
		return a.On[id].None
	})
	for _, why := range order {
		out = append(out, "Not a subagent on "+programs.JoinNames(on[why], "or")+": "+why+".")
	}
	return out
}

const workerListHead = "## Workers you can ask for\n\n" +
	"These are saved workers, not running agents. The lead and the specialists ask Arbor to start one, on any program its line allows: " +
	"arbor worker request --identity \"WORKER\" --program PROGRAM --name NAME --task \"what to do\" (arbor_request_worker does the same). " +
	"In an agent Arbor started after the worker was saved, the program can also run it as a subagent of its own, under the name its line gives for that program.\n\n"

func HasWorkerList(team string) bool {
	title, _, _ := strings.Cut(workerListHead, "\n")
	return strings.Contains(team, "\n"+title+"\n")
}

func WorkerList(roles []Role, a HelperAnswers) string {
	workers := WorkerRoles(roles)
	if len(workers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(workerListHead)
	for _, r := range workers {
		program := "on any program (say which)"
		if r.Backend != "" {
			program = "on " + programs.ByID(r.Backend).Name + " unless you name another"
		}
		if why := a.Broken(r); why != "" {
			b.WriteString("* " + CleanTeamName(r.Name) + ": can't be started now, " + why + ".\n")
			continue
		}
		b.WriteString("* " + CleanTeamName(r.Name) + ", " + program + ": " + strings.TrimRight(cleanOneLine(r.When, MaxWhen), ".") + ".")
		if calls := HelperCalls(a, r); calls != "" {
			b.WriteString(" As a subagent: " + calls + ".")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (w *Workspace) RolesStamp() string {
	entries, err := os.ReadDir(w.RolesDir())
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, e := range entries {
		if info, err := os.Stat(w.RolePath(e.Name())); err == nil && strings.HasSuffix(e.Name(), ".md") {
			fmt.Fprintf(&b, "%s %d %d\n", e.Name(), info.Size(), info.ModTime().UnixNano())
		}
	}
	return b.String()
}

func (w *Workspace) savedWorkerLines() string {
	roles, _, err := w.LoadRoles()
	if err != nil || len(WorkerRoles(roles)) == 0 {
		return ""
	}
	return "The workers the owner saved, and what each is for, are listed at the end of the team file: to ask for one, give its name to --identity (identity in arbor_request_worker)."
}
