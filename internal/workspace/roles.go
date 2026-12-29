package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is roles. The idea in plain words: a role is a job (lead an
// agent, do a small task, review a diff) written down in a small file: which
// backend does it, which model, and the system prompt. A role is a file you can
// write yourself, the way a skill is.
//
// Roles live in <home>/roles/<slug>.md and use a --- header format. Good roles
// come back together with a list of the files that could not be used, and why.

// examplesFile is the file in the roles folder that remembers which built-in
// roles were already offered.
const examplesFile = ".examples"

// RoleKind says what job a role does.
type RoleKind string

// The role kinds.
const (
	// RoleAgent is a long-lived agent in its own tmux session.
	RoleAgent RoleKind = "agent"
	// RoleHeadless is a one-shot or resumable turn with no terminal.
	RoleHeadless RoleKind = "headless"
	// RoleReview reviews a diff.
	RoleReview RoleKind = "review"
)

// RoleKinds lists the kinds in the order a menu shows them.
var RoleKinds = []RoleKind{RoleAgent, RoleHeadless, RoleReview, RoleWorker}

const (
	BackendAny         = "any"
	BackendClaudeCode  = "claudecode"
	BackendCodex       = "codex"
	BackendGrok        = programs.IDGrok
	BackendAntigravity = programs.IDAntigravity
	BackendMuse        = programs.IDMuse
	BackendOpenCode    = programs.IDOpenCode
)

// Backends lists every known backend, in the order the Settings page shows them.
var Backends = []string{BackendClaudeCode, BackendCodex}

func RoleBackends() []string {
	return append(slices.Clone(Backends), BackendOpenCode, BackendGrok, BackendAntigravity, BackendMuse)
}

// Capabilities says what a backend can do: run a long-lived agent from an
// identity, run headless turns, review a diff. The programs table
// (internal/programs) is the one place that knows; an unknown backend can do
// nothing.
func Capabilities(backend string) (agent, headless, review bool) {
	k := programs.ByID(backend)
	return k.Allows(programs.StartIdentity), k.Allows(programs.Headless), k.Allows(programs.ReviewManual)
}

// CanDo reports whether the backend can do jobs of this kind.
func CanDo(backend string, kind RoleKind) bool {
	agent, headless, review := Capabilities(backend)
	switch kind {
	case RoleAgent, RoleWorker:
		return agent
	case RoleHeadless:
		return headless
	case RoleReview:
		return review
	}
	return false
}

// roleKeys are the only keys a role header may use (lowercase).
// roleKeys are the settings the Identities form edits. variant_of is also a
// valid header line (see roleHeaderKeys) but is not edited there: Arbor writes it
// when a variant is made.
var roleKeys = []string{"name", "kind", "backend", "model", "effort", "permission", "skip_permissions", "prompt_file"}

// VariantOfKey is the header line that says which role a variant was made from.
const VariantOfKey = "variant_of"

// ExtraFlagsKey is the header line with an identity's default extra flags
// for claude (environment words first, as on the picker's Command line). It
// only fills the c picker's Command line, where the owner can change it for
// each start and where it is checked like typed flags; it is written in the
// file by hand, not on the Identities form.
const ExtraFlagsKey = "extra_flags"

// roleHeaderKeys are the keys a role file's header may use: the form's keys,
// variant_of, extra_flags, when and replaces.
var roleHeaderKeys = append(slices.Clone(roleKeys), VariantOfKey, ExtraFlagsKey, WhenKey, ReplacesKey)

// Role is a job loaded from roles/*.md.
type Role struct {
	File            string // file name, such as "lead.md"
	Name            string
	Kind            RoleKind
	Backend         string
	Model           string // optional
	Effort          string // optional
	Permission      string // optional, Claude Code's modes except bypassPermissions
	SkipPermissions bool   // agent kind only
	// PromptFile is the system prompt file as written, except that a relative
	// name is made absolute against the roles folder. A leading ~ is expanded
	// by the app. Empty when the prompt is the body.
	PromptFile string
	// VariantOf is the name of the role this one was made from (the
	// variant_of header line), or "". It only says where the role is listed:
	// a name no role has is not an error, the role is listed on its own.
	VariantOf string
	Formerly  []string
	notFor    []string
	// ExtraFlags are the identity's default extra flags (the extra_flags
	// header line), as written: the c picker's Command line starts from them.
	// Only for a Claude Code agent.
	ExtraFlags string
	When       string
	Replaces   string
	Models     map[string]string
	Efforts    map[string]string
	// Prompt is the body of the file: the system prompt when there is no
	// prompt_file, or the role's own lines added after the prompt_file's text
	// when there are both (a variant, see CombinePrompt).
	Prompt string
}

// RoleProblem says why one role file could not be loaded.
type RoleProblem struct {
	File   string
	Reason string
}

// RolesDir is the folder the role files live in.
func (w *Workspace) RolesDir() string { return filepath.Join(w.home, "roles") }

// RolePath is the full path of a role file, for opening in an editor.
func (w *Workspace) RolePath(file string) string { return filepath.Join(w.RolesDir(), file) }

// LoadRoles reads every roles/*.md file, in file name order. Files that can't
// be used are listed as problems and the rest still load.
func (w *Workspace) LoadRoles() ([]Role, []RoleProblem, error) {
	entries, err := os.ReadDir(w.RolesDir()) // already sorted by name
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read identities folder: %w", err)
	}
	var roles []Role
	var problems []RoleProblem
	owner := map[string]string{} // lowercase role name -> the file that has it
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if w.isOldQueueWorkerFile(e.Name()) {
			continue
		}
		role, err := w.loadRole(e.Name())
		if err == nil {
			if first, taken := owner[strings.ToLower(role.Name)]; taken {
				err = fmt.Errorf("the name %q is already used by %s", role.Name, first)
			}
		}
		if err != nil {
			problems = append(problems, RoleProblem{e.Name(), err.Error()})
			continue
		}
		owner[strings.ToLower(role.Name)] = e.Name()
		roles = append(roles, role)
	}
	w.withFormerNames(roles)
	return roles, problems, nil
}

