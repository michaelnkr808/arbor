package workspace

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	WorkerName = "Worker"
	workerFile = "worker.md"

	maxWorkerNames = 99
)

const oldStarterWorker = `---
name: Worker
kind: headless
backend: claudecode
model: sonnet
---
` + StarterWorkerPrompt

func starterWorker() Role {
	r, _ := parseRole(workerFile, exampleRoles[workerFile])
	return r
}

func (r Role) IsTheWorker() bool { return r.File == workerFile && r.Kind == RoleWorker }

func (r Role) HasPlaceLine() bool { return r.Kind == RoleWorker && r.Replaces != "" }

func (r Role) madeFor() string {
	if r.TakesPlace() && r.IsTheWorker() {
		return ""
	}
	return r.Backend
}

func AtWorkerFile(roles []Role) (Role, bool) {
	i := slices.IndexFunc(roles, func(r Role) bool { return r.File == workerFile })
	if i < 0 {
		return Role{}, false
	}
	return roles[i], true
}

func NoWorkerFile(roles []Role, problems []RoleProblem) bool {
	_, found := AtWorkerFile(roles)
	return !found && !slices.ContainsFunc(problems, func(p RoleProblem) bool { return p.File == workerFile })
}

func workerIsOff(r Role) error {
	name := cleanOneLine(r.Name, 40)
	return errors.New(name + " is off, so it is not one an agent starts as: the owner can turn it on, on Arbor's Identities page (Enter on " + name + ", in place of each program's own: yes)")
}

type WorkerHeldError struct{ FormerNameError }

func (w *Workspace) CreateWorker() (name string, taken, err error) {
	name = WorkerName
	for n := 2; ; n++ {
		text, err := replaceHeaderLine(exampleRoles[workerFile], "name", name)
		if err != nil {
			return "", nil, err
		}
		err = w.createRoleFile(workerFile, name, text)
		if held := (FormerNameError{}); name != WorkerName && errors.As(err, &held) && held.Agent != "" && !strings.EqualFold(held.Held, name) {
			return "", nil, WorkerHeldError{held}
		}
		if !errors.Is(err, ErrRoleNameTaken) || n > maxWorkerNames {
			return name, taken, err
		}
		if taken == nil {
			taken = err
		}
		name = fmt.Sprintf("%s %d", WorkerName, n)
	}
}

func (r Role) TurnChanges() []string {
	var out, gone []string
	if r.Kind != RoleWorker {
		out = append(out, "kind: "+string(r.Kind)+" becomes kind: "+string(RoleWorker))
	}
	out = append(out, ReplacesKey+": "+ReplacesOff+" is added")
	if r.When == "" {
		out = append(out, "a when line is added")
	}
	for _, line := range []struct {
		key string
		has bool
	}{{"permission", r.Permission != ""}, {"skip_permissions", r.SkipPermissions}, {ExtraFlagsKey, r.ExtraFlags != ""}} {
		if line.has {
			gone = append(gone, line.key)
		}
	}
	if len(gone) > 0 {
		out = append(out, programs.JoinNames(gone, "and")+" goes, as a worker has none")
	}
	return out
}

func (w *Workspace) TurnIntoWorker(file string) (notice string, err error) {
	return w.changeRole(file, false, func(old string) (text, kept string, err error) {
		role, err := parseRole(file, old)
		if err != nil {
			return "", "", err
		}
		text = old
		set := [][2]string{{"kind", string(RoleWorker)}, {"permission", ""}, {"skip_permissions", ""}, {ExtraFlagsKey, ""}, {ReplacesKey, ReplacesOff}}
		if role.When == "" {
			set = slices.Insert(set, 1, [2]string{WhenKey, starterWorker().When})
		}
		for _, line := range set {
			if text, err = replaceHeaderLine(text, line[0], line[1]); err != nil {
				return "", "", err
			}
		}
		return text, "", nil
	})
}

