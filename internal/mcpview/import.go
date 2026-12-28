package mcpview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

type ImportPlace struct {
	Program                string
	Path                   string
	Folder                 string
	ProjectID, ProjectName string
}

func (p ImportPlace) Where() string { return p.Program + ": " + escaped(p.Path) }

type ImportServer struct {
	Name    string
	Def     json.RawMessage
	Places  []ImportPlace
	Notes   []string
	Emptied []string
	Problem string
}

func (s ImportServer) Programs() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range s.Places {
		if !seen[p.Program] {
			seen[p.Program] = true
			out = append(out, p.Program)
		}
	}
	return out
}

func (s ImportServer) UserLevel() bool {
	for _, p := range s.Places {
		if p.Folder == "" {
			return true
		}
	}
	return false
}

func (s ImportServer) ProjectIDs() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range s.Places {
		if p.ProjectID != "" && !seen[p.ProjectID] {
			seen[p.ProjectID] = true
			out = append(out, p.ProjectID)
		}
	}
	sort.Strings(out)
	return out
}

func (s ImportServer) WhereFound() []string {
	out := make([]string, 0, len(s.Places))
	for _, p := range s.Places {
		out = append(out, p.Where())
	}
	return out
}

type ImportEnv struct {
	Home           string
	CodexHome      string
	OpenCodeConfig string
	XDGConfigHome  string
	GrokHome       string
}

func (e ImportEnv) grokFile() string {
	if e.GrokHome != "" {
		return filepath.Join(e.GrokHome, "config.toml")
	}
	return filepath.Join(e.Home, ".grok", "config.toml")
}

func (e ImportEnv) configHome() string {
	switch {
	case e.XDGConfigHome != "":
		return e.XDGConfigHome
	case e.Home != "":
		return filepath.Join(e.Home, ".config")
	}
	return ""
}

func (e ImportEnv) codexFile() string {
	switch {
	case e.CodexHome != "":
		return filepath.Join(e.CodexHome, "config.toml")
	case e.Home != "":
		return filepath.Join(e.Home, ".codex", "config.toml")
	}
	return ""
}

const (
	ProgramCodex       = "Codex"
	ProgramOpenCode    = "OpenCode"
	ProgramMuse        = "Muse Code"
	ProgramGrok        = "Grok Build"
	ProgramAntigravity = "Antigravity"
)

type foundServer struct {
	inClaudeFile bool
	name         string
	def          map[string]any
	notes        []string
	emptied      []string
	place        ImportPlace
}

type importScan struct {
	found    []foundServer
	problems []string
}

func (c *importScan) problem(path string, err error) {
	c.problems = append(c.problems, path+" can't be read: "+err.Error())
}

func (c *importScan) add(place ImportPlace, name string, def map[string]any, notes []string) {
	emptied := scrubDef(def)
	c.found = append(c.found, foundServer{name: name, def: def, notes: notes, emptied: emptied, place: place})
}

