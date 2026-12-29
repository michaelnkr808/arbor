package settingsview

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Identities page (it was a Settings tab, and before that the
// Roles tab).
//
// The idea in plain words: an identity is a "who does this job" file. The tab
// lists two kinds in one list. First Arbor's own roles (roles/*.md): pick one
// and a little form shows each setting, and Enter on a row changes it, with a
// picker when there are fixed choices and a text box when there are not. Then
// Claude Code's own agents (~/.claude/agents, and the open project's
// .claude/agents): these belong to Claude Code, not to Arbor, so Arbor only
// shows them. e opens the real file in your editor, and the editor is the only
// thing that ever changes those files.
//
// The role files are read and written by the workspace package (SetRoleField
// checks a change with the loader's own rules and keeps a backup). The agent
// files are read by the claudeagents package. This file is the list, the form,
// the keys and the editor hand-off.
//
// A role may name a backend that can't do its kind of job (an old role on an
// API backend Arbor no longer has, say). The tab marks it in red, and starting it refuses
// with the same reason (see resolveAgentStart in internal/app).

// RoleMode says what the Identities page is doing.
type RoleMode int

// The modes of the Identities page.
const (
	RoleList   RoleMode = iota // browsing the list
	RoleKind                   // choosing the kind of a new role: 1, 2 or 3
	RoleName                   // typing the name of a new role
	RoleDelete                 // answering "delete? y/n"
	RoleForm                   // moving through a role's form
	RolePick                   // choosing a value from a short list
	RoleText                   // typing a value for one form row
	RoleTurn                   // answering "turn it into the Worker? y/n"
)

// rolePreviewLines is how many lines of a role's prompt the right pane shows.
const rolePreviewLines = 40

// The two picker entries that are not values.
const (
	noneChoice       = "(none)"
	typeChoice       = "other…"
	anyProgramChoice = "any program"
)

// agentNotice is what n, d and Enter say on a Claude Code agent row.
const agentNotice = "Claude Code agents are read-only here; e opens the file in your editor"

// agentCoreKeys are the header fields an agent form always lists (with
// "(not set)" when the file has no such line). Other keys the file has follow.
var agentCoreKeys = []string{"name", "description", "model", "effort", "tools", "isolation"}

// roleHints are the allowed values shown beside each form row, short.
var roleHints = map[string]string{
	"name":             "any name, unique",
	"kind":             "agent | headless | review | worker",
	"when":             "one line: when to use this worker (kind worker only)",
	"backend":          "claudecode | codex | opencode | grok | antigravity | muse, or any program (kind agent or worker)",
	"model":            "a model name, or none",
	"permission":       "none | acceptEdits | plan | manual | dontAsk | auto (" + programs.With(programs.PermissionModes) + " only; choosing one sets skip_permissions to false)",
	"skip_permissions": "true | false (kind agent only; true takes the permission mode out)",
	"prompt_file":      "a file path, or none (then the text below the header is the prompt; with both, the file comes first)",
}

// knownModels are the model names offered for a backend in the model picker.
// They are suggestions; "other…" takes any other.
func knownModels(backend string) []string {
	switch backend {
	case keys.ClaudeCode:
		return slices.Clone(keys.ClaudeModels)
	case keys.Codex:
		if m := keys.DefaultModel(backend); m != "" {
			return []string{m}
		}
	}
	return nil
}

// rolesTab is the Identities page's state.
type rolesTab struct {
	roles     []workspace.Role
	problems  []workspace.RoleProblem
	agents    []claudeagents.Agent // Claude Code's agents, read-only
	previews  map[string][]string  // the first lines of each role's prompt, by file
	mode      RoleMode
	kind      workspace.RoleKind // the kind chosen for a new role
	variantOf string             // the role file a variant is being made from; "" for a plain new role
	renameOf  string             // the role file being renamed; "" when no rename is asked
	// open says which roles show their variants: role file name -> true.
	// Roles start folded, and what was opened stays open for the session.
	open       map[string]bool
	foldPrefix bool            // z was pressed: the next o, c or a folds
	input      textinput.Model // the name of a new role, or a typed form value
	message    string          // a plain error or hint
	// The form of the selected role.
	formRow int      // the row the cursor is on
	editKey string   // the header key a text box is editing
	choices []string // the picker's entries
	pickAt  int      // the picker's cursor
	lists   map[string]RoleLists
	reading map[string]bool

	canMakeWorker bool
	toldRunning   bool
	workerBefore  string
	// lastEdit is the editor command most recently handed to Bubbletea. It is
	// kept so tests can look at the command without running an editor.
	lastEdit *exec.Cmd
}

// RoleEditedMsg arrives when the editor has closed.
type RoleEditedMsg struct {
	File string // the role file or agent path that was opened; "" when the folder was opened
	Err  error
}

// reloadRoles reads the roles folder and the Claude Code agent folders again
// and puts the cursor on the row with the given file name or agent path (or
// keeps it near where it was).
func (s *State) reloadRoles(h Host, selectFile string) {
	tab := &s.page.roles
	tab.roles, tab.problems, tab.previews = nil, nil, map[string][]string{}
	tab.agents = claudeagents.Load(h.ClaudeAgentFolders()...)
	_, tab.canMakeWorker = h.Workspace().(WorkerFiles)
	if roles, problems, err := h.Workspace().LoadRoles(); err != nil {
		tab.message = err.Error()
	} else {
		tab.roles, tab.problems = roles, problems
	}
	for _, r := range tab.roles {
		tab.previews[r.File] = promptPreviewLines(r, h.UserHome())
	}
	tab.openAncestorsOf(selectFile) // a new variant is not hidden under a folded parent
	at := &s.page.cursors[TabRoles]
	for i, file := range tab.files() {
		if file == selectFile && file != "" {
			*at = i
		}
	}
	*at = common.ClampTo(*at, s.roleCount())
	// A form, picker or text box only makes sense on a good role. If the
	// selected row is no longer one (the editor broke the file, or it is
	// gone), go back to the list.
	switch tab.mode {
	case RoleForm, RolePick, RoleText:
		if s.SelectedRole().Role == nil {
			tab.mode = RoleList
		}
	default:
		// the other modes do not depend on the selected row
	}
}

// entryKind says what one row of the list is.
type entryKind int

const (
	entryRole entryKind = iota
	entryProblem
	entryAgent
	entryNoWorker
)

// roleEntry is one visible row: what it is, which item of that kind, and, for
// a role, how it sits in the nested list.
type roleEntry struct {
	group    identityGroup // the heading the row sits under
	kind     entryKind
	idx      int  // index into roles, problems or agents
	depth    int  // 0 for a top-level role, 1 for a variant, and so on
	parent   int  // roles index of the role this one hangs under, or -1
	hasKids  bool // variants hang under this role
	foldOpen bool // with hasKids: the variants are showing
}

// identityGroup is the heading a row sits under on the Identities page.
type identityGroup int

// The groups, top to bottom.
const (
	groupAgents identityGroup = iota // kind agent
	groupWorkers
	groupJobs    // kind headless: Fold
	groupReviews // kind review
	groupBad     // role files that can't be used
	groupClaude  // Claude Code's own agents, read-only
)

// groupHeads are the small dim headings, by group.
var groupHeads = [...]string{"Agents", "Workers", "Background jobs", "Reviews", "Can't be used", "From Claude Code (read-only)"}

// roleGroup is the group of a role's kind.
func roleGroup(k workspace.RoleKind) identityGroup {
	switch k {
	case workspace.RoleHeadless:
		return groupJobs
	case workspace.RoleReview:
		return groupReviews
	case workspace.RoleWorker:
		return groupWorkers
	case workspace.RoleAgent:
		// the first group, below
	}
	return groupAgents
}

// entries lists the visible rows in order: good roles grouped by kind, with
// their variants nested under them (a folded role hides its variants; a
// variant stays under its parent whatever its own kind says), bad role files,
// the Claude Code agents.
func (t *rolesTab) entries() []roleEntry {
	var visible []roleEntry
	shown := map[int]bool{}            // roles index -> its variants may show
	groupOf := map[int]identityGroup{} // roles index -> the group of the top of its tree
	rootOf := map[int]int{}
	worker, hasWorker := t.worker()
	workerAt := -1
	for _, slot := range workspace.ArrangeRoles(t.roles) {
		role := t.roles[slot.Index]
		g := roleGroup(role.Kind)
		rootOf[slot.Index] = slot.Index
		if hasWorker && role.File == worker.File {
			g, workerAt = groupWorkers, slot.Index
		}
		if slot.Parent >= 0 {
			g, rootOf[slot.Index] = groupOf[slot.Parent], rootOf[slot.Parent]
		}
		groupOf[slot.Index] = g
		if slot.Parent >= 0 && !shown[slot.Parent] {
			continue // somewhere above is folded
		}
		open := t.open[role.File]
		shown[slot.Index] = open
		visible = append(visible, roleEntry{group: g, kind: entryRole, idx: slot.Index, depth: slot.Depth, parent: slot.Parent, hasKids: slot.HasChildren, foldOpen: open})
	}
	workerFirst(visible, rootOf, workerAt)
	var out []roleEntry
	for _, g := range []identityGroup{groupAgents, groupWorkers, groupJobs, groupReviews} {
		_, other := t.otherKind()
		if g == groupWorkers && t.canMakeWorker && (other || workspace.NoWorkerFile(t.roles, t.problems)) {
			out = append(out, roleEntry{group: g, kind: entryNoWorker, idx: -1, parent: -1})
		}
		for _, e := range visible {
			if e.group == g {
				out = append(out, e)
			}
		}
	}
	for i := range t.problems {
		out = append(out, roleEntry{group: groupBad, kind: entryProblem, idx: i, parent: -1})
	}
	for i := range t.agents {
		out = append(out, roleEntry{group: groupClaude, kind: entryAgent, idx: i, parent: -1})
	}
	return out
}

// openAncestorsOf opens every role the role in file hangs under, so the role
// is on screen.
func (t *rolesTab) openAncestorsOf(file string) {
	if file == "" {
		return
	}
	slots := workspace.ArrangeRoles(t.roles)
	parent := map[int]int{}
	for _, slot := range slots {
		parent[slot.Index] = slot.Parent
	}
	for _, slot := range slots {
		if t.roles[slot.Index].File != file {
			continue
		}
		if t.open == nil {
			t.open = map[string]bool{}
		}
		for p := slot.Parent; p >= 0; p = parent[p] {
			t.open[t.roles[p].File] = true
		}
	}
}

// files lists the file names in row order: roles, bad role files, then the
// paths of the Claude Code agents.
func (t *rolesTab) files() []string {
	var out []string
	for _, e := range t.entries() {
		switch e.kind {
		case entryRole:
			out = append(out, t.roles[e.idx].File)
		case entryProblem:
			out = append(out, t.problems[e.idx].File)
		case entryAgent:
			out = append(out, t.agents[e.idx].Path)
		case entryNoWorker:
			out = append(out, "")
		}
	}
	return out
}

// roleCount is the number of rows: the visible roles, the bad files and the
// Claude Code agents.
func (s *State) roleCount() int { return len(s.page.roles.entries()) }

// RoleRow says what the cursor is on.
type RoleRow struct {
	Role    *workspace.Role        // a good role file
	Problem *workspace.RoleProblem // a role file that can't be used
	Agent   *claudeagents.Agent    // a Claude Code agent file (read-only)

	NoWorker bool
}

// SelectedRole is the row under the cursor on the Identities page.
func (s *State) SelectedRole() RoleRow {
	tab := &s.page.roles
	entries := tab.entries()
	if len(entries) == 0 {
		return RoleRow{} // no roles at all: the zero row stands for "nothing selected"
	}
	e := entries[common.ClampTo(s.page.cursors[TabRoles], len(entries))]
	switch e.kind {
	case entryRole:
		return RoleRow{Role: &tab.roles[e.idx]}
	case entryProblem:
		return RoleRow{Problem: &tab.problems[e.idx]}
	case entryAgent:
		return RoleRow{Agent: &tab.agents[e.idx]}
	case entryNoWorker:
		return RoleRow{NoWorker: true}
	}
	return RoleRow{}
}

// file is the row's role file name, or "" for an agent or no row.
func (r RoleRow) file() string {
	switch {
	case r.Role != nil:
		return r.Role.File
	case r.Problem != nil:
		return r.Problem.File
	}
	return ""
}

// cantDo is the reason a role's backend can't do its kind of job, or "".
func cantDo(r workspace.Role) string {
	if r.CanDoKind() {
		return ""
	}
	return fmt.Sprintf("backend can't do this: %s can't do kind %s", common.BackendName(r.Backend), r.Kind)
}

// ListWidth is how many columns the Identities list wants: the longest row
// with its tag, the marks and the margin. The page uses it to share the width
// between the two panes.
func (s *State) ListWidth() int {
	most := 0
	for _, row := range s.RoleRows() {
		w := ansi.StringWidth(ui.OneLine(row.Text)) + row.Indent + 3 // the bar, a space, the mark's room
		if row.Tag != "" {
			w += 2 + ansi.StringWidth(ui.OneLine(row.Tag))
		}
		if row.Bad {
			w += 2
		}
		most = max(most, w, ansi.StringWidth(row.Head)+2)
	}
	return most
}

// RoleRows are the tab's rows as drawn.
func (s *State) RoleRows() []ui.SettingsRow {
	tab := &s.page.roles
	var rows []ui.SettingsRow
	last := identityGroup(-1)
	for _, e := range tab.entries() {
		var row ui.SettingsRow
		switch e.kind {
		case entryRole:
			row = roleRow(tab.roles[e.idx], e)
			if r := tab.roles[e.idx]; tab.isTheWorker(r) {
				row.Tag = onWord(r)
			}
		case entryProblem:
			row = ui.SettingsRow{Text: tab.problems[e.idx].File, Bad: true}
		case entryAgent:
			row = agentRow(tab.agents[e.idx])
		case entryNoWorker:
			row = ui.SettingsRow{Text: workspace.WorkerName, Tag: workerOff}
		}
		row.Indent = 2
		if e.group != last {
			row.Head, last = groupHeads[e.group], e.group
		}
		rows = append(rows, row)
	}
	return rows
}

// roleRow is the list row of a role. A variant is indented under its parent
// with └; a role that has variants carries a fold marker, ▸ when they are
// folded away and ▾ when they show.
func roleRow(r workspace.Role, e roleEntry) ui.SettingsRow {
	text := common.CleanLine(r.Name, 30)
	var tag []string // the model, dim after the name; a backend other than Claude Code comes first
	switch r.Backend {
	case workspace.BackendClaudeCode:
	case "":
		tag = append(tag, anyProgramChoice)
	default:
		tag = append(tag, common.ShortBackend(r.Backend))
	}
	if r.Model != "" {
		tag = append(tag, common.CleanLine(r.Model, 20))
	}
	prefix := ""
	if e.depth > 0 {
		prefix = strings.Repeat("  ", e.depth-1) + "└ "
	}
	if e.hasKids {
		prefix += "▸ "
		if e.foldOpen {
			prefix = strings.TrimSuffix(prefix, "▸ ") + "▾ "
		}
	}
	tagText := strings.Join(tag, " ")
	if strings.EqualFold(tagText, text) {
		tagText = "" // it only repeats the name
	}
	return ui.SettingsRow{Text: prefix + text, Tag: tagText, Bad: cantDo(r) != ""}
}

// agentRow is the list row of a Claude Code agent: its name and its model as
// the dim tag ("repo" first when the agent lives in the project), or, for a
// file that can't be read, the reason.
func agentRow(a claudeagents.Agent) ui.SettingsRow {
	if a.Problem != "" {
		return ui.SettingsRow{Text: a.File + ": " + common.CleanLine(a.Problem, 60), Bad: true}
	}
	var tag []string
	if a.InRepo {
		tag = append(tag, "repo")
	}
	if v, _ := a.Value("model"); v != "" {
		tag = append(tag, common.CleanLine(v, 20))
	}
	return ui.SettingsRow{Text: common.CleanLine(a.Name, 30), Tag: strings.Join(tag, " "), Dim: true}
}

// CheckRoles reads the roles once at startup and, if some files can't be used,
// says so in the status line (like the role examples). It does nothing without a
// project.
func CheckRoles(h Host) {
	_, problems, err := h.Workspace().LoadRoles()
	switch {
	case err != nil:
		h.AddNotice("Could not read the identities: " + err.Error())
	case len(problems) > 0:
		h.AddNotice(fmt.Sprintf("%d identity file(s) can't be used (the Identities page shows why)", len(problems)))
	}
}

// ---- drawing ----

// identityKeys is the keys line of the list.
var identityKeys = []string{"↵ edit", "e prompt", "n new", "v variant", "r rename", "d delete"}

// identityPromptRows is how many wrapped lines of a prompt the right pane
// shows before the "e opens the full prompt" line.
const identityPromptRows = 0 // 0: the prompt fills what is left of the pane

// identityDetail is the right pane of the Identities page for the selected
// row: a short readable summary in list mode, the form while one is being
// changed.
func (s *State) identityDetail(h Host, width, height int) string {
	tab := &s.page.roles
	sel := s.SelectedRole()
	d := ui.IdentityDetail{Keys: identityKeys, PromptRows: identityPromptRows, PromptHint: "e opens the full prompt", MoreHint: "↵ shows"}
	problem := tab.message
	switch {
	case sel.Role != nil:
		r := *sel.Role
		if reason := cantDo(r); reason != "" && problem == "" {
			problem = reason
		}
		d.Lines = []ui.PageLine{{Text: r.Name, Style: ui.PageHead}}
		if problem != "" {
			d.Lines = append(d.Lines, ui.PageLine{Text: problem, Style: ui.PageBad})
		}
		switch tab.mode {
		case RoleForm, RolePick, RoleText:
			d.Lines = append(d.Lines, ui.PageLine{})
			d.Lines = append(d.Lines, s.roleFormLines(h, r)...)
			d.Focus = max(0, slices.IndexFunc(d.Lines, func(l ui.PageLine) bool { return strings.HasPrefix(l.Text, formCursor) }))
			d.Prompt, d.PromptHint = nil, ""
			d.Keys = []string{"j k move", "↵ change", "e prompt", "Esc back"}
		default:
			var lines []ui.PageLine
			switch {
			case tab.isTheWorker(r):
				lines = append(theWorkerLines(helperAnswers(h), tab.roles, r, h.UserHome()), roleOriginLines(tab.roles, r, h.UserHome())...)
			case r.Kind == workspace.RoleWorker:
				lines = slices.Insert(roleSummaryLines(tab.roles, r, h.UserHome()), 2, workerLines(helperAnswers(h), r)...)
			default:
				lines = roleSummaryLines(tab.roles, r, h.UserHome())
			}
			d.Lines = append(d.Lines, lines...)
			if tab.canTurn(r) {
				d.Lines = append(d.Lines, ui.PageLine{}, ui.PageLine{Text: turnHint, Style: ui.PageDim})
				d.Keys = append(slices.Clone(d.Keys), "t make it the Worker")
			}
			d.Prompt = tab.previews[r.File]
			if len(d.Prompt) == 0 {
				d.Prompt = []string{"(no prompt text yet)"}
			}
		}
	case sel.Problem != nil:
		d.Lines = []ui.PageLine{
			{Text: sel.Problem.File, Style: ui.PageHead},
			{Text: "can't be used", Style: ui.PageBad},
			{},
			{Text: sel.Problem.Reason},
		}
		if problem != "" {
			d.Lines = append(d.Lines, ui.PageLine{Text: problem, Style: ui.PageBad})
		}
		d.Prompt, d.PromptHint = nil, ""
		d.Keys = []string{"e edit the file", "n new", "d delete"}
	case sel.Agent != nil:
		d.Lines = agentSummaryLines(*sel.Agent, h.UserHome(), problem)
		d.Prompt, d.PromptHint = agentPromptLines(*sel.Agent), "e opens the file in your editor"
		d.Keys = []string{"e opens the file", "n new"}
	default:
		workerLines, workerKey := tab.noWorkerPane()
		d.Lines = workerLines
		if !sel.NoWorker {
			d.Lines = []ui.PageLine{
				{Text: "No identities", Style: ui.PageHead},
				{},
				{Text: "There are no identity files. n makes a new one; e opens the identities folder."},
			}
		}
		if problem != "" {
			if sel.NoWorker {
				d.Lines = d.Lines[:1]
			}
			d.Lines = append(d.Lines, ui.PageLine{Text: problem, Style: ui.PageBad})
		}
		d.Prompt, d.PromptHint = nil, ""
		d.Keys = []string{"n new", "e opens the identities folder"}
		if sel.NoWorker {
			d.Keys = slices.Insert(d.Keys, 0, workerKey)
		}
	}
	switch tab.mode {
	case RoleKind:
		d.Question = "New identity: 1 agent  2 background job  3 review  4 worker (Esc cancels)"
	case RoleName, RoleText:
		d.Input = tab.input.View()
	case RoleDelete:
		d.Question = "Delete the identity " + common.CleanLine(deleteName(sel), 30) + "? y/n (deletes " + common.CleanLine(sel.file(), 40) + ")"
	case RoleTurn:
		r, _ := tab.toTurn(sel)
		d.Lines, d.Prompt, d.PromptHint, d.Question = turnLines(r, height), nil, "", turnAsk
	default:
		// the list and the form draw their keys line
	}
	out := ui.RenderIdentityDetail(d, width, height)
	if tab.mode == RolePick && sel.Role != nil {
		out = ui.OverlayPickerMenu(out, s.pickMenu(*sel.Role), width, height)
	}
	return out
}

// deleteName is the name the delete question uses: the role's own name, or the
// file for one that can't be used.
func deleteName(sel RoleRow) string {
	if sel.Role != nil {
		return sel.Role.Name
	}
	return sel.file()
}

// kindWord is how the page names a role's kind.
func kindWord(k workspace.RoleKind) string {
	switch k {
	case workspace.RoleHeadless:
		return "background job"
	case workspace.RoleReview:
		return "review"
	case workspace.RoleWorker:
		return "worker"
	case workspace.RoleAgent:
		// "agent", below
	}
	return "agent"
}

// roleSummaryLines are the readable lines under a role's name: what it runs
// on, whether it asks first, its variants and prompt file. A field that is
// not set is left out.
func roleSummaryLines(roles []workspace.Role, r workspace.Role, userHome string) []ui.PageLine {
	what := common.BackendName(r.Backend) + " " + kindWord(r.Kind)
	if r.Model != "" {
		what += " · " + common.CleanLine(workspace.OneLevelModel(r.Backend, r.Model, r.Effort), 40)
	}
	if r.Effort != "" {
		what += " · " + common.CleanLine(r.Effort, 20) + " effort"
	}
	lines := []ui.PageLine{{}, {Text: what}}
	switch {
	case r.SkipPermissions && (r.Backend == "" || programs.ByID(r.Backend).Launch().SkipFlag != ""):
		lines = append(lines, ui.PageLine{Label: "Permissions:", Text: "✗ skips prompts", Style: ui.PageBad})
	case r.Kind == workspace.RoleAgent || r.Permission != "":
		lines = append(lines, ui.PageLine{Label: "Permissions:", Text: permissionWords(r)})
	}
	lines = append(lines, programLines(r)...)
	return append(lines, roleOriginLines(roles, r, userHome)...)
}

func roleOriginLines(roles []workspace.Role, r workspace.Role, userHome string) []ui.PageLine {
	var lines []ui.PageLine
	if parent := variantParentName(roles, r); parent != "" {
		lines = append(lines, ui.PageLine{Label: "Variant of:", Text: parent})
	}
	if kids := variantNames(roles, r); len(kids) > 0 {
		lines = append(lines, ui.PageLine{Label: "Variants:", Text: strings.Join(kids, ", ") + " (▸ ▾ on the list: Space folds them)"})
	}
	if r.PromptFile != "" {
		lines = append(lines, ui.PageLine{Label: "Prompt file:", Text: common.DisplayPath(r.PromptFile, userHome), Style: ui.PageDim})
	}
	return lines
}

// permissionWords says what a role's permission mode does, in plain words.
func permissionWords(r workspace.Role) string {
	switch {
	case r.SkipPermissions:
		k := programs.ByID(r.Backend)
		return k.OwnModeWords() + ". It can't start on " + k.Name + " until its skip_permissions line is taken out"
	case r.Permission == "":
		k := programs.ByID(r.Backend)
		if k.OwnModeExcept != "" {
			return k.OwnModeWords() + ". " + k.OwnModeExcept
		}
		return k.OwnModeWords()
	case r.Backend == "":
		return "on " + programs.ByID(programs.IDClaudeCode).Name + ": " + modeWords(r.Permission) + "; on another program: its own mode"
	case r.ModeElsewhere(r.Backend) != "":
		k := programs.ByID(r.Backend)
		if r.Kind == workspace.RoleAgent {
			return "It can't start on " + k.Name + " until its permission line is taken out"
		}
		words := r.ModeElsewhere(r.Backend)
		if k.OwnModeExcept != "" {
			words += ". " + strings.TrimSuffix(k.OwnModeExcept, ".")
		}
		return words
	}
	return modeWords(r.Permission)
}

func modeWords(mode string) string {
	switch mode {
	case "manual":
		return programs.AsksFirst
	case "acceptEdits":
		return "asks first, but edits files without asking"
	case "plan":
		return "plans first, changes nothing until you approve"
	case "auto":
		return "auto: decides by itself"
	case "dontAsk":
		return "doesn't ask: only what is already allowed"
	}
	return "mode " + common.CleanLine(mode, 20)
}

// roleFormLines are the form's rows while one is being changed: every field,
// with a marker on the row the cursor is on and what it accepts.
func (s *State) roleFormLines(h Host, r workspace.Role) []ui.PageLine {
	tab := &s.page.roles
	if tab.isTheWorker(r) {
		return s.workerFormLines(helperAnswers(h), r, h.UserHome())
	}
	var lines []ui.PageLine
	keys := workspace.FieldKeysOf(r.Kind)
	for i, key := range keys {
		value := orWord(roleFieldValue(r, key), "-")
		if key == "prompt_file" && r.PromptFile != "" {
			value = common.DisplayPath(r.PromptFile, h.UserHome())
		}
		value = common.CleanLine(value, 60)
		if r.Backend != "" && slices.Contains(r.NotUsed(r.Backend), key+" "+value) {
			value += " (not used on " + common.BackendName(r.Backend) + ")"
		}
		lines = append(lines, formLine(i == tab.formRow, key, value))
	}
	hint := roleHint(r, keys[common.ClampTo(tab.formRow, len(keys))])
	return append(lines, ui.PageLine{}, ui.PageLine{Label: "allowed:", Text: hint, Style: ui.PageDim})
}

const formCursor = "▸ "

func formLine(here bool, label, value string) ui.PageLine {
	if here {
		return ui.PageLine{Text: formCursor + label + ": " + value, Style: ui.PageText}
	}
	return ui.PageLine{Text: "  " + label + ": " + value, Style: ui.PageDim}
}

// agentSummaryLines are the readable lines for a Claude Code agent: what it
// runs on, where the file is, what it says it is for. The page only shows it.
func agentSummaryLines(a claudeagents.Agent, userHome, problem string) []ui.PageLine {
	lines := []ui.PageLine{{Text: a.Name, Style: ui.PageHead}}
	if problem == "" {
		problem = a.Problem
	}
	if problem != "" {
		lines = append(lines, ui.PageLine{Text: problem, Style: ui.PageBad})
	}
	where := common.DisplayPath(a.Path, userHome)
	if a.InRepo {
		where += " (in the repo)"
	}
	if a.Problem != "" {
		return append(lines, ui.PageLine{}, ui.PageLine{Label: "From:", Text: where, Style: ui.PageDim})
	}
	what := "Claude Code agent"
	if v, _ := a.Value("model"); v != "" {
		what += " · " + common.CleanLine(v, 40)
	}
	if v, _ := a.Value("effort"); v != "" {
		what += " · " + common.CleanLine(v, 20) + " effort"
	}
	lines = append(lines, ui.PageLine{}, ui.PageLine{Text: what})
	if v, _ := a.Value("description"); v != "" {
		lines = append(lines, ui.PageLine{Text: common.CleanLine(v, 300)})
	}
	if v, _ := a.Value("tools"); v != "" {
		lines = append(lines, ui.PageLine{Label: "Tools:", Text: common.CleanLine(v, 120)})
	}
	for _, fld := range a.Fields { // every other key the file has, as written
		if !slices.Contains(agentCoreKeys, fld.Key) || fld.Key == "isolation" {
			lines = append(lines, ui.PageLine{Label: common.CleanLine(fld.Key, 20) + ":", Text: common.CleanLine(fld.Value, 120)})
		}
	}
	return append(lines,
		ui.PageLine{Label: "From:", Text: where, Style: ui.PageDim},
		ui.PageLine{Text: "Read-only here. Changes to the file apply to every Claude Code session.", Style: ui.PageDim})
}

// agentPromptLines are the first lines of a Claude Code agent's instructions.
func agentPromptLines(a claudeagents.Agent) []string {
	if a.Problem != "" {
		return nil
	}
	var out []string
	for _, l := range a.Body {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, common.CleanLine(l, 400))
		}
		if len(out) == rolePreviewLines {
			break
		}
	}
	if len(out) == 0 {
		return []string{"(no instructions text)"}
	}
	return out
}

