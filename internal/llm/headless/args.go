package headless

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
)

// mode says how a call relates to Claude Code's saved sessions.
type mode int

const (
	// modeNew starts a fresh session with the whole conversation flattened
	// into the prompt (a node's first turn, or a node that began on another
	// provider).
	modeNew mode = iota
	// modeFork continues a copy of another session (a branch's first turn).
	modeFork
	// modeOneShot is a single call that saves nothing.
	modeOneShot
)

// modeOf picks the mode for a request. OneShot wins over everything, then a
// session to fork.
func modeOf(req llm.Request) mode {
	switch {
	case req.OneShot:
		return modeOneShot
	case req.ForkFrom != "":
		return modeFork
	}
	return modeNew
}

// buildArgs returns the command line (without the program name) for a request.
// See the package doc for why each flag is there.
func (p *Provider) buildArgs(req llm.Request) []string {
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--system-prompt", req.System,
		"--permission-prompts", "none",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--setting-sources", "",
		"--tools", "",
		"--model", p.model,
	}
	if p.effort != "" {
		args = append(args, "--effort", p.effort)
	}
	switch modeOf(req) {
	case modeFork:
		args = append(args, "--resume", req.ForkFrom, "--fork-session")
		if s := codeModeSettings(req); s != "" {
			args = append(args, "--settings", s)
		}
	case modeOneShot:
		args = append(args, "--no-session-persistence")
	default:
		// a new run adds no resume or fork flag
	}
	// The prompt is not an argument: it goes in on standard input (see run).
	// A command line has a size limit (about 1 MiB on macOS, less on Linux),
	// and a long flattened history can pass it; stdin has no such limit, and
	// text starting with a dash cannot be mistaken for a flag there.
	return args
}

// mcpPrefix starts the name Claude Code gives a tool of an MCP server named
// "arbor": "mcp__<server>__<tool>". The parser takes it off a tool's name.
const mcpPrefix = "mcp__" + llm.MCPServerName + "__"

// errNoUserMessage is returned when the conversation does not end with a
// user message, so there is nothing new to send.
var errNoUserMessage = errors.New("claudecode: the conversation has no new user message to send")

// buildPrompt returns the text to send as the prompt. A conversation of one
// message sends just that message. Otherwise the whole conversation is
// flattened into one text, a fork included: a fork is a new session that holds the parent's history but
// not this node's own earlier turns (a first reply that was cancelled leaves
// some), so those travel as text.
func buildPrompt(req llm.Request) (string, error) {
	conv := req.Conversation
	if len(conv) == 0 || conv[len(conv)-1].Role != llm.RoleUser {
		return "", errNoUserMessage
	}
	last := messageText(conv[len(conv)-1])
	if last == "" {
		return "", errNoUserMessage
	}
	if len(conv) == 1 {
		return last, nil
	}
	return flatten(conv[:len(conv)-1], last), nil
}

// flatten writes earlier messages as role-labelled plain text, then the new
// message. Claude reads it as one prompt, so a node that started on another
// provider keeps its history.
func flatten(earlier llm.Conversation, newest string) string {
	var b strings.Builder
	// The tags mark where the history ends, so text inside a message that
	// imitates a "New message" heading is harder to pass off as the real one.
	b.WriteString("Earlier conversation:\n<earlier_conversation>\n")
	for _, m := range earlier {
		label := "User"
		if m.Role == llm.RoleAssistant {
			label = "Assistant"
		}
		text := messageText(m)
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n\n", label, text)
	}
	b.WriteString("</earlier_conversation>\n\nNew message from the user:\n")
	b.WriteString(newest)
	return b.String()
}

