package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/tree"
)

const renamesFile = ".renamed"

const renamesLock = "identities-renamed.lock"

var errRenamesBusy = errors.New("another Arbor window is renaming an identity; try again")

type roleRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type FormerNameError struct {
	Name, Now, Agent, Held string
}

func (e FormerNameError) Error() string {
	name := cleanOneLine(e.Name, 40)
	if e.Agent == "" {
		return fmt.Sprintf("the identity %s was called %s before, and agents may still have that name", cleanOneLine(e.Now, 40), name)
	}
	return e.Why() + ": choose another name, or give the agent another identity (:close it, then i)"
}

func (e FormerNameError) Why() string {
	agent, held, close := cleanOneLine(e.Agent, 40), cleanOneLine(e.Held, 40), ""
	if !strings.EqualFold(e.Held, e.Name) {
		close = fmt.Sprintf(", and Arbor would take %s for it", cleanOneLine(e.Name, 40))
	}
	if e.Now != "" {
		return fmt.Sprintf("the agent %s has the name %s on its record and gets the identity %s today%s", agent, held, cleanOneLine(e.Now, 40), close)
	}
	return fmt.Sprintf("no identity is called %s any more, but the agent %s still has that name%s", held, agent, close)
}

func (e FormerNameError) Is(target error) bool { return target == ErrRoleNameTaken }

func (w *Workspace) renamesPath() string { return filepath.Join(w.RolesDir(), renamesFile) }

func (w *Workspace) roleRenames() ([]roleRename, error) {
	var all []roleRename
	_, err := readJSON(w.renamesPath(), &all)
	return all, err
}

func (w *Workspace) changeRenames(change func(had []roleRename) []roleRename) (undo func(), err error) {
	if err := w.checkDirInsideHome(w.RolesDir()); err != nil {
		return nil, err
	}
	lock, err := w.lockHomeFile(renamesLock, errRenamesBusy)
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	had, err := w.roleRenames()
	if err != nil {
		return nil, err
	}
	if err := writeJSON(w.renamesPath(), change(slices.Clone(had))); err != nil {
		return nil, err
	}
	return func() { _, _ = w.changeRenames(func([]roleRename) []roleRename { return had }) }, nil
}

func (w *Workspace) noteRename(from, to string) (undo func(), err error) {
	if strings.EqualFold(from, to) {
		return func() {}, nil
	}
	return w.changeRenames(func(had []roleRename) []roleRename { return renamed(had, from, to) })
}

func (w *Workspace) noteDeleted(name string) (undo func(), err error) {
	return w.changeRenames(func(had []roleRename) []roleRename { return renamed(had, name, "") })
}

func renamed(had []roleRename, from, to string) []roleRename {
	all := make([]roleRename, 0, len(had)+1)
	for _, r := range had {
		if strings.EqualFold(r.To, from) {
			r.To = to
		}
		if !strings.EqualFold(r.From, from) && !strings.EqualFold(r.From, r.To) && !strings.EqualFold(r.From, to) {
			all = append(all, r)
		}
	}
	return append(all, roleRename{From: from, To: to})
}

func (w *Workspace) withFormerNames(roles []Role) {
	all, err := w.roleRenames()
	if err == nil {
		markFormerNames(roles, all)
	}
}

func markFormerNames(roles []Role, noted []roleRename) {
	for i := range roles {
		for _, r := range noted {
			if strings.EqualFold(r.To, roles[i].Name) {
				roles[i].Formerly = append(roles[i].Formerly, r.From)
			} else {
				roles[i].notFor = append(roles[i].notFor, r.From)
			}
		}
	}
}

func (r Role) hadName(name string) bool {
	return slices.ContainsFunc(r.Formerly, func(was string) bool { return strings.EqualFold(was, name) })
}

func formerRole(roles []Role, name string) (Role, bool) {
	if i := slices.IndexFunc(roles, func(r Role) bool { return r.hadName(name) }); i >= 0 {
		return roles[i], true
	}
	slug := roleSlug(name)
	i := slices.IndexFunc(roles, func(r Role) bool {
		return slug != "" && r.File == slug+".md" && !slices.ContainsFunc(r.notFor, func(was string) bool { return strings.EqualFold(was, name) })
	})
	if i < 0 {
		return Role{}, false
	}
	return roles[i], true
}

func exactRole(roles []Role, name string) bool {
	return slices.ContainsFunc(roles, func(r Role) bool { return strings.EqualFold(r.Name, name) })
}

type RoleNameError struct{ Name, By, File string }

func (e RoleNameError) Error() string { return e.Why() + ": choose another name" }

func (e RoleNameError) Why() string {
	name := cleanOneLine(e.Name, 40)
	if strings.EqualFold(e.Name, e.By) {
		return fmt.Sprintf("an identity called %s is already in roles/%s", name, e.File)
	}
	return fmt.Sprintf("an agent with the name %s gets the identity %s, already in roles/%s", name, cleanOneLine(e.By, 40), e.File)
}

func (e RoleNameError) Is(target error) bool { return target == ErrRoleNameTaken }

func (w *Workspace) newNameTaken(file, name string) error {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return err
	}
	if err := w.formerNameTaken(roles, file, name, ""); err != nil {
		return err
	}
	if r, ok := FindRole(roles, name); ok && (r.File != file || strings.EqualFold(r.Name, name)) {
		return RoleNameError{Name: name, By: r.Name, File: r.File}
	}
	return nil
}