// roleFieldValue is a role's value for one header key as the form shows it
// ("" when the line is not set).
func roleFieldValue(r workspace.Role, key string) string {
	switch key {
	case "name":
		return r.Name
	case "kind":
		return string(r.Kind)
	case "backend":
		if r.Backend == "" && (r.Kind == workspace.RoleAgent || r.Kind == workspace.RoleWorker) {
			return anyProgramChoice
		}
		return r.Backend
	case workspace.WhenKey:
		return r.When
	case workspace.ReplacesKey:
		if r.TakesPlace() {
			return inPlaceYes
		}
		return inPlaceNo
	case "model":
		return r.Model
	case "effort":
		return r.Effort
	case "permission":
		return r.Permission
	case "skip_permissions":
		if r.SkipPermissions {
			return "true"
		}
		return "false"
	case "prompt_file":
		return r.PromptFile
	}
	return ""
}

// pickMenu is the open picker as the same pop-up the c picker's Model and
// Effort lines use (ui.PickerMenu), so the identity editor and the picker look
// alike and follow the theme together.
func (s *State) pickMenu(r workspace.Role) ui.PickerMenu {
	tab := &s.page.roles
	title := strings.ReplaceAll(fieldLabel(tab.editKey), "_", " ")
	r, field := fieldOf(r, tab.editKey)
	if t := []rune(title); len(t) > 0 {
		title = strings.ToUpper(string(t[:1])) + string(t[1:])
	}
	mn := ui.PickerMenu{Title: title, Cursor: tab.pickAt, Note: s.listsNote(r, field)}
	for _, c := range tab.choices {
		if m, ok := s.listedChoice(r, c); ok && field == "model" {
			mn.Choices = append(mn.Choices, ui.PickerChoice{Name: m.Name, Detail: m.Detail})
			continue
		}
		mn.Choices = append(mn.Choices, ui.PickerChoice{Name: c, Detail: pickDetail(field, c, r)})
	}
	return mn
}