// oldQueueWorkerFile is the text of roles/queue-worker.md exactly as the last
// Arbor that had the queue wrote it.
const oldQueueWorkerFile = "---\nname: Queue worker\nkind: agent\nbackend: claudecode\nmodel: sonnet\neffort: medium\npermission: auto\n---\n" +
	"You work on one task from Arbor's queue, alone and unattended. Keep to the task and to your worktree, run the project's checks, and commit your work. Never push, open pull requests or merge: Arbor does that.\n"

// isOldQueueWorkerFile reports whether this role file is the Queue worker that
// an older Arbor wrote and the owner never touched (line endings and trailing
// space aside). The queue is gone, so that file is no identity: it is left
// where it is but is not listed anywhere. An edited one is the owner's.
func (w *Workspace) isOldQueueWorkerFile(file string) bool {
	if file != "queue-worker.md" {
		return false
	}
	data, err := os.ReadFile(w.RolePath(file))
	if err != nil {
		return false
	}
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return norm(string(data)) == norm(oldQueueWorkerFile)
}

// FindRole returns the loaded role with this name, ignoring case, else the
// one that had it before it was renamed.
func FindRole(roles []Role, name string) (Role, bool) {
	for _, r := range roles {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	// An older Arbor showed the Worker as "Crew worker"; either name finds the
	// role called "worker", so files written with the old name keep working.
	if strings.EqualFold(name, "crew worker") {
		for _, r := range roles {
			if strings.EqualFold(r.Name, "worker") {
				return r, true
			}
		}
		if r, ok := formerRole(roles, name); ok {
			return r, true
		}
		name = "worker"
	}
	return formerRole(roles, name)
}

// loadRole reads and checks one role file.
func (w *Workspace) loadRole(file string) (Role, error) {
	data, err := os.ReadFile(w.RolePath(file))
	if err != nil {
		return Role{}, errors.New("could not read the file: " + err.Error())
	}
	role, err := parseRole(file, string(data))
	if err != nil {
		return Role{}, err
	}
	role = role.withOwnLines()
	return role, w.resolveRolePrompt(&role)
}

// resolveRolePrompt makes a relative prompt_file absolute, against the roles
// folder, and refuses it when the file is not there. A path starting with ~ or / is left alone: the app expands ~ and
// checks the file when the role is started, so a prompt file that lives
// elsewhere and is missing today does not hide the whole role.
func (w *Workspace) resolveRolePrompt(r *Role) error {
	if r.PromptFile == "" || r.PromptFile == "~" || strings.HasPrefix(r.PromptFile, "~/") || filepath.IsAbs(r.PromptFile) {
		return nil
	}
	path := filepath.Join(w.RolesDir(), r.PromptFile)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return fmt.Errorf("prompt_file %s was not found next to the identities (looked for %s)", r.PromptFile, path)
	}
	r.PromptFile = path
	return nil
}

