package workspace

import (
	"os"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	WorkerName = "Worker"
	workerFile = "worker.md"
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

func WorkerOf(roles []Role) (Role, bool) {
	r, ok := FindRole(roles, WorkerName)
	return r, ok && (r.Kind == RoleWorker || r.Kind == RoleHeadless)
}

func (r Role) HasPlaceLine() bool { return r.Kind == RoleWorker && r.Replaces != "" }

func NoWorkerFile(roles []Role, problems []RoleProblem) bool {
	_, found := FindRole(roles, WorkerName)
	return !found && !slices.ContainsFunc(problems, func(p RoleProblem) bool { return p.File == workerFile })
}

func (w *Workspace) CreateWorker() error {
	return w.createRoleFile(workerFile, WorkerName, exampleRoles[workerFile])
}

func (w *Workspace) SetWorkerPlace(file string, own bool) (notice string, err error) {
	backend, value := starterWorker().Backend, ReplacesOff
	if own {
		backend, value = BackendAny, ReplacesOwn
	}
	return w.changeRole(file, false, func(old string) (text, kept string, err error) {
		role, err := parseRole(file, old)
		if err != nil {
			return "", "", err
		}
		text = old
		if own != (role.Backend == "") {
			if text, _, err = settleProgramLines(file, text, "backend", backend); err != nil {
				return "", "", err
			}
			if text, err = replaceHeaderLine(text, "backend", backend); err != nil {
				return "", "", err
			}
		}
		text, err = replaceHeaderLine(text, ReplacesKey, value)
		return text, "", err
	})
}

func (r Role) TurnChanges() []string {
	var out []string
	if r.Kind != RoleWorker {
		out = append(out, "kind: "+string(r.Kind)+" becomes kind: "+string(RoleWorker), "a when line is added")
	}
	if r.Permission != "" {
		out = append(out, "the permission line goes, as a worker has none")
	}
	if r.Kind == RoleWorker {
		return append(out, "replaces: off is added, so no agent is handed it until you turn it on")
	}
	return append(out, "replaces: off is added")
}

func (w *Workspace) TurnIntoWorker(file string) (notice string, err error) {
	return w.changeRole(file, false, func(old string) (text, kept string, err error) {
		role, err := parseRole(file, old)
		if err != nil {
			return "", "", err
		}
		text = old
		set := [][2]string{{"kind", string(RoleWorker)}, {"permission", ""}, {ReplacesKey, ReplacesOff}}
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

func PlaceLine(a HelperAnswers, r Role, program string, show func(path string) string) string {
	const own, asWhy = "its own", ", as "
	k, on := programs.ByID(program), a.On[program]
	why := ""
	switch {
	case !k.Has(programs.WorkerHelpers):
		why = k.Launch().Helpers.KeepsBrief
	case r.IsOff():
		return own
	case !r.FitsProgram(program):
		why = "this file is for " + programs.ByID(r.Backend).Name + " only"
	case r.WhenLeft():
		why = "the when line is not written yet"
	case r.PlaceholderLeft():
		why = "the prompt is not written yet"
	case !a.Knows(r):
		return "Arbor is checking"
	case a.Broken(r) != "":
		why = a.Broken(r)
	default:
		why = on.None
	}
	if why != "" {
		return own + asWhy + why
	}
	var parts []string
	ours := on.Calls[r.File] != ""
	if ours {
		parts = append(parts, "this Worker"+r.WorkerOn(program).setWords())
	}
	for _, l := range on.Kept {
		if l.File != r.File {
			continue
		}
		part := own + asWhy + l.Why
		switch {
		case l.Own != "":
			part = "you have your own, and yours is kept: " + show(l.Own)
		case l.Other != "":
			part = "your worker " + l.Other + ", as it is made for " + k.Name
		}
		switch {
		case l.In != "":
			part = "in " + show(l.In) + " " + part
		case ours:
			part = "as " + nativeNames(l.Native) + " " + part
		}
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return own
	}
	return strings.Join(parts, "; ")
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