// pickDetail is the short faint note beside a pop-up line, "" for none.
func pickDetail(key, choice string, r workspace.Role) string {
	switch {
	case choice == noneChoice && (key == "model" || key == "effort" || key == "permission"):
		return "the identity sets none"
	case choice == typeChoice && key == "model":
		return "a full model name"
	case key == "model" && choice == r.Model && !slices.Contains(knownModels(r.Backend), choice):
		return "typed earlier"
	}
	return ""
}

// promptPreviewLines are the first lines of a role's prompt: its body, or the
// start of its prompt_file. A variant (both) shows its own lines, since the
// shared file is the same for every variant and is named in the form.
func promptPreviewLines(r workspace.Role, userHome string) []string {
	text := r.Prompt
	if r.PromptFile != "" && r.Prompt == "" {
		text = common.ReadHead(common.ExpandHome(r.PromptFile, userHome), 8192)
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, common.CleanLine(line, 400))
		}
		if len(out) == rolePreviewLines {
			break
		}
	}
	return out
}

// ---- keys ----

// handleRolesKey handles a key in the Identities page's list. The bool is false
// for a key that is not one of the tab's.
func (s *State) handleRolesKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	tab := &s.page.roles
	tab.message = ""
	sel := s.SelectedRole()
	if tab.foldPrefix { // the second key of za, zo or zc
		tab.foldPrefix = false
		if k := msg.String(); k == "a" || k == "o" || k == "c" {
			s.foldRole(h, k)
		}
		return nil, true // anything else cancels, like vim
	}
	switch msg.String() {
	case "n":
		if sel.Agent != nil {
			h.Notice(agentNotice)
			break
		}
		tab.mode, tab.variantOf, tab.renameOf = RoleKind, "", ""
	case "v":
		s.beginVariant(h, sel)
	case "r":
		s.beginRename(h, sel)
	case " ":
		s.foldRole(h, "a")
	case "z":
		tab.foldPrefix = true
	case "e":
		return s.editSelectedRole(h), true
	case "enter":
		switch {
		case sel.Role != nil:
			tab.mode, tab.formRow = RoleForm, 0
		case sel.Agent != nil:
			h.Notice(agentNotice)
		case sel.NoWorker:
			if _, ok := tab.toTurn(sel); ok {
				tab.mode = RoleTurn
				break
			}
			s.makeWorker(h)
		default: // a bad file, or no row: the editor, as before
			return s.editSelectedRole(h), true
		}
	case "t":
		if _, ok := tab.toTurn(sel); !ok {
			return nil, false
		}
		tab.mode = RoleTurn
	case "d":
		switch {
		case sel.Agent != nil:
			h.Notice(agentNotice)
		case sel.file() == "":
			h.Notice("Nothing selected to delete")
		default:
			tab.mode = RoleDelete
		}
	default:
		return nil, false
	}
	return nil, true
}