// RolePromptPath is the file to pass to an agent as its system prompt: the
// role's prompt_file, or, for a role whose prompt is its body, a copy of the
// body written to roles/.prompts/<file> (a file the agent can be pointed at;
// the role file itself holds the header too). It is "" for a role with no
// prompt at all. The copy is only written when write is true (a dry run just
// says where it would go).
//
// A role with both a prompt_file and a body is a variant. Its prompt is made
// by RoleVariantPromptPath, which needs the prompt_file's real path; here such
// a role gets its prompt_file alone.
func (w *Workspace) RolePromptPath(r Role, write bool) (string, error) {
	if r.PromptFile != "" {
		return r.PromptFile, nil
	}
	if r.Prompt == "" {
		return "", nil
	}
	path := w.RolePromptCopy(r.File)
	if !write {
		return path, nil
	}
	return path, w.writePromptCopy(path, r.Prompt+"\n")
}

// RoleVariantPromptPath is RolePromptPath for a role that has both a
// prompt_file and text after its header. The agent can be given only one
// file, so Arbor builds one: the prompt_file's contents, a blank line, then the
// role's own text, written to the same roles/.prompts/<file> copy. basePath is
// the prompt_file with ~ already expanded (the app knows the home folder). The
// file is rebuilt each time it is asked for with write true, so an edit to the
// base file shows up the next time the role starts. With write false (a dry
// run) it only says where the file would go.
func (w *Workspace) RoleVariantPromptPath(r Role, basePath string, write bool) (string, error) {
	path := w.RolePromptCopy(r.File)
	if !write {
		return path, nil
	}
	base, err := os.ReadFile(basePath)
	if err != nil {
		return "", fmt.Errorf("read the prompt file %s: %w", basePath, err)
	}
	return path, w.writePromptCopy(path, CombinePrompt(string(base), r.Prompt))
}

// CombinePrompt joins a base prompt and a variant's own lines: the base, one
// blank line, then the extra text, ending in a newline. An empty part is left
// out, so there is never a stray blank line at either end.
func CombinePrompt(base, extra string) string {
	base = strings.TrimRight(strings.ReplaceAll(base, "\r\n", "\n"), " \t\n")
	extra = strings.TrimSpace(strings.ReplaceAll(extra, "\r\n", "\n"))
	switch {
	case base == "":
		return extra + "\n"
	case extra == "":
		return base + "\n"
	}
	return base + "\n\n" + extra + "\n"
}

// writePromptCopy writes a generated prompt file into roles/.prompts. Arbor
// writes only inside its home, so a roles folder or .prompts folder that is a
// link to somewhere else is refused before anything is written.
func (w *Workspace) writePromptCopy(path, text string) error {
	if err := w.checkDirInsideHome(w.RolesDir()); err != nil {
		return err
	}
	if err := w.checkDirInsideHome(filepath.Dir(path)); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(text))
}

// RolePromptCopy is where the copy of a role's body prompt lives.
func (w *Workspace) RolePromptCopy(file string) string {
	return filepath.Join(w.RolesDir(), ".prompts", file)
}

// DeleteRole removes a role file and the copy of its prompt, if any.
func (w *Workspace) DeleteRole(file string) error {
	// A role that is a link to a file outside Arbor's home is refused, like an
	// edit. (A dangling link can't be followed; removing the link itself is
	// inside the home, so that is allowed.)
	if _, statErr := os.Stat(w.RolePath(file)); statErr == nil {
		if _, err := w.insideHome(file); err != nil {
			return err
		}
	}
	name := strings.TrimSuffix(file, ".md")
	if role, err := w.loadRole(file); err == nil {
		name = role.Name
	}
	undo := func() {}
	if _, err := os.Lstat(w.RolePath(file)); err == nil {
		if undo, err = w.noteDeleted(name); err != nil {
			return err
		}
	}
	if err := os.Remove(w.RolePath(file)); err != nil {
		undo()
		return err
	}
	_ = os.Remove(w.RolePromptCopy(file)) // usually there is no copy
	return nil
}