func (w *Workspace) formerNameTaken(roles []Role, file, name, except string) error {
	if exactRole(roles, name) {
		return nil
	}
	noted, err := w.roleRenames()
	if err != nil {
		return err
	}
	if r, ok := w.nameHadBy(roles, noted, name); ok && r.File != except {
		return FormerNameError{Name: name, Now: r.Name}
	}
	after := rolesAfter(roles, noted, file, name, except)
	for _, a := range w.agentRoles() {
		if got, ok := FindRole(after, a.role); !ok || got.File != file {
			continue
		}
		had, ok := w.roleOf(roles, noted, a.role)
		if ok && had.File == except {
			continue
		}
		return FormerNameError{Name: name, Now: had.Name, Agent: a.agent, Held: a.role}
	}
	return nil
}

func (w *Workspace) nameHadBy(roles []Role, noted []roleRename, name string) (Role, bool) {
	if i := slices.IndexFunc(roles, func(r Role) bool { return r.hadName(name) }); i >= 0 {
		return roles[i], true
	}
	return w.roleByWords(roles, noted, name)
}

func rolesAfter(roles []Role, noted []roleRename, file, name, except string) []Role {
	after := []Role{{File: file, Name: name}}
	for _, r := range roles {
		if r.File != except {
			r.Formerly, r.notFor = nil, nil
			after = append(after, r)
		} else if !strings.EqualFold(r.Name, name) {
			noted = renamed(noted, r.Name, name)
		}
	}
	markFormerNames(after, noted)
	return after
}

type agentRole struct{ agent, role string }

func (w *Workspace) agentRoles() []agentRole {
	projects, err := w.ListProjects()
	if err != nil {
		return nil
	}
	var all []agentRole
	for _, p := range projects {
		st, err := tree.Load(w.SessionPath(p.ID))
		if err != nil {
			continue
		}
		for _, n := range st.Nodes {
			if n != nil && n.AgentRole != "" && (tree.RecordHoldsName(n) || n.Paused || n.StoppedByRestart) {
				all = append(all, agentRole{cmp.Or(n.Process.TmuxSession, n.Title), n.AgentRole})
			}
		}
	}
	slices.SortFunc(all, func(a, b agentRole) int { return cmp.Or(cmp.Compare(a.agent, b.agent), cmp.Compare(a.role, b.role)) })
	return all
}

var backupName = regexp.MustCompile(`^(.+)-(\d{8}T\d{6}\.\d{9})\.md$`)

type roleWords struct{ prompt, promptFile string }

func wordsOf(prompt, promptFile string) (roleWords, bool) {
	prompt = strings.TrimSpace(strings.ReplaceAll(prompt, "\r\n", "\n"))
	return roleWords{prompt, promptFile}, prompt != "" && !(Role{Prompt: prompt}).PlaceholderLeft()
}

func (w *Workspace) FindFormerRole(name string) (Role, bool) {
	if strings.TrimSpace(name) == "" {
		return Role{}, false
	}
	roles, _, err := w.LoadRoles()
	if err != nil {
		return Role{}, false
	}
	all, err := w.roleRenames()
	if err != nil {
		return FindRole(roles, name)
	}
	return w.roleOf(roles, all, name)
}

func (w *Workspace) roleOf(roles []Role, noted []roleRename, name string) (Role, bool) {
	if r, ok := FindRole(roles, name); ok {
		return r, true
	}
	return w.roleByWords(roles, noted, name)
}

func (w *Workspace) roleByWords(roles []Role, noted []roleRename, name string) (Role, bool) {
	if slices.ContainsFunc(noted, func(r roleRename) bool { return strings.EqualFold(r.From, name) }) {
		return Role{}, false
	}
	was := w.lastWordsOf(name)
	var found []Role
	for _, r := range roles {
		if now, ok := wordsOf(r.Prompt, r.PromptFile); ok && r.VariantOf == "" && slices.Contains(was, now) {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		return Role{}, false
	}
	return found[0], true
}

func (w *Workspace) RememberFormerRole(name string) {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return
	}
	if _, ok := FindRole(roles, name); ok {
		return
	}
	if r, ok := w.FindFormerRole(name); ok {
		_, _ = w.noteRename(name, r.Name)
	}
}

func (w *Workspace) lastWordsOf(name string) []roleWords {
	var was []roleWords
	last := ""
	entries, _ := os.ReadDir(w.BackupsDir())
	for _, e := range entries {
		m := backupName.FindStringSubmatch(e.Name())
		if m == nil || m[2] <= last {
			continue
		}
		data, err := os.ReadFile(filepath.Join(w.BackupsDir(), e.Name()))
		if err != nil {
			continue
		}
		old, err := parseRole(m[1]+".md", string(data))
		if err != nil || !strings.EqualFold(old.Name, name) {
			continue
		}
		_ = w.resolveRolePrompt(&old)
		last, was = m[2], nil
		if words, ok := wordsOf(old.Prompt, old.PromptFile); ok {
			was = []roleWords{words}
		}
	}
	if slug := roleSlug(name); slug != "" {
		if data, err := os.ReadFile(w.RolePromptCopy(slug + ".md")); err == nil {
			if words, ok := wordsOf(string(data), ""); ok {
				was = append(was, words)
			}
		}
	}
	return was
}