// handleRoleModeKey handles a key while the tab asks a question, the name of
// a new role is being typed or the form is open.
func (s *State) handleRoleModeKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.roles
	switch tab.mode {
	case RoleKind:
		s.handleRoleKindKey(msg)
	case RoleName:
		return s.handleRoleNameKey(h, msg)
	case RoleDelete:
		s.handleRoleDeleteKey(h, msg)
	case RoleTurn:
		s.answerTurn(h, msg.String() == "y")
	case RoleForm:
		return s.handleFormKey(h, msg)
	case RolePick:
		s.handlePickKey(h, msg)
	case RoleText:
		return s.handleTextKey(h, msg)
	default:
		// the list mode has no prompt to handle
	}
	return nil
}

// newInput makes a one-line text box with a still cursor (the page does not
// forward the blink timer to it).
func newInput(prompt, placeholder string) textinput.Model {
	in := ui.NewInput()
	in.Prompt = prompt
	in.Placeholder = placeholder
	in.Focus()
	return in
}

// handleRoleKindKey picks the kind of a new role: 1, 2 or 3. The kind decides
// the template, so an agent role starts with the placeholder prompt that
// Arbor refuses to start until it is replaced.
func (s *State) handleRoleKindKey(msg tea.KeyMsg) {
	tab := &s.page.roles
	if msg.String() == "esc" {
		tab.mode = RoleList
		return
	}
	for i, kind := range workspace.RoleKinds {
		if msg.String() == fmt.Sprint(i+1) {
			tab.kind, tab.mode = kind, RoleName
			tab.input = newInput("Name: ", "for example: security reviewer")
		}
	}
}