func (w *Workspace) renewStarterWorker() (bool, error) {
	data, err := os.ReadFile(w.RolePath(workerFile))
	if err != nil || string(data) != oldStarterWorker {
		return false, nil
	}
	if _, err := w.insideHome(workerFile); err != nil {
		return false, nil
	}
	_, err = w.changeRole(workerFile, false, func(old string) (text, kept string, err error) {
		if old != oldStarterWorker {
			return old, "", nil
		}
		return exampleRoles[workerFile], "", nil
	})
	return err == nil, err
}

const (
	ownHelper = "its own"
	checking  = "Arbor is checking"
)

func OtherTakesPlace(roles []Role, r Role) bool {
	return slices.ContainsFunc(WorkerRoles(roles), func(o Role) bool { return o.File != r.File && o.TakesPlace() })
}

func PlaceLine(a HelperAnswers, roles []Role, r Role, program string, show func(path string) string) string {
	k := programs.ByID(program)
	why := ""
	switch {
	case !k.Has(programs.WorkerHelpers):
		why = k.Launch().Helpers.KeepsBrief
	case !r.TakesPlace():
		return othersPlace(a, roles, program, show)
	case r.WhenLeft():
		why = "the when line is not written yet"
	case r.PlaceholderLeft():
		why = "the prompt is not written yet"
	case !a.Knows(r):
		return checking
	case a.Broken(r) != "":
		why = a.Broken(r)
	default:
		why = a.On[program].None
	}
	if why != "" {
		return ownHelper + ", as " + why
	}
	line, _ := placeParts(a, r, program, "this Worker", show)
	return line
}

func othersPlace(a HelperAnswers, roles []Role, program string, show func(path string) string) string {
	said := ownHelper
	for _, o := range WorkerRoles(roles) {
		if !o.TakesPlace() || !o.FitsProgram(program) {
			continue
		}
		if !a.Knows(o) {
			return checking
		}
		line, theirs := placeParts(a, o, program, "your worker "+cleanOneLine(o.Name, 40), show)
		if a.On[program].Calls[o.File] != "" {
			return line
		}
		if theirs {
			said = line
		}
	}
	return said
}

func placeParts(a HelperAnswers, r Role, program, who string, show func(path string) string) (line string, theirs bool) {
	k, on := programs.ByID(program), a.On[program]
	var parts []string
	handed := on.Calls[r.File] != ""
	if handed {
		runs, def := r.WorkerOn(program), k.HelperDefaults()
		for _, l := range on.Kept {
			if l.File != r.File || l.In != "" || !def.Set() {
				continue
			}
			if slices.Contains(l.Native, def.Model) && (l.Own != "" || !slices.Contains(l.Native, def.Prompt)) {
				runs.Model = ""
			}
			if slices.Contains(l.Native, def.Effort) && (l.Own != "" || !slices.Contains(l.Native, def.Prompt)) {
				runs.Effort = ""
			}
		}
		parts = append(parts, who+runs.setWords())
	}
	for _, l := range on.Kept {
		if l.File != r.File {
			continue
		}
		part, setting := ownHelper+", as "+l.Why, l.settingWords(program)
		switch {
		case setting != "" && l.Own != "":
			part = setting + ": " + show(l.Own)
		case setting != "" && setting != l.Why:
			part = setting + ", as " + l.Why
		case setting != "":
			part = setting
		case l.Own != "":
			part, theirs = "you have your own, and yours is kept: "+show(l.Own), true
		case l.Other != "":
			part = "your worker " + l.Other + ", as it is made for " + k.Name
		}
		switch {
		case l.In != "":
			part = "in " + show(l.In) + " " + part
		case handed && setting == "":
			part = "as " + nativeNames(l.Native) + " " + part
		}
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ownHelper, false
	}
	return strings.Join(parts, "; "), theirs
}

func (r Role) setWords() string {
	var set []string
	if r.Model != "" {
		set = append(set, cleanOneLine(OneLevelModel(r.Backend, r.Model, r.Effort), 60))
	}
	if r.Effort != "" {
		set = append(set, cleanOneLine(r.Effort, 20)+" effort")
	}
	if len(set) == 0 {
		return ""
	}
	return " (" + strings.Join(set, ", ") + ")"
}
