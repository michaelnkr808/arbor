package mcpview

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is what "arbor mcp" and the Settings page's MCP tab both show,
// so the two say the same thing in the same words: where a server is on,
// its lines, and the servers whose name Claude Code's own files use too.

// WhereOn says in words where an entry is on. One that is off says where
// it goes when it is turned on again.
func WhereOn(e workspace.MCPEntry, names map[string]string) string {
	place := placeWords(e, names)
	if e.Off {
		if place == "off" {
			return "off"
		}
		return "off (" + place + " when turned on)"
	}
	return place
}

// placeWords says where All and Projects put an entry.
func placeWords(e workspace.MCPEntry, names map[string]string) string {
	var listed []string
	for id, on := range e.Projects {
		if name, ok := names[id]; ok && on != e.All {
			listed = append(listed, escaped(name))
		}
	}
	sort.Strings(listed)
	switch {
	case e.All && len(listed) == 0:
		return "on for all projects"
	case e.All:
		return "on for all projects except " + strings.Join(listed, ", ")
	case len(listed) == 0:
		return "off"
	}
	return "on for " + strings.Join(listed, ", ")
}

// IsOn reports whether an entry is on anywhere (for a project on the list,
// or for all).
func IsOn(e workspace.MCPEntry, names map[string]string) bool {
	return !e.Off && placeWords(e, names) != "off"
}

// PlaceWords says where an entry goes when it is on, whether or not it is
// off now ("off" when it goes nowhere).
func PlaceWords(e workspace.MCPEntry, names map[string]string) string { return placeWords(e, names) }

// ServerLines are one server's lines as "arbor mcp" prints them: name, kind
// and where it is on, then what it runs, masked, the names of its env and
// headers, the other fields, the fields left out, and, when Claude Code's own
// files use the name too (also: where), a line that says so.
func ServerLines(name string, def workspace.MCPDef, where string, also []string) []string {
	var in []AlsoIn
	if len(also) > 0 {
		in = []AlsoIn{{Program: ProgramClaudeCode, Where: also}}
	}
	return ServerLinesAlso(name, def, where, in)
}

// ProgramClaudeCode is how the lists name Claude Code.
const ProgramClaudeCode = "Claude Code"

// AlsoIn says where one program's own settings define a server of the same
// name as one of Arbor's.
type AlsoIn struct {
	Program string
	Where   []string
}

// AlsoPrograms are the programs Arbor hands servers to whose own settings
// define a server called name: Claude Code from its own files (claude), then
// Codex, OpenCode and Muse Code from what the other-programs look found.
func AlsoPrograms(name string, claude []string, imports []ImportServer) []AlsoIn {
	var out []AlsoIn
	if len(claude) > 0 {
		out = append(out, AlsoIn{Program: ProgramClaudeCode, Where: claude})
	}
	found := map[string][]string{}
	for _, imp := range imports {
		if imp.Name != name {
			continue
		}
		for _, pl := range imp.Places {
			found[pl.Program] = append(found[pl.Program], escaped(pl.Path))
		}
	}
	for _, p := range []string{ProgramCodex, ProgramOpenCode, ProgramMuse} {
		where := found[p]
		if len(where) > 0 {
			out = append(out, AlsoIn{Program: programWords(p), Where: where})
		}
	}
	return out
}

func programWords(p string) string {
	if p == ProgramMuse {
		return "Muse Code"
	}
	return p
}

// AlsoTag is the dim mark of a server row: "also in Claude Code", or with
// several programs "also in Claude Code, Codex". "" for none.
func AlsoTag(also []AlsoIn) string {
	if len(also) == 0 {
		return ""
	}
	names := make([]string, len(also))
	for i, a := range also {
		names[i] = a.Program
	}
	return "also in " + strings.Join(names, ", ")
}

// AlsoProgramWords is what happens while a program's own settings define a
// server of the same name, in a few words.
func AlsoProgramWords(program, name string) string {
	n := escaped(name)
	words := map[string]string{
		ProgramClaudeCode:          AlsoWords(name),
		programWords(ProgramMuse):  "Arbor does not hand " + n + " to Muse Code while its own list has one of that name (Muse Code refuses to start when it is given one twice); remove its copy from the file named to have Arbor's handed over",
		programWords(ProgramCodex): "its agents keep Codex's own copy and are not handed Arbor's; remove Codex's copy (codex mcp remove " + n + ") to have Arbor's handed over",
	}
	if w := words[program]; w != "" {
		return w
	}
	return "its agents keep the program's own copy and are not handed Arbor's; remove that copy from the file named to have Arbor's handed over"
}