// handleRoleNameKey handles keys while the new role's name is typed.
func (s *State) handleRoleNameKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.roles
	switch msg.String() {
	case "esc":
		tab.mode, tab.variantOf, tab.renameOf = RoleList, "", ""
		return nil
	case "enter":
		if tab.renameOf != "" {
			s.renameRole(h, strings.TrimSpace(tab.input.Value()))
			return nil
		}
		if tab.variantOf != "" {
			return s.createVariant(h, strings.TrimSpace(tab.input.Value()))
		}
		s.createRole(h, strings.TrimSpace(tab.input.Value()))
		return nil
	}
	var cmd tea.Cmd
	tab.input, cmd = tab.input.Update(msg)
	return cmd
}

// handleRoleDeleteKey answers the "delete? y/n" question. Only y deletes.
func (s *State) handleRoleDeleteKey(h Host, msg tea.KeyMsg) {
	tab := &s.page.roles
	tab.mode = RoleList
	if msg.String() != "y" {
		return
	}
	file := s.SelectedRole().file()
	if file == "" {
		return
	}
	// file came from reading the roles folder, so it is a plain file name.
	// DeleteRole also removes the copy of a body prompt, if one was made.
	if err := h.Workspace().DeleteRole(file); err != nil {
		tab.message = "Could not delete " + file + ": " + err.Error()
		return
	}
	s.reloadRoles(h, "")
	h.Notice("Deleted " + common.CleanLine(file, 30))
}