// parseRole turns one file's text into a Role. The error text is written for
// the user to read.
func parseRole(file, text string) (Role, error) {
	headerLines, bodyLines, err := splitHeader(text)
	if err != nil {
		return Role{}, err
	}
	r := Role{
		File:   file,
		Name:   strings.TrimSuffix(file, ".md"),
		Prompt: strings.TrimSpace(strings.Join(bodyLines, "\n")),
	}
	seen := map[string]bool{}
	for _, line := range headerLines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return Role{}, fmt.Errorf("header line %q is not key: value", line)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if field, program, ok := programKey(key); ok {
			if seen[key] {
				return Role{}, fmt.Errorf("header key %q appears more than once", key)
			}
			seen[key] = true
			if err := r.setProgramField(field, program, value); err != nil {
				return Role{}, err
			}
			continue
		}
		if !slices.Contains(roleHeaderKeys, key) {
			return Role{}, fmt.Errorf("unknown header key %q (keys are lowercase: %s)", key, strings.Join(roleHeaderKeys, ", "))
		}
		if seen[key] {
			return Role{}, fmt.Errorf("header key %q appears more than once", key)
		}
		seen[key] = true
		if err := r.setField(key, value); err != nil {
			return Role{}, err
		}
	}
	return r.withOnePermission(), r.validate(seen)
}

// setField stores one header value on the role. The key is already checked.
func (r *Role) setField(key, value string) error {
	switch key {
	case "name":
		if value != "" {
			r.Name = value
		}
	case "kind":
		r.Kind = RoleKind(value)
	case "backend":
		r.Backend = value
		if value == BackendAny {
			r.Backend = ""
		}
	case "model":
		r.Model = value
	case "effort":
		r.Effort = value
	case "permission":
		r.Permission = value
	case "prompt_file":
		r.PromptFile = value
	case VariantOfKey:
		r.VariantOf = value
	case ExtraFlagsKey:
		r.ExtraFlags = value
	case WhenKey:
		r.When = value
	case ReplacesKey:
		r.Replaces = value
	case "skip_permissions":
		return parseBool(key, value, &r.SkipPermissions)
	}
	return nil
}

var ErrAnyProgramModel = errors.New("an identity with backend any names its model and effort for each program (model.codex: ..., effort.codex: ...), not on a model or effort line")

// validate checks the combination of fields. seen holds the header keys that
// were present.
func (r Role) validate(seen map[string]bool) error {
	switch r.Kind {
	case RoleAgent, RoleHeadless, RoleReview, RoleWorker:
	case "":
		return errors.New("kind is required (agent, headless, review or worker)")
	default:
		return fmt.Errorf("kind %q is not agent, headless or review, nor worker", r.Kind)
	}
	if err := r.checkWorker(seen); err != nil {
		return err
	}
	switch {
	case r.Backend == "" && !r.Kind.startsAgents():
		return fmt.Errorf("backend is required (%s); only an agent identity may name any, or a worker", strings.Join(RoleBackends(), ", "))
	case r.Backend == "" && (seen["model"] || seen["effort"]):
		return ErrAnyProgramModel
	case r.Backend == "":
	case !slices.Contains(RoleBackends(), r.Backend):
		return fmt.Errorf("backend %q is not one of %s", r.Backend, strings.Join(RoleBackends(), ", "))
	case r.Kind != RoleAgent && !slices.Contains(Backends, r.Backend) && !CanDo(r.Backend, r.Kind):
		return fmt.Errorf("backend %s only runs agents (kind: agent)", r.Backend)
	}
	if seen["permission"] {
		if err := checkPermission(r.Permission); err != nil {
			return err
		}
	}
	if seen["skip_permissions"] && r.Kind != RoleAgent {
		return errors.New("skip_permissions only applies to kind: agent")
	}
	if seen["prompt_file"] && r.PromptFile == "" {
		return errors.New("prompt_file is empty (leave the line out for no prompt file)")
	}
	switch {
	case !seen[ExtraFlagsKey]:
	case r.ExtraFlags == "":
		return errors.New("extra_flags is empty (leave the line out for none)")
	case r.Kind != RoleAgent || r.Backend != BackendClaudeCode && r.Backend != "":
		return errors.New("extra_flags only applies to kind: agent with backend: claudecode or any")
	}
	if (len(r.Models) > 0 || len(r.Efforts) > 0) && r.Kind == RoleReview {
		return errors.New("model.PROGRAM and effort.PROGRAM lines are for identities an agent starts as, not review")
	}
	return nil
}

