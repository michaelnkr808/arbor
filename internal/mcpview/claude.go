package mcpview

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file reads the MCP servers Claude Code itself knows, from its own
// files, and never writes them. It never runs "claude mcp list": that starts
// every server to check it, which Arbor should not cause. Servers from
// plugins and from a claude.ai account are not in these files and are not
// listed.

// maxClaudeFile is the most of one of Claude's files read. ~/.claude.json
// keeps every project's history notes too, so it can be large.
const maxClaudeFile = 64 << 20

// Claude's scopes, as Claude Code names them.
const (
	ScopeUser    = "user"    // ~/.claude.json, top level: every folder
	ScopeLocal   = "local"   // ~/.claude.json, under one folder
	ScopeProject = "project" // the folder's .mcp.json
)

// ClaudeServer is one server in Claude Code's own files.
type ClaudeServer struct {
	Name string
	// Scope is ScopeUser, ScopeLocal or ScopeProject.
	Scope string
	// Folder is the folder a local or project server belongs to, "" for user.
	Folder string
	// Server is the definition as Claude keeps it.
	Server json.RawMessage
	// ProjectID and ProjectName are the Arbor project whose folder (or
	// worktree) a local or project server belongs to, "" when none is known
	// (ClaudeLook sets them).
	ProjectID, ProjectName string
}

// FromRepository reports whether the server comes from a project's
// .mcp.json: a file in the repository, which Claude Code asks about before
// it runs a server of it.
func (s ClaudeServer) FromRepository() bool { return s.Scope == ScopeProject }

// Where says in words where Claude keeps it.
func (s ClaudeServer) Where() string {
	switch s.Scope {
	case ScopeLocal:
		return "Claude's local settings for " + escaped(s.Folder)
	case ScopeProject:
		return escaped(filepath.Join(s.Folder, ".mcp.json"))
	}
	return "Claude's user settings"
}

// ClaudeFile is the file Claude Code keeps its user and local servers in:
// .claude.json in configDir (CLAUDE_CONFIG_DIR) when that is set, else in the
// home folder.
func ClaudeFile(configDir, home string) string {
	if configDir != "" {
		return filepath.Join(configDir, ".claude.json")
	}
	return filepath.Join(home, ".claude.json")
}

// ClaudeServers reads the servers Claude Code knows for these folders: the
// user ones, each folder's local ones and each folder's .mcp.json. A file
// that is missing gives none; one that can't be read is named in problems.
func ClaudeServers(configDir, home string, folders []string) (servers []ClaudeServer, problems []string) {
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
		Projects   map[string]struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		} `json:"projects"`
	}
	main := ClaudeFile(configDir, home)
	if err := readJSON(main, &doc); err != nil {
		problems = append(problems, main+" can't be read: "+err.Error())
	}
	servers = append(servers, named(doc.MCPServers, ScopeUser, "")...)
	for _, f := range folders {
		if f == "" {
			continue
		}
		if p, ok := doc.Projects[f]; ok {
			servers = append(servers, named(p.MCPServers, ScopeLocal, f)...)
		}
		var proj struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		path := filepath.Join(f, ".mcp.json")
		if err := readJSON(path, &proj); err != nil {
			problems = append(problems, path+" can't be read: "+err.Error())
		}
		servers = append(servers, named(proj.MCPServers, ScopeProject, f)...)
	}
	return servers, problems
}

func named(m map[string]json.RawMessage, scope, folder string) []ClaudeServer {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]ClaudeServer, 0, len(names))
	for _, n := range names {
		out = append(out, ClaudeServer{Name: n, Scope: scope, Folder: folder, Server: m[n]})
	}
	return out
}

// readJSON decodes a file of at most maxClaudeFile bytes; a missing file is
// no error and leaves v as it was. Only a plain file is opened
// (workspace.OpenRegular): a project's .mcp.json can be a link to a device or
// a named pipe (git keeps links), which must not hang or act.
func readJSON(path string, v any) error {
	f, _, err := workspace.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxClaudeFile+1))
	if err != nil {
		return err
	}
	if len(data) > maxClaudeFile {
		return errors.New("it is too large to read")
	}
	return json.Unmarshal(data, v)
}