// handleFormKey moves through the form and starts editing a row.
func (s *State) handleFormKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.roles
	rows := len(s.formKeys())
	switch msg.String() {
	case "esc":
		tab.mode, tab.message = RoleList, ""
	case "j", "down":
		tab.formRow = min(tab.formRow+1, rows-1)
	case "k", "up":
		tab.formRow = max(tab.formRow-1, 0)
	case "enter", " ":
		return s.beginFieldEdit(h)
	case "e":
		return s.editSelectedRole(h)
	default:
		// other keys do nothing in the form
	}
	return nil
}

// beginFieldEdit opens the picker or the text box for the form's row.
func (s *State) beginFieldEdit(h Host) tea.Cmd {
	tab := &s.page.roles
	sel := s.SelectedRole()
	if sel.Role == nil {
		tab.mode = RoleList
		return nil
	}
	tab.message = ""
	keys := s.formKeys()
	tab.formRow = common.ClampTo(tab.formRow, len(keys))
	tab.editKey = keys[tab.formRow]
	r, field := fieldOf(*sel.Role, tab.editKey)
	tab.choices = s.fieldChoices(r, field)
	if tab.choices == nil {
		s.beginTextEdit(tab.editKey, roleFieldValue(r, field))
		return nil
	}
	now := orWord(roleFieldValue(r, field), noneChoice)
	tab.pickAt = max(0, slices.Index(tab.choices, now))
	tab.mode = RolePick
	if field == "model" || field == "effort" {
		return s.readRoleLists(h, r)
	}
	return nil
}

// beginTextEdit opens the text box for a key, starting from its value.
func (s *State) beginTextEdit(key, start string) {
	tab := &s.page.roles
	tab.editKey = key
	tab.input = newInput("> ", "")
	tab.input.Width = 40
	tab.input.SetValue(start)
	tab.input.CursorEnd()
	tab.mode = RoleText
}

// pickChoices are the fixed choices for a form row, or nil for a row that is
// free text.
func pickChoices(r workspace.Role, key string) []string {
	switch key {
	case "kind":
		var out []string
		for _, k := range workspace.RoleKinds {
			out = append(out, string(k))
		}
		return out
	case "backend":
		if r.Kind == workspace.RoleAgent || r.Kind == workspace.RoleWorker {
			return append(workspace.RoleBackends(), anyProgramChoice)
		}
		return workspace.RoleBackends()
	case "model":
		out := append([]string{noneChoice}, knownModels(r.Backend)...)
		if r.Model != "" && !slices.Contains(out, r.Model) {
			out = append(out, r.Model) // a model typed earlier stays a choice
		}
		return append(out, typeChoice)
	case "effort":
		if programs.ByID(r.Backend).IsCodex() {
			return append([]string{noneChoice}, EffortChoices[1:]...)
		}
		return append([]string{noneChoice}, effortChoices(r)...)
	case "permission":
		return append([]string{noneChoice}, workspace.RolePermissions()...)
	case "skip_permissions":
		return []string{"false", "true"}
	case workspace.ReplacesKey:
		return []string{inPlaceNo, inPlaceYes}
	}
	return nil
}