func programKey(key string) (field, program string, ok bool) {
	field, program, ok = strings.Cut(key, ".")
	if !ok || field != "model" && field != "effort" {
		return "", "", false
	}
	return field, program, true
}

func (r *Role) setProgramField(field, program, value string) error {
	if !slices.Contains(RoleBackends(), program) {
		return fmt.Errorf("header key %s.%s names no program (programs are %s)", field, program, strings.Join(RoleBackends(), ", "))
	}
	if value == "" {
		return fmt.Errorf("%s.%s is empty (leave the line out for the program's own)", field, program)
	}
	if field == "model" {
		if why := CheckProgramModel(program, value); why != "" {
			return fmt.Errorf("model.%s: %s", program, why)
		}
		r.Models = withProgramValue(r.Models, program, value)
		return nil
	}
	if why := CheckProgramEffort(program, value); why != "" {
		return fmt.Errorf("effort.%s: %s", program, why)
	}
	r.Efforts = withProgramValue(r.Efforts, program, value)
	return nil
}

func withProgramValue(m map[string]string, program, value string) map[string]string {
	if m == nil {
		m = map[string]string{}
	}
	m[program] = value
	return m
}

func CheckProgramModel(program, model string) string {
	k := programs.ByID(program)
	switch {
	case !k.Known():
		return "no program is called " + program
	case k.Limited():
		return typedModelProblem(k, model)
	case k.IsOpenCode() && strings.Contains(model, "#"):
		return "a #variant can't be set for an OpenCode agent yet: give the model alone"
	case k.IsOpenCode():
		return k.CheckModel(model)
	case otherFamily(k, model) != "":
		return otherFamily(k, model)
	case len(model) > programs.MaxModelName:
		return fmt.Sprintf("not a model name: at most %d characters", programs.MaxModelName)
	case !keys.ValidAgentModelName(model):
		return "not a model name: use letters, digits and . - _ : @ only, no spaces"
	}
	return ""
}

func typedModelProblem(k programs.Kind, model string) string {
	cat, _ := k.ModelCatalog()
	switch {
	case k.Launch().ModelFlag == "":
		return "Arbor knows no model flag for " + k.Name
	case len(model) > programs.MaxModelName:
		return fmt.Sprintf("not a model name: at most %d characters", programs.MaxModelName)
	case keys.ValidAgentModelName(model), cat.Slashes && programs.ValidListedName(model):
		return ""
	case cat.Slashes:
		return "not a model name: use letters, digits and . - _ : @ / only, no spaces"
	}
	return "not a model name: use letters, digits and . - _ : @ only, no spaces"
}

func otherFamily(k programs.Kind, model string) string {
	owner, ok := programs.ModelOwner(model)
	if !ok || owner.ID == k.ID {
		return ""
	}
	return model + " is " + strings.ToLower(owner.Article()) + " " + owner.Name + " model, not one " + k.Name + " starts on"
}

func CheckProgramEffort(program, effort string) string {
	k := programs.ByID(program)
	levels := EffortLevels(program)
	switch {
	case !k.Known():
		return "no program is called " + program
	case k.Launch().EffortFlag == "" || k.IsOpenCode():
		return "effort doesn't apply to " + k.Name
	case len(levels) == 0:
		return k.Name + " has an effort flag, but its docs list no levels"
	case !slices.Contains(levels, effort):
		return effort + " is not one of " + k.Name + "'s levels (" + strings.Join(levels, ", ") + ")"
	}
	return ""
}

func EffortLevels(program string) []string {
	l := programs.ByID(program).Launch()
	if l.ListedEfforts {
		return l.HelpEfforts
	}
	return l.Efforts
}

func (r Role) ProgramOr(fallback string) string {
	if r.Backend == "" {
		return fallback
	}
	return r.Backend
}

func (r Role) On(program string) Role {
	out := r
	out.Backend = program
	if program != r.Backend {
		if r.Backend != "" {
			out.Model, out.Effort = "", ""
		}
		if program != BackendClaudeCode {
			out.Permission, out.ExtraFlags = "", ""
		}
		if program == BackendOpenCode {
			out.SkipPermissions = false
		}
	}
	if v, ok := r.Models[program]; ok {
		out.Model = v
	}
	if v, ok := r.Efforts[program]; ok {
		out.Effort = v
	}
	return out
}