// ServerLinesAlso is ServerLines with the programs whose own settings define
// the name too, one line each.
func ServerLinesAlso(name string, def workspace.MCPDef, where string, also []AlsoIn) []string {
	s := Describe(def)
	lines := []string{fmt.Sprintf("  %s  %s  %s", escaped(name), s.Kind, where)}
	lines = append(lines, "      runs: "+s.Run)
	if s.Helper != "" {
		lines = append(lines, "      headers made by: "+s.Helper)
	}
	if len(s.Env) > 0 {
		lines = append(lines, "      env: "+strings.Join(s.Env, ", "))
	}
	if len(s.Headers) > 0 {
		lines = append(lines, "      headers: "+strings.Join(s.Headers, ", "))
	}
	for _, line := range s.More {
		lines = append(lines, "      "+line)
	}
	if len(s.LeftOut) > 0 {
		lines = append(lines, "      left out, Claude Code does not document it: "+strings.Join(s.LeftOut, ", "))
	}
	for _, a := range also {
		lines = append(lines, "      also in "+a.Program+" ("+strings.Join(a.Where, "; ")+"): "+AlsoProgramWords(a.Program, name))
	}
	return lines
}

// AlsoWords is what happens while Claude Code's own files define a server of
// the same name, in a few words.
func AlsoWords(name string) string {
	return "with both, an agent gets one of the two, and which one is not known; remove Claude's copy (claude mcp remove " + escaped(name) + ") to make Arbor's the only one"
}

// ClashWarning is the warning of a take-over, and of turning on a server
// whose name Claude Code's own files still use.
func ClashWarning(name string, where []string) string {
	n := escaped(name)
	return "Claude Code still has its own copy of " + n + " (" + strings.Join(where, "; ") + "). With both, an agent gets one of the two, and which one is not known. To make Arbor's the only one, remove Claude's copy (claude mcp remove " + n + ") and then turn it on here."
}

// ClaudeLook reads the servers Claude Code knows for Arbor's projects: the
// user ones, and for each project's folder and its worktrees (an agent runs
// in either) the local ones and its .mcp.json. It only reads. problems names
// a file that can't be read: a server of any name could be in it.
func ClaudeLook(configDir, home string, projects []workspace.Project, worktrees func(dir string) []string) ([]ClaudeServer, []string) {
	var ctxWorktrees func(context.Context, string) []string
	if worktrees != nil {
		ctxWorktrees = func(_ context.Context, dir string) []string { return worktrees(dir) }
	}
	return claudeLook(context.Background(), configDir, home, projects, ctxWorktrees)
}

// ClaudeLookWithin is ClaudeLook with a context for git worktree list: git
// is stopped when ctx ends. A read of a file can't be stopped from outside
// (a file on a mount that stopped answering hangs in the system call), so
// the caller decides how long to wait for the answer, and runs one at a time.
func ClaudeLookWithin(ctx context.Context, configDir, home string, projects []workspace.Project, worktrees func(ctx context.Context, dir string) []string) ([]ClaudeServer, []string) {
	return claudeLook(ctx, configDir, home, projects, worktrees)
}

func claudeLook(ctx context.Context, configDir, home string, projects []workspace.Project, worktrees func(context.Context, string) []string) ([]ClaudeServer, []string) {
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
	servers, problems := ClaudeServers(configDir, home, folders)
	for i, s := range servers {
		if p, ok := of[s.Folder]; ok && s.Folder != "" {
			servers[i].ProjectID, servers[i].ProjectName = p.ID, p.Name
		}
	}
	return servers, problems
}

// Clashes are, by name, where Claude Code's own files define each server.
func Clashes(theirs []ClaudeServer) map[string][]string {
	out := map[string][]string{}
	for _, s := range theirs {
		out[s.Name] = append(out[s.Name], s.Where())
	}
	return out
}

// Visible is text as the MCP views show it: what a terminal would act on
// written as a visible escape.
func Visible(s string) string { return escaped(s) }

// GitWorktrees is every checked-out folder of the repository in dir (git
// worktree list), none when it can't tell.
func GitWorktrees(dir string) []string { return GitWorktreesWithin(context.Background(), dir) }

// GitWorktreesWithin is GitWorktrees that stops git when ctx ends.
func GitWorktreesWithin(ctx context.Context, dir string) []string {
	out, err := review.GitOutput(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	var dirs []string
	for _, wt := range review.ParseWorktrees(out) {
		dirs = append(dirs, wt.Dir)
	}
	return dirs
}