// handlePickKey moves in the picker and picks.
func (s *State) handlePickKey(h Host, msg tea.KeyMsg) {
	tab := &s.page.roles
	switch msg.String() {
	case "esc":
		tab.mode = RoleForm
	case "j", "down":
		tab.pickAt = min(tab.pickAt+1, len(tab.choices)-1)
	case "k", "up":
		tab.pickAt = max(tab.pickAt-1, 0)
	case "enter", " ":
		choice := tab.choices[common.ClampTo(tab.pickAt, len(tab.choices))]
		switch {
		case choice == typeChoice:
			start := ""
			if sel := s.SelectedRole(); sel.Role != nil {
				on, _ := fieldOf(*sel.Role, tab.editKey)
				start = on.Model
			}
			s.beginTextEdit(tab.editKey, start)
			return
		case choice == noneChoice, tab.editKey == "skip_permissions" && choice == "false":
			choice = "" // no line in the file
		case tab.editKey == "backend" && choice == anyProgramChoice:
			choice = workspace.BackendAny
		}
		s.saveRoleField(h, tab.editKey, choice)
		tab.mode = RoleForm
	default:
		// other keys do nothing in the picker
	}
}

// handleTextKey handles keys while a form value is typed: Esc cancels, Enter
// saves (the box stays open with the reason if the value is refused).
func (s *State) handleTextKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.roles
	switch msg.String() {
	case "esc":
		tab.mode, tab.message = RoleForm, ""
		return nil
	case "enter":
		if s.saveRoleField(h, tab.editKey, strings.TrimSpace(tab.input.Value())) {
			tab.mode = RoleForm
		}
		return nil
	}
	var cmd tea.Cmd
	tab.input, cmd = tab.input.Update(msg)
	return cmd
}

// saveRoleField writes one header field of the selected role. When the
// workspace refuses, the reason goes to the tab's message and nothing is
// written. It returns whether the change was saved.
func (s *State) saveRoleField(h Host, key, value string) bool {
	tab := &s.page.roles
	sel := s.SelectedRole()
	if sel.Role == nil {
		return false
	}
	was := *sel.Role
	file := was.File
	notice, err := h.Workspace().SetRoleField(file, key, fileValue(key, value))
	if err != nil {
		tab.message = "Not saved: " + err.Error()
		return false
	}
	tab.message = ""
	s.reloadRoles(h, file)
	switch {
	case notice != "":
		h.Notice(notice)
	case key == "name":
		h.Notice("Saved name. Agents that have this identity keep it; the c picker finds identities by name")
	default:
		h.Notice(s.savedWords(was, key, value))
	}
	return true
}

// ---- the editor ----

// editSelectedRole is e: open the selected role's prompt (its prompt_file if
// it has one and no text of its own, else the role file, which holds the body;
// a variant has both, and its own lines are the ones to edit), the Claude Code
// agent's own file, or the roles folder when there is no file under the cursor.
func (s *State) editSelectedRole(h Host) tea.Cmd {
	sel := s.SelectedRole()
	switch {
	case sel.Agent != nil:
		return s.openInEditor(h, sel.Agent.Path, sel.Agent.Path)
	case sel.Role != nil && sel.Role.PromptFile != "" && sel.Role.Prompt == "":
		return s.openInEditor(h, common.ExpandHome(sel.Role.PromptFile, h.UserHome()), sel.Role.File)
	}
	return s.openRoleInEditor(h, sel.file())
}

// openRoleInEditor hands the terminal to the editor on a role file, the way
// roles do. The folder is opened when file is "".
func (s *State) openRoleInEditor(h Host, file string) tea.Cmd {
	tab := &s.page.roles
	ws := h.Workspace()
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		tab.message = "Could not make the identities folder: " + err.Error()
		return nil
	}
	return s.openInEditor(h, ws.RolePath(file), file) // RolePath("") is the folder itself
}

// openInEditor hands the terminal to the editor on a path. reload is the row
// to look at again afterwards.
func (s *State) openInEditor(h Host, path, reload string) tea.Cmd {
	cmd := common.EditorCommand(s.Settings.Editor, path)
	s.page.roles.lastEdit, s.page.roles.workerBefore = cmd, s.workerText(h)
	return ui.ExecProcess(cmd, func(err error) tea.Msg { return RoleEditedMsg{File: reload, Err: err} })
}

// HandleRoleEdited reloads the roles after the editor closes.
func (s *State) HandleRoleEdited(h Host, msg RoleEditedMsg) {
	tab := &s.page.roles
	was, _ := tab.worker()
	s.refreshRules()
	s.reloadRoles(h, msg.File)
	if msg.Err == nil && s.workerText(h) != tab.workerBefore && tab.tellRunning(was) {
		h.Notice("The Worker is changed. " + runningNotice)
	}
	if msg.Err != nil {
		s.page.roles.message = "The editor stopped with an error: " + msg.Err.Error()
		if s.page.tab != TabRoles {
			h.Notice(s.page.roles.message)
		}
	}
}

// beginVariant is v: ask for the name of a variant of the selected role. Only a
// role that loaded can be a base; every other row says so.
func (s *State) beginVariant(h Host, sel RoleRow) {
	tab := &s.page.roles
	switch {
	case sel.Role == nil:
		h.Notice("v makes a variant of an Arbor identity: select one first")
		return
	}
	tab.variantOf = sel.Role.File
	tab.mode = RoleName
	tab.input = newInput("Variant name: ", "for example: research lead")
}

// createVariant makes roles/<slug>.md as a variant of tab.variantOf and opens
// it in the editor, so the placeholder line is the first thing to replace. A
// taken name (or a taken file name) is refused and the box stays open with the
// reason.
func (s *State) createVariant(h Host, name string) tea.Cmd {
	tab := &s.page.roles
	name = common.CleanLine(name, 60)
	slug := common.Slugify(name, 40)
	if name == "" || slug == "" {
		tab.message = "Type a name with some letters or digits in it"
		return nil
	}
	ws := h.Workspace()
	file := slug + ".md"
	if err := ws.CreateRoleVariant(tab.variantOf, file, name); err != nil {
		tab.message = notMade(err, file, name)
		return nil
	}
	tab.mode, tab.variantOf = RoleList, ""
	s.reloadRoles(h, file)
	// A variant of a role with a prompt_file starts with a placeholder line; a
	// variant of a body-only role starts with a copy of the body.
	todo := "Replace the placeholder line"
	if sel := s.SelectedRole(); sel.Role != nil && sel.Role.Prompt != "" && !sel.Role.PlaceholderLeft() {
		todo = "Edit the copied instructions"
	}
	off := ""
	if sel := s.SelectedRole(); sel.Role != nil && sel.Role.IsOff() {
		off = copyOffNotice
	}
	h.Notice("Made the variant " + common.CleanLine(name, 30) + "." + off + " " + todo + ", save, and close the editor")
	return s.editSelectedRole(h)
}