func (r Role) withOwnLines() Role {
	if !r.Kind.startsAgents() || r.Backend == "" {
		return r
	}
	out := r.On(r.Backend)
	out.Models, out.Efforts = maps.Clone(r.Models), maps.Clone(r.Efforts)
	delete(out.Models, r.Backend)
	delete(out.Efforts, r.Backend)
	return out
}

func (r Role) CanDoKind() bool {
	if r.Backend == "" {
		return r.Kind.startsAgents()
	}
	return CanDo(r.Backend, r.Kind)
}

// exampleRoles are the built-in roles, written once each. Lead and Worker
// are the starter identities a new Arbor home gets: written for anyone (no
// person's names, paths or services). The Lead role's prompt is its body,
// or the owner's lead prompt file when one is there (see WriteRoleExamples).
var exampleRoles = map[string]string{
	"lead.md": `---
name: Lead
kind: agent
backend: claudecode
---
` + StarterLeadPrompt,
	"worker.md": `---
name: Worker
kind: worker
when: any task worth handing over: a search, research, an edit, a test run or a longer piece of work
replaces: off
backend: claudecode
model: sonnet
---
` + StarterWorkerPrompt,
	"reviewer.md": `---
name: Reviewer
kind: review
backend: codex
---
You are a careful code reviewer. Look for bugs, missing tests and risky changes. Say what is wrong and where, and leave out style nitpicks.
`,
	"fold.md": `---
name: Fold
kind: headless
backend: claudecode
model: haiku
---
Summarize the conversation you are given in a few plain sentences: what was decided and what is still open.
`,
}

// StarterLeadPrompt is the starter Lead's prompt: what a project's lead does,
// in plain words, for anyone's project.
const StarterLeadPrompt = `You are the lead of this project. The owner talks mainly to you, and you keep the work moving.

- Keep the project's brief up to date: the goal, what is decided, what is in flight and the open questions. Arbor tells you where the brief and the team file are.
- Split the work into small tasks, each with the files it may touch and a check that proves it is done. Hand a task to a worker or a specialist instead of doing everything yourself, and check what comes back before you call it done.
- Before you hand a pull request to the owner, run arbor check N (N is its number) in the repository: an AI that is not Claude reviews it and posts its findings on the pull request. Fix what is real. If it says the checker is off or missing, go on without it.
- Ask the owner for decisions, access and money only. Say plainly what you need and why, and offer a recommendation.
- Keep your messages short and in plain words. Lead with what happened and what it means.
- Never push to or merge into the main branch, and never delete anyone's work, without the owner's OK.
`

// StarterWorkerPrompt is the starter Worker's prompt.
const StarterWorkerPrompt = `You are a worker. Do exactly the task you are given and keep to the files it names.

- Run the check the task names; it passing is what done means.
- If something you need is missing or the task is unclear, stop and say what you need instead of guessing or working around it.
- Never push to or merge into the main branch.
- Finish with a short report: what you changed, the check's result, and anything the lead should look at.
`

// StarterLeadPromptFile is the lead prompt file the Lead role names when it
// is first written: the "Lead prompt" setting (with ~ expanded against
// userHome to look) when that file is there, else "" for a Lead whose prompt
// is its body, StarterLeadPrompt (a new user has no lead prompt file).
func StarterLeadPromptFile(setting, userHome string) string {
	if setting == "" {
		return ""
	}
	path := setting
	if setting == "~" || strings.HasPrefix(setting, "~/") {
		if userHome == "" {
			return ""
		}
		path = filepath.Join(userHome, strings.TrimPrefix(strings.TrimPrefix(setting, "~"), "/"))
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return ""
	}
	return setting
}