// messageText joins a message's text blocks. Tool calls and results are
// written as short bracketed notes so the flattened history still makes sense.
// Reasoning blocks are dropped.
func messageText(m llm.Message) string {
	var parts []string
	for _, b := range m.Blocks {
		switch b.Kind {
		case llm.BlockText:
			parts = append(parts, b.Text)
		case llm.BlockToolUse:
			parts = append(parts, fmt.Sprintf("[called tool %s with %s]", b.ToolName, b.Input))
		case llm.BlockToolResult:
			parts = append(parts, fmt.Sprintf("[tool result: %s]", b.Text))
		default:
			// reasoning blocks are not replayed into the prompt
		}
	}
	return strings.Join(parts, "\n")
}

// removedVariables are taken out of the child's environment so Claude Code
// uses the owner's subscription login and never an API key or another cloud.
// An API key in the environment would silently move billing to the API.
var removedVariables = []string{
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_AUTH_TOKEN",
	"OPENAI_API_KEY",
	"GEMINI_API_KEY",
	"GOOGLE_API_KEY",
	"CODEX_API_KEY",
	"CLAUDE_CODE_USE_BEDROCK",
	"CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_USE_FOUNDRY",
}

// cleanEnv returns the current environment without the removed variables.
//
// This is the one place Arbor's app code reads the environment, and it reads
// it only to REMOVE variables. It never looks up a key to use. Everything
// else (PATH, HOME, the login's own settings) passes through unchanged.
func cleanEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !isRemoved(kv) {
			env = append(env, kv)
		}
	}
	return env
}

// isRemoved is true for a "NAME=value" entry whose name is a removed variable.
func isRemoved(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	for _, r := range removedVariables {
		if name == r {
			return true
		}
	}
	return false
}

// envFor is the environment for one call: the child-session one for a request
// that asks for it (an agent fold), else the plain one.
//
// A fork also gets the owner's Code Mode setting: Claude Code will not resume
// a session started in Code Mode in a run where Code Mode is off, and
// --setting-sources "" keeps the owner's settings file (where Code Mode is
// usually turned on) from loading. Only that one setting is passed.
func envFor(req llm.Request) []string {
	env := cleanEnv()
	if req.ChildEnv {
		env = keys.ChildEnviron()
	}
	if modeOf(req) == modeFork {
		if v := codeModeSetting(req); v != "" {
			env = append(withoutVar(env, codeModeVar), codeModeVar+"="+v)
		}
	}
	return keys.WithoutTmux(env)
}

// codeModeSettings is the --settings value that turns Code Mode on for a
// fork: an env block with only the Code Mode key, "" when the owner has Code
// Mode off. claude -p takes Code Mode only from the env block of --settings
// (the variable alone is not enough), and
// --setting-sources "" still keeps the owner's own settings files out.
func codeModeSettings(req llm.Request) string {
	v := codeModeSetting(req)
	if v == "" {
		return ""
	}
	data, err := json.Marshal(map[string]map[string]string{"env": {codeModeVar: v}})
	if err != nil {
		return ""
	}
	return string(data)
}

// codeModeVar is the variable that turns on Claude Code's Code Mode.
const codeModeVar = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE"

// codeModeSetting reads Code Mode for a copy of the agent's session: the
// agent's own value when it was started with one (req.CodeMode, from its
// environment settings), else the way Claude Code would for the owner's own
// sessions: Arbor's own environment first, then the "env" block of the
// owner's user settings (settings.json in CLAUDE_CONFIG_DIR, or ~/.claude).
// "" when it is not set anywhere.
func codeModeSetting(req llm.Request) string {
	if req.CodeMode != "" {
		return req.CodeMode
	}
	if v := os.Getenv(codeModeVar); v != "" {
		return v
	}
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return ""
	}
	var s struct {
		Env map[string]any `json:"env"`
	}
	if json.Unmarshal(data, &s) != nil {
		return ""
	}
	switch v := s.Env[codeModeVar].(type) {
	case string:
		return v
	case bool, float64:
		return fmt.Sprint(v)
	}
	return ""
}

// withoutVar drops every "name=..." entry.
func withoutVar(env []string, name string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if n, _, _ := strings.Cut(kv, "="); n != name {
			out = append(out, kv)
		}
	}
	return out
}
