package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file turns a role into the options for a tmux agent (the c picker's
// Identity line).
//
// The idea in plain words: the role says what the job is (its backend, model,
// effort, permission mode, skip flag and prompt); the picker says "this time,
// with these changes".

// defaultCodexSandbox is the sandbox a Codex agent gets when its role says
// nothing: it may write inside the project folder and nowhere else.
const defaultCodexSandbox = "workspace-write"

// resolveAgentStart turns the named role into the options for tmux. The second
// result is the reason the agent can't start, or "" when it can. The session
// name is left for the caller.
func (m *Model) resolveAgentStart(role string) (tmuxdesk.StartOptions, string) {
	return m.resolveAgent(role, true)
}

// checkAgentStart is resolveAgentStart without side effects: nothing is
// written to disk. The picker uses it for the skip tag and for refusing
// before it asks for a session name.
func (m *Model) checkAgentStart(role string) (tmuxdesk.StartOptions, string) {
	return m.resolveAgent(role, false)
}

// resolveAgent is the shared work. write says whether a role's body prompt may
// be copied to a file (see workspace.RolePromptPath). No folder is set: the
// caller gives the one of the project the agent works in (the picker's target
// project, the folder a resumed agent worked in), never the open project's by
// default.
func (m *Model) resolveAgent(roleName string, write bool) (tmuxdesk.StartOptions, string) {
	return m.resolveAgentAt("", roleName, write)
}

// resolveAgentAt is resolveAgent for an agent that works in dir. It reads only
// the Arbor home and the user's home folder, which never change while Arbor
// runs.
func (m *Model) resolveAgentAt(dir, roleName string, write bool) (tmuxdesk.StartOptions, string) {
	opts := tmuxdesk.StartOptions{Dir: dir}
	role, problem := m.agentRole(roleName)
	if problem != "" {
		return opts, problem
	}
	applyRole(&opts, role)
	if problem := finishCodexOptions(&opts); problem != "" {
		return opts, problem
	}
	if problem := m.rolePrompt(&opts, role, write); problem != "" {
		return opts, problem
	}
	opts.PromptFile = common.ExpandHome(opts.PromptFile, m.userHome)
	if opts.PromptFile != "" && opts.Program != tmuxdesk.ProgramCodex {
		// The agent is marked with the prompt's absolute path, so a hook of
		// the owner's can put the prompt back after /clear (see the README).
		// The file is read in place, never copied.
		if abs, err := filepath.Abs(opts.PromptFile); err == nil {
			opts.ExtraEnv = map[string]string{leadPromptVariable: abs}
		}
	}
	return opts, ""
}

// agentRole finds the role by name and checks it can start an agent. The
// second result is the reason it can't, or "".
func (m *Model) agentRole(name string) (workspace.Role, string) {
	roles, problems, err := m.ws.LoadRoles()
	if err != nil {
		return workspace.Role{}, "Could not read the roles: " + err.Error()
	}
	role, ok := workspace.FindRole(roles, name)
	if !ok {
		reason := "The role " + common.CleanLine(name, 30) + " was not found (see the Identities page)"
		if len(problems) > 0 {
			reason += fmt.Sprintf("; %d role file(s) can't be used", len(problems))
		}
		return workspace.Role{}, reason
	}
	short := common.CleanLine(role.Name, 18)
	switch {
	case role.Kind == workspace.RoleReview:
		return role, short + " is a review role, not an agent"
	case role.Kind == workspace.RoleHeadless && role.Backend != workspace.BackendClaudeCode:
		return role, short + " is a headless " + common.BackendName(role.Backend) + " role, not an agent"
	case !workspace.CanDo(role.Backend, workspace.RoleAgent):
		return role, short + ": backend can't do this (" + common.BackendName(role.Backend) + ")"
	case role.Backend != workspace.BackendClaudeCode && role.Backend != workspace.BackendCodex:
		return role, short + " uses " + common.BackendName(role.Backend) + ", which can't start agents here"
	case role.Backend == workspace.BackendCodex && role.Permission != "":
		return role, short + ": permission is a Claude Code setting; a Codex agent uses a sandbox (remove the permission line)"
	case role.PlaceholderLeft():
		return role, workspace.PlaceholderRefusal(short)
	}
	return role, ""
}

// applyRole copies a role's setup, except its prompt, onto the start options.
// A Codex role runs the codex program, and its effort is Codex's own setting
// instead of a claude flag.
func applyRole(opts *tmuxdesk.StartOptions, role workspace.Role) {
	opts.Model = role.Model
	opts.SkipPermissions = role.SkipPermissions
	if role.Backend == workspace.BackendCodex {
		opts.Program = tmuxdesk.ProgramCodex
		opts.Effort = role.Effort
		return
	}
	opts.Permission = role.Permission
	if role.Effort != "" {
		opts.Args = []string{"--effort", role.Effort}
	}
}

// finishCodexOptions settles what only a Codex agent needs once the role is
// applied. It returns the reason the agent can't start, or "".
//
// With the bypass flag (skip_permissions) the sandbox flag is left out, since
// the two cannot be given together. Otherwise the sandbox is the role's
// default, workspace-write.
func finishCodexOptions(opts *tmuxdesk.StartOptions) string {
	if opts.Program != tmuxdesk.ProgramCodex {
		return ""
	}
	if opts.Permission != "" {
		return "permission is a Claude Code setting; a Codex agent uses a sandbox (remove the role's permission line)"
	}
	opts.Sandbox = ""
	if !opts.SkipPermissions {
		opts.Sandbox = defaultCodexSandbox
	}
	return ""
}

// rolePrompt sets the prompt file of a role: its prompt_file (which must
// exist: it is checked now, not when the role loads), or a copy of its body,
// or, for a variant with both, a file built from the two.
func (m *Model) rolePrompt(opts *tmuxdesk.StartOptions, role workspace.Role, write bool) string {
	if role.PromptFile != "" {
		path := common.ExpandHome(role.PromptFile, m.userHome)
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return "The " + common.CleanLine(role.Name, 18) + " role's prompt file " + common.CleanLine(role.PromptFile, 40) + " was not found"
		}
	}
	var prompt string
	var err error
	if role.PromptFile != "" && role.Prompt != "" {
		// A variant: the base file plus the role's own lines, built into one
		// file Arbor owns (the agent can be given only one).
		prompt, err = m.ws.RoleVariantPromptPath(role, common.ExpandHome(role.PromptFile, m.userHome), write)
	} else {
		prompt, err = m.ws.RolePromptPath(role, write)
	}
	if err != nil {
		return "Could not prepare the prompt of the role " + common.CleanLine(role.Name, 30) + ": " + err.Error()
	}
	opts.PromptFile = prompt
	return ""
}