// WriteRoleExamples writes every built-in role that has not been offered
// before, with an ".examples" rule: what was offered is
// remembered in roles/.examples, so a role the owner deletes stays deleted,
// while a role added by a later Arbor version appears on the next start. The
// only file it writes over is a worker.md that is an old starter byte for byte
// (renewStarterWorker). The bool says whether it wrote anything.
//
// leadPromptFile is the prompt_file the Lead role names (the "lead prompt
// file" setting, see StarterLeadPromptFile). Empty writes the Lead with its
// prompt as its body (StarterLeadPrompt), so it starts with no file outside
// Arbor's home.
func (w *Workspace) WriteRoleExamples(leadPromptFile string) (bool, error) {
	if err := w.checkDirInsideHome(w.RolesDir()); err != nil {
		return false, err
	}
	offered, err := w.offeredRoles()
	if err != nil {
		return false, err
	}
	var files []string
	for file := range exampleRoles {
		files = append(files, file)
	}
	sort.Strings(files) // a map has no order; the files are written in one
	wrote := false
	for _, file := range files {
		if offered[file] {
			continue
		}
		offered[file] = true
		if _, err := os.Stat(w.RolePath(file)); err == nil {
			continue // already there (the owner made one with that name)
		}
		text := exampleRoles[file]
		if file == "lead.md" && leadPromptFile != "" {
			text = "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: " + leadPromptFile + "\n---\n"
		}
		if err := writeFileAtomic(w.RolePath(file), []byte(text)); err != nil {
			return false, err
		}
		wrote = true
	}
	renewed, err := w.renewStarterWorker()
	if err != nil {
		return wrote, err
	}
	return wrote || renewed, w.saveOfferedRoles(offered)
}

// offeredRoles reads the list of built-in roles already offered. A missing
// list means none were.
func (w *Workspace) offeredRoles() (map[string]bool, error) {
	offered := map[string]bool{}
	data, err := os.ReadFile(w.RolePath(examplesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return offered, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read roles/%s: %w", examplesFile, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			offered[line] = true
		}
	}
	return offered, nil
}

// saveOfferedRoles writes the list back, sorted.
func (w *Workspace) saveOfferedRoles(offered map[string]bool) error {
	var names []string
	for file := range offered {
		names = append(names, file)
	}
	sort.Strings(names)
	return writeFileAtomic(w.RolePath(examplesFile), []byte(strings.Join(names, "\n")+"\n"))
}

// RolePlaceholder starts the body of a new agent role. A role whose prompt
// still starts with it is refused at start, so a template that was never
// edited can't launch an agent with a nonsense prompt.
const RolePlaceholder = "PLACEHOLDER: replace this line with the agent's system prompt"

// RoleHeadlessPlaceholder starts the body of a new headless role. It is
// guarded like RolePlaceholder, so a headless role turned into an agent in the
// form, with its template text still there, is refused at start too.
const RoleHeadlessPlaceholder = "Write the system prompt here."

// RoleVariantPlaceholder is the one body line a new variant starts with. Like
// the other placeholders it stops the role from starting until it is edited.
const RoleVariantPlaceholder = "Add this variant's own instructions here."

// PlaceholderLeft reports whether any line of the role's body is still a
// template placeholder (a line that is RoleVariantPlaceholder or
// RoleHeadlessPlaceholder, or that starts with RolePlaceholder, which the agent
// template follows with more words). Text typed above or below the placeholder
// does not hide it. Agent and review starts use this one check.
func (r Role) PlaceholderLeft() bool {
	for _, line := range strings.Split(r.Prompt, "\n") {
		line = strings.TrimSpace(line)
		if line == RoleVariantPlaceholder || line == RoleHeadlessPlaceholder || strings.HasPrefix(line, RolePlaceholder) {
			return true
		}
	}
	return false
}

// PlaceholderRefusal is the plain message shown when a role is started with a
// placeholder line still in its prompt. The role's name is already cleaned.
func PlaceholderRefusal(shortName string) string {
	return shortName + ": edit the identity's prompt first (Settings, Identities, e)"
}

// RoleTemplate is the text of a new role of the given kind, ready to edit.
func RoleTemplate(name string, kind RoleKind) string {
	head := "---\nname: " + name + "\nkind: " + string(kind) + "\nbackend: claudecode\n"
	switch kind {
	case RoleWorker:
		return "---\nname: " + name + "\nkind: " + string(kind) + "\n" + WhenKey + ": " + WhenPlaceholder + "\nbackend: " + BackendAny + "\n---\n" +
			RoleHeadlessPlaceholder + "\n"
	case RoleAgent:
		return head + "# prompt_file: ~/.claude/lead-prompt.md\n# skip_permissions: false\n---\n" +
			RolePlaceholder + ", or delete the text and use a prompt_file line instead.\n"
	case RoleReview:
		return head + "---\nYou are a careful code reviewer. Say what is wrong and where.\n"
	case RoleHeadless:
		// a headless role uses the template below
	}
	return head + "model: sonnet\n---\n" + RoleHeadlessPlaceholder + "\n"
}
