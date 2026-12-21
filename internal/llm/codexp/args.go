package codexp

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
)

// mode says how a call relates to Codex's saved threads (Codex calls a
// session a "thread").
type mode int

const (
	// modeNew starts a fresh thread with the whole conversation flattened
	// into the prompt.
	modeNew mode = iota
	// modeResume continues a thread: only the newest message is sent.
	modeResume
	// modeFork continues a copy of another thread (a branch's first turn).
	modeFork
	// modeOneShot is a single call that saves nothing (`--ephemeral`).
	modeOneShot
)

// modeOf picks the mode for a request. OneShot wins over everything, then a
// Session to resume, then a thread to fork.
func modeOf(req llm.Request) mode {
	switch {
	case req.OneShot:
		return modeOneShot
	case req.Session != "":
		return modeResume
	case req.ForkFrom != "":
		return modeFork
	}
	return modeNew
}

// buildArgs returns the command line (without the program name) for a request.
//
//	exec [resume ID | fork ID]   the subcommand; the id is never "--last"
//	--json                       one JSON event per line on stdout
//	--skip-git-repo-check        Arbor's folder need not be a repository
//	--ignore-user-config         leave out the owner's config.toml, AGENTS.md
//	                             and plugins (a quieter, cheaper prompt; the
//	                             login still works)
//	-m MODEL                     the model
//	-c model_reasoning_effort=E  the effort, when one is set
//	-c sandbox_mode="read-only"  the model may look but never change anything
//	--ephemeral                  leave no saved thread (one-shot calls)
//	-                            the prompt arrives on standard input
func (p *Provider) buildArgs(req llm.Request) []string {
	m := modeOf(req)
	args := []string{"exec"}
	switch m {
	case modeResume:
		args = append(args, "resume")
	case modeFork:
		if req.Dir != "" {
			args = append(args, "-C", req.Dir) // an exec option: it must come before "fork"
		}
		args = append(args, "fork")
	default:
		// a new or one-shot run adds no subcommand word
	}
	args = append(args,
		"--json",
		"--skip-git-repo-check",
		"--ignore-user-config",
		"-m", p.model,
	)
	if p.effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+p.effort)
	}
	args = append(args, "-c", `sandbox_mode="read-only"`)
	if m == modeOneShot {
		args = append(args, "--ephemeral")
	}
	switch m {
	case modeResume:
		args = append(args, req.Session)
	case modeFork:
		args = append(args, req.ForkFrom)
	default:
		// a new or one-shot run has no session id to pass
	}
	// The prompt is not an argument: "-" tells Codex to read it from standard
	// input. A command line has a size limit and a long flattened history can
	// pass it; stdin has none, and text starting with a dash cannot be
	// mistaken for a flag there.
	return append(args, "-")
}

// errNoUserMessage is returned when the conversation does not end with a
// user message, so there is nothing new to send.
var errNoUserMessage = errors.New("codex: the conversation has no new user message to send")

// buildPrompt returns the text to send on standard input. With a thread to
// resume, Codex already has the history (and Arbor's instructions from the
// first turn), so only the newest user message goes. Otherwise the system
// prompt and the whole conversation are flattened into one text, a fork
// included: a fork holds the parent's history but not this node's own earlier
// turns, and it needs this node's instructions.
func buildPrompt(req llm.Request) (string, error) {
	conv := req.Conversation
	if len(conv) == 0 || conv[len(conv)-1].Role != llm.RoleUser {
		return "", errNoUserMessage
	}
	last := messageText(conv[len(conv)-1])
	if last == "" {
		return "", errNoUserMessage
	}
	if modeOf(req) == modeResume {
		return last, nil
	}
	return flatten(req.System, conv[:len(conv)-1], last), nil
}

// flatten writes the instructions, the earlier messages (role-labelled) and
// the new message as one plain text. Codex has no flag for a system prompt,
// so the instructions travel at the top of the first prompt of a thread.
func flatten(system string, earlier llm.Conversation, newest string) string {
	var b strings.Builder
	if system != "" {
		b.WriteString("<instructions>\n" + system + "\n</instructions>\n\n")
	}
	if len(earlier) == 0 {
		b.WriteString(newest)
		return b.String()
	}
	// The tags mark where the history ends, so text inside a message that
	// imitates a "New message" heading is harder to pass off as the real one.
	b.WriteString("Earlier conversation:\n<earlier_conversation>\n")
	for _, m := range earlier {
		label := "User"
		if m.Role == llm.RoleAssistant {
			label = "Assistant"
		}
		if text := messageText(m); text != "" {
			fmt.Fprintf(&b, "%s: %s\n\n", label, text)
		}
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

// removedVariables are taken out of the child's environment so Codex uses the
// owner's ChatGPT login and never an API key. CODEX_API_KEY is the one that
// really matters: Codex prefers it over the login and bills the API. The
// others are removed as Arbor's rule for every program it starts.
var removedVariables = []string{
	"OPENAI_API_KEY",
	"CODEX_API_KEY",
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_AUTH_TOKEN",
	"GEMINI_API_KEY",
	"GOOGLE_API_KEY",
	"CLAUDE_CODE_USE_BEDROCK",
	"CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_USE_FOUNDRY",
}

// cleanEnv returns the current environment without the removed variables.
//
// This is a place where Arbor's app code reads the environment, and it reads
// it only to REMOVE variables. It never looks up a key to use. Everything
// else (PATH, HOME, CODEX_HOME) passes through unchanged.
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
func envFor(req llm.Request) []string {
	if req.ChildEnv {
		return keys.WithoutTmux(keys.ChildEnviron())
	}
	return keys.WithoutTmux(cleanEnv())
}