func ImportLookWithin(ctx context.Context, env ImportEnv, projects []workspace.Project, worktrees func(context.Context, string) []string, claude []ClaudeServer) ([]ImportServer, []string) {
	folders, of := importFolders(ctx, projects, worktrees)
	c := &importScan{}
	if path := env.codexFile(); path != "" {
		c.codex(ImportPlace{Program: ProgramCodex, Path: path}, false)
	}
	if env.Home != "" {
		c.codex(ImportPlace{Program: ProgramGrok, Path: env.grokFile()}, true)
		c.claudeForm(ImportPlace{Program: ProgramAntigravity, Path: filepath.Join(env.Home, ".gemini", "config", "mcp_config.json")}, "mcpServers")
	}
	if home := env.configHome(); home != "" {
		for _, name := range []string{"opencode.json", "opencode.jsonc"} {
			c.openCode(ImportPlace{Program: ProgramOpenCode, Path: filepath.Join(home, "opencode", name)})
		}
		c.claudeForm(ImportPlace{Program: ProgramMuse, Path: filepath.Join(home, "muse", "settings.json")}, "mcpServers")
	}
	if env.OpenCodeConfig != "" {
		c.openCode(ImportPlace{Program: ProgramOpenCode, Path: env.OpenCodeConfig})
	}
	mine := map[string]bool{}
	for _, s := range claude {
		if s.Scope == ScopeProject {
			mine[filepath.Join(s.Folder, ".mcp.json")+"\x00"+s.Name] = true
		}
	}
	for _, f := range folders {
		at := func(program, rel string) ImportPlace {
			p := ImportPlace{Program: program, Path: filepath.Join(f, rel), Folder: f}
			if proj, ok := of[f]; ok {
				p.ProjectID, p.ProjectName = proj.ID, proj.Name
			}
			return p
		}
		c.openCode(at(ProgramOpenCode, "opencode.json"))
		c.openCode(at(ProgramOpenCode, "opencode.jsonc"))
		c.codex(at(ProgramGrok, filepath.Join(".grok", "config.toml")), true)
		before := len(c.found)
		c.claudeForm(at(ProgramMuse, ".mcp.json"), "mcpServers")
		for i := before; i < len(c.found); i++ {
			c.found[i].inClaudeFile = true
		}
	}
	kept := c.found[:0]
	for _, f := range c.found {
		if f.inClaudeFile && mine[f.place.Path+"\x00"+f.name] {
			continue
		}
		kept = append(kept, f)
	}
	return c.group(kept), c.problems
}

func importFolders(ctx context.Context, projects []workspace.Project, worktrees func(context.Context, string) []string) ([]string, map[string]workspace.Project) {
	var folders []string
	of := map[string]workspace.Project{}
	for _, p := range projects {
		if p.Path == "" {
			continue
		}
		more := []string{p.Path}
		if worktrees != nil {
			more = append(more, worktrees(ctx, p.Path)...)
		}
		for _, f := range more {
			if _, seen := of[f]; f != "" && !seen {
				of[f] = p
				folders = append(folders, f)
			}
		}
	}
	return folders, of
}

func (c *importScan) group(found []foundServer) []ImportServer {
	type key struct{ name, def string }
	index := map[key]int{}
	var out []ImportServer
	for _, f := range found {
		raw, err := json.Marshal(f.def)
		if err != nil {
			continue
		}
		k := key{f.name, string(raw)}
		i, ok := index[k]
		if !ok {
			index[k] = len(out)
			s := ImportServer{Name: f.name, Def: raw, Emptied: f.emptied}
			switch {
			case !workspace.ValidMCPName(f.name):
				s.Problem = "a server's name in Arbor's list is letters, digits, _ and -, at most 64"
			default:
				if _, err := workspace.ParseMCPDef(raw); err != nil {
					s.Problem = err.Error()
				}
			}
			out = append(out, s)
			i = index[k]
		}
		out[i].Places = append(out[i].Places, f.place)
		for _, n := range f.notes {
			if !containsString(out[i].Notes, n) {
				out[i].Notes = append(out[i].Notes, n)
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].Places[0].Path < out[b].Places[0].Path
	})
	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func readText(path string) ([]byte, error) {
	f, _, err := workspace.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxClaudeFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxClaudeFile {
		return nil, errors.New("it is too large to read")
	}
	return data, nil
}

var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func keepRef(v string) string {
	if onlyRefs(strings.TrimPrefix(v, "Bearer ")) {
		return v
	}
	return ""
}

func textMap(v any) (map[string]string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, e := range m {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out[k] = s
	}
	return out, true
}

func textList(v any) ([]string, bool) {
	l, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(l))
	for _, e := range l {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func notCarried(m map[string]any, carried ...string) []string {
	var left []string
	for _, k := range sortedKeys(m) {
		if !containsString(carried, k) {
			left = append(left, k)
		}
	}
	if len(left) == 0 {
		return nil
	}
	return []string{"not carried over: " + strings.Join(left, ", ")}
}