// createRole makes roles/<slug>.md from the template and opens its form. It
// never replaces an existing file. The template depends on the kind chosen
// first (an agent role carries the placeholder prompt).
func (s *State) createRole(h Host, name string) {
	tab := &s.page.roles
	name = common.CleanLine(name, 60)
	slug := common.Slugify(name, 40)
	if name == "" || slug == "" {
		tab.message = "Type a name with some letters or digits in it"
		return
	}
	ws := h.Workspace()
	file := slug + ".md"
	// The same call the c picker's "New agent..." makes (workspace.CreateRole).
	if err := ws.CreateRole(file, name, tab.kind); err != nil {
		tab.message = notMade(err, file, name)
		return
	}
	tab.mode, tab.formRow = RoleForm, 0
	s.reloadRoles(h, file)
}

// foldRole is Space, za, zo and zc (op is "a", "o" or "c"): show or hide the
// variants of the role under the cursor. On a variant the parent's fold is
// the one that changes, and a closed parent takes the cursor with it.
func (s *State) foldRole(h Host, op string) {
	tab := &s.page.roles
	entries := tab.entries()
	at := common.ClampTo(s.page.cursors[TabRoles], len(entries))
	e := entries[at]
	target := -1
	switch {
	case e.kind != entryRole:
	case e.hasKids:
		target = e.idx
	case e.parent >= 0:
		target = e.parent
	}
	if target < 0 {
		h.Notice("Space folds an identity that has variants; this row has nothing to fold")
		return
	}
	file := tab.roles[target].File
	if tab.open == nil {
		tab.open = map[string]bool{}
	}
	switch op {
	case "o":
		tab.open[file] = true
	case "c":
		tab.open[file] = false
	default:
		tab.open[file] = !tab.open[file]
	}
	if !tab.open[file] { // the cursor row may be gone: go to the parent
		for i, en := range tab.entries() {
			if en.kind == entryRole && en.idx == target {
				s.page.cursors[TabRoles] = i
			}
		}
	}
}

// FoldRole is za, zo and zc (op "a", "o" or "c") coming from the shell's vim
// motions: with vim mode on the shell reads z itself, so the tab's own z
// prefix never sees it. It folds the role under the cursor like Space does,
// and does nothing off the Identities list.
func (s *State) FoldRole(h Host, op string) {
	if s.page.tab != TabRoles || s.page.roles.mode != RoleList {
		return
	}
	s.page.roles.message = ""
	s.foldRole(h, op)
}

// beginRename is r: ask for a new name for the selected role, starting from
// its current one.
func (s *State) beginRename(h Host, sel RoleRow) {
	tab := &s.page.roles
	switch {
	case sel.Role == nil:
		h.Notice("r renames an Arbor identity: select one first")
		return
	}
	tab.renameOf, tab.variantOf = sel.Role.File, ""
	tab.mode = RoleName
	tab.input = newInput("New name: ", "")
	tab.input.SetValue(sel.Role.Name)
	tab.input.CursorEnd()
}

// renameRole finishes r: the role file moves to its new name, and the variants
// that named the role follow. A taken or empty name is refused and
// the box stays open with the reason.
func (s *State) renameRole(h Host, name string) {
	tab := &s.page.roles
	name = common.CleanLine(name, 60)
	slug := common.Slugify(name, 40)
	if name == "" || slug == "" {
		tab.message = "Type a name with some letters or digits in it"
		return
	}
	ws := h.Workspace()
	old := tab.renameOf
	file := slug + ".md"
	if slices.ContainsFunc(tab.roles, func(r workspace.Role) bool { return r.File == old && r.IsTheWorker() }) {
		file = old
	}
	err := ws.RenameRole(old, file, name)
	switch {
	case errors.Is(err, workspace.ErrRoleExists):
		tab.message = file + " already exists. Pick another name"
		return
	case errors.Is(err, workspace.ErrRoleNameTaken):
		tab.message = nameTaken(err, name)
		return
	case err != nil:
		tab.message = "Could not rename: " + err.Error()
		return
	}
	tab.mode, tab.renameOf = RoleList, ""
	s.reloadRoles(h, file)
	h.Notice("Renamed to " + common.CleanLine(name, 30) + "; agents that have this identity keep it")
}

func nameTaken(err error, name string) string {
	why, or := nameWhy(err, name)
	return why + ". Pick another name" + or
}

const giveAnother = ":close it, then i"

func nameWhy(err error, name string) (why, or string) {
	upper := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	var former workspace.FormerNameError
	if errors.As(err, &former) {
		if former.Agent != "" {
			return upper(former.Why()), ", or give that agent another identity (" + giveAnother + ")"
		}
		return "The identity " + common.CleanLine(former.Now, 30) + " was called " + common.CleanLine(name, 30) + " before, and agents may still have that name", ""
	}
	var has workspace.RoleNameError
	if errors.As(err, &has) {
		if !strings.EqualFold(has.Name, has.By) {
			return upper(has.Why()), ""
		}
		return "An identity is already called " + common.CleanLine(name, 30) + " (" + has.File + ")", ""
	}
	return "An identity is already called " + common.CleanLine(name, 30), ""
}

// variantParentName is the name of the role r is a variant of, "(missing)"
// after a variant_of that names no role, or "" for a role that is not a
// variant.
func variantParentName(roles []workspace.Role, r workspace.Role) string {
	for _, slot := range workspace.ArrangeRoles(roles) {
		if roles[slot.Index].File != r.File {
			continue
		}
		switch {
		case slot.Parent >= 0:
			return common.CleanLine(roles[slot.Parent].Name, 30)
		case r.VariantOf != "":
			return common.CleanLine(r.VariantOf, 30) + " (missing)"
		}
	}
	return ""
}

// variantNames are the names of the variants made directly from r.
func variantNames(roles []workspace.Role, r workspace.Role) []string {
	var out []string
	for _, slot := range workspace.ArrangeRoles(roles) {
		if slot.Parent >= 0 && roles[slot.Parent].File == r.File {
			out = append(out, common.CleanLine(roles[slot.Index].Name, 30))
		}
	}
	return out
}
