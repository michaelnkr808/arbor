package convsearch

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
)

const (
	ProgramClaude = "claude"
	ProgramCodex  = "codex"
)

func Dirs(userHome string) (claude, codex string) {
	claude = claudecode.ConfigDir(userHome)
	if h := os.Getenv("CODEX_HOME"); h != "" {
		codex = h
	} else if userHome != "" {
		codex = filepath.Join(userHome, ".codex")
	}
	return claude, codex
}

type source struct {
	path     string
	program  string
	id       string
	subagent string
	mtime    time.Time
	proven   bool
}

type folders struct {
	paths []string
	slugs []string
}

func newFolders(in []string) folders {
	var f folders
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || !filepath.IsAbs(p) || seen[p] {
			return
		}
		seen[p] = true
		f.paths = append(f.paths, p)
		f.slugs = append(f.slugs, crew.Slug(p))
	}
	for _, p := range in {
		p = filepath.Clean(p)
		add(p)
		if real, err := filepath.EvalSymlinks(p); err == nil {
			add(filepath.Clean(real))
		}
	}
	return f
}

func (f folders) inside(cwd string) bool {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return false
	}
	cwd = filepath.Clean(cwd)
	for _, p := range f.paths {
		if cwd == p || strings.HasPrefix(cwd, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (f folders) mayHold(name string) bool {
	for _, s := range f.slugs {
		if name == s || strings.HasPrefix(name, s+"-") || len(s) > maxSlug && strings.HasPrefix(name, s[:maxSlug]) {
			return true
		}
	}
	return false
}

const maxSlug = 200

func claudeSources(root string, f folders, ids []string, subagents bool) []source {
	if root == "" {
		return nil
	}
	projects := filepath.Join(root, "projects")
	entries, err := os.ReadDir(projects)
	if err != nil {
		return nil
	}
	var out []source
	seen := map[string]bool{}
	add := func(s source) {
		if !seen[s.path] {
			seen[s.path] = true
			out = append(out, s)
		}
	}
	for _, e := range entries {
		if !e.IsDir() || !f.mayHold(e.Name()) {
			continue
		}
		dir := filepath.Join(projects, e.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, fe := range files {
			name := fe.Name()
			switch {
			case fe.Type().IsRegular() && strings.HasSuffix(name, ".jsonl") && safeID(strings.TrimSuffix(name, ".jsonl")):
				if s, ok := stat(filepath.Join(dir, name)); ok {
					s.program, s.id = ProgramClaude, strings.TrimSuffix(name, ".jsonl")
					add(s)
				}
			case subagents && fe.IsDir() && safeID(name):
				for _, s := range subagentSources(filepath.Join(dir, name, "subagents"), name) {
					add(s)
				}
			}
		}
	}
	for _, id := range ids {
		if !safeID(id) {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(projects, e.Name(), id+".jsonl")
			if s, ok := stat(p); ok {
				s.program, s.id, s.proven = ProgramClaude, id, true
				add(s)
			}
		}
	}
	return out
}

func subagentSources(dir, parent string) []source {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []source
	for _, fe := range files {
		name := fe.Name()
		if !fe.Type().IsRegular() || !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		sub := strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".jsonl")
		if !safeID(sub) {
			continue
		}
		if s, ok := stat(filepath.Join(dir, name)); ok {
			s.program, s.id, s.subagent = ProgramClaude, parent, sub
			out = append(out, s)
		}
	}
	return out
}

const maxCodexDepth = 4

func codexSources(root string) []source {
	if root == "" {
		return nil
	}
	base := filepath.Join(root, "sessions")
	var out []source
	_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		depth := len(strings.Split(rel, string(filepath.Separator)))
		if d.IsDir() {
			if p != base && depth >= maxCodexDepth {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.Type().IsRegular() && strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl") {
			if s, ok := stat(p); ok {
				s.program = ProgramCodex
				out = append(out, s)
			}
		}
		return nil
	})
	return out
}

func stat(p string) (source, bool) {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return source{}, false
	}
	return source{path: p, mtime: info.ModTime()}, true
}

func safeID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
