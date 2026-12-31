package tmuxdesk

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/usagehook"
)

// validName is what a session name must look like after sanitizing: it starts
// with a letter or digit (so it cannot be mistaken for a flag) and is at most
// 41 characters of letters, digits, underscores and dashes.
var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,40}$`)

// ProjectOption is the tmux session option Arbor sets on every session it
// starts for a project: its value is the project id. tmux keeps it however
// the agent's process moves and however Arbor restarts.
const ProjectOption = "@arbor-project"

// projectIDPattern is what a project id must look like to be written there.
var projectIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// UsableProjectID reports whether id can be written as a session's project
// tag (StartOptions.ProjectID).
func UsableProjectID(id string) bool { return projectIDPattern.MatchString(id) }

// safeWord is a value for --effort or --name: letters, digits, dot,
// underscore and dash, not starting with a dash or dot.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// envProgram is the env program by absolute path. The new session runs
// with the tmux server's PATH, not Arbor's, so a bare "env" is not safe to
// rely on; the stripping of the key variables depends on it.
const envProgram = "/usr/bin/env"

// extraEnvName is the only shape of variable name ExtraEnv accepts.
var extraEnvName = regexp.MustCompile(`^ARBOR_[A-Z0-9_]+$`)

// Program names for StartOptions.Program.
const (
	// ProgramClaude is Claude Code, the default.
	ProgramClaude = "claude"
	// ProgramCodex is the Codex CLI.
	ProgramCodex    = "codex"
	ProgramOpenCode = "opencode"
)

// maxClashSuffix is how far the "-2", "-3" suffix search goes before giving up.
const maxClashSuffix = 99

// StartOptions says what agent to start and where.
type StartOptions struct {
	// Program is what runs in the session: ProgramClaude (the default when
	// empty) or ProgramCodex. Each has its own flags; fields that only fit
	// the other program are refused rather than ignored.
	Program string
	// Name is the wanted session name. Empty means the folder name of Dir.
	Name  string
	Asked string
	// Dir is the folder the agent works in. It must exist, and is made
	// absolute. It may not contain "#" (see checkStartOptions).
	Dir string
	// Args are extra arguments for claude. Only a short list of harmless
	// flags is allowed: --verbose, --effort LEVEL, --name NAME and --add-dir
	// PATH. Anything permission related goes through Permission and
	// SkipPermissions instead.
	Args []string
	// ExtraFlags are the owner's own words for claude, passed after every flag
	// Arbor sets and before --resume or the first message, each as one
	// argument (never through a shell). Claude only; the flags Arbor controls
	// are refused (CheckExtraFlags). The picker's "Command" line sets them and
	// the agent's record keeps them for every start again.
	ExtraFlags []string
	// PromptFile, when set, is passed as --append-system-prompt-file. Claude
	// only: the Codex CLI has no such flag, so a Codex agent's prompt has to
	// be given as its first message, which Start cannot do. Start refuses a
	// PromptFile for Codex instead of dropping it silently.
	PromptFile string
	// Effort is the reasoning effort for a program other than Claude Code,
	// passed as its row's effort flag (Codex: -c model_reasoning_effort=<Effort>).
	// (For Claude, use "--effort" in Args.)
	Effort string
	// Sandbox, Codex only, is passed as --sandbox: read-only,
	// workspace-write, or danger-full-access (which needs SkipPermissions).
	Sandbox string
	// SkipPermissions passes --dangerously-skip-permissions (Claude) or
	// --dangerously-bypass-approvals-and-sandbox (Codex). Only set it
	// when the owner asked for it; it lets the agent run without asking.
	SkipPermissions bool
	// Permission, when set, is passed as --permission-mode. It must be one of
	// Claude Code's modes except bypassPermissions.
	Permission string
	// Model, when set, is passed as --model.
	Model string
	// ExtraEnv are variables the agent starts with, given to it as NAME=value
	// words after "env -u ...". Only names of the form ARBOR_NAME (capitals,
	// digits and underscores) are accepted, and a value may not hold a
	// newline. It exists so Arbor can mark an agent (for example with the
	// path of its lead prompt) for a hook of the owner's to find.
	ExtraEnv map[string]string
	// ProjectID, when set, is written to the new session as the tmux option
	// @arbor-project (StartRecorded and RestoreRecorded), so a later Arbor
	// knows which project the agent was started for.
	ProjectID string
	// Fork, when set, starts the agent as a fork of another conversation (an
	// agent branch) instead of a fresh one. It has its own field
	// because the flags it needs are not on the Args allow-list.
	Fork *ForkOptions
	// NameAsSession, Claude only, names the conversation after the tmux session
	// the agent lands in (--name SESSION), put in once the session name is
	// settled: a plain name that is taken becomes name-2, and the conversation
	// is called name-2 too. A Codex start ignores it.
	NameAsSession bool
	// Resume, when set, starts the agent by continuing its own earlier session
	// (a paused agent coming back), not a copy of it: Claude
	// `claude --resume <Resume>`, Codex `codex resume <Resume> -C <Dir>
	// --no-daemon`. It is the session or thread id, and may not be combined
	// with Fork or a prompt file. Like a fork it starts without the
	// child-session variables.
	Resume string
	// SessionID, Claude only, is the id of the NEW conversation the agent
	// starts (claude --session-id ID): Arbor knows the conversation from the
	// start instead of learning it from the next look at the agents. A
	// lowercase UUID (NewSessionID makes one); not with Resume or Fork.
	SessionID string
	// Again, for RestoreRecorded only, is the session name Arbor recorded for
	// the agent when it is going back to its plain name (Name). Name is then
	// used only when no session has it; Again is tried second, and may reuse
	// a provable leftover shell. Empty means Name is the recorded name. It is
	// sanitized and checked like Name.
	Again string
	// NoLeftover, for RestoreRecorded only, never takes over a shell found
	// under the agent's name (Leftover): the agent's own pane was stopped by
	// Arbor in this tmux server (a w pause, a :restart), so any pane left in
	// that session is one the owner opened, never a restart's leftover. The
	// agent starts in a session of its own instead (name-2, ...). A shell a
	// stopped wrapped agent left in its own marked pane is still reused.
	NoLeftover bool
	Taken      func(name string) bool
	SeriesOf   string
	// unset are extra variable names to remove from the agent's environment
	// (set by Start from the tmux server's own environment).
	unset          []string
	openCodeConfig string
	mcp            *mcpGiven
}

// ForkOptions starts an agent that continues a copy of an existing session.
// Claude: `claude ... --resume <From> --fork-session <Instruction>`. Codex:
// `codex fork <From> -C <Dir> --no-daemon ... <Instruction>`. Fork agents also
// get the child-session environment (see childEnvNames).
type ForkOptions struct {
	// From is the parent's session id (Claude) or thread id (Codex).
	From string
	// Instruction is the child's first message.
	Instruction string
	Pane        string
	Still       func() string
	Worktree    string
	Ref         string
	Runs        string
}

var (
	copyNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	copyRefRe  = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
)

func checkCopyWorktree(k programs.Kind, f *ForkOptions) error {
	switch {
	case f.Instruction != "":
		return fmt.Errorf("a copy of a %s session starts with no message: its first one is typed once its folder is checked", k.Name)
	case !copyNameRe.MatchString(f.Worktree):
		return fmt.Errorf("%q is not a name for a %s worktree", f.Worktree, k.Name)
	case !copyRefRe.MatchString(f.Ref):
		return fmt.Errorf("%q is not a commit a %s worktree can start from", f.Ref, k.Name)
	}
	return nil
}

// maxInstruction is the longest instruction a fork accepts.
const maxInstruction = 4000

// CheckInstruction validates (and trims) the instruction of a fork, so a caller
// can refuse it before doing any work.
func CheckInstruction(instruction string) (string, error) {
	f := ForkOptions{From: "x", Instruction: instruction}
	o := StartOptions{Fork: &f}
	if err := checkFork(&o); err != nil {
		return "", err
	}
	return f.Instruction, nil
}

func checkInstructionText(instruction string) (string, error) {
	instruction = strings.TrimSpace(instruction)
	switch {
	case instruction == "":
		return "", fmt.Errorf("a forked agent needs an instruction")
	case len(instruction) > maxInstruction:
		return "", fmt.Errorf("the instruction is longer than %d characters", maxInstruction)
	case strings.ContainsRune(instruction, 0):
		return "", fmt.Errorf("the instruction has a NUL character")
	}
	return instruction, nil
}

func CheckTypedInstruction(program, instruction string) (string, error) {
	instruction, err := checkInstructionText(instruction)
	if err != nil {
		return "", err
	}
	if why := textProblem(programs.ByProgram(program), instruction); why != "" {
		return "", errors.New("the instruction " + why)
	}
	if e := TooLong(program, instruction); e != nil {
		return "", e
	}
	return instruction, nil
}

// checkFork validates the fork options.
func checkFork(o *StartOptions) error {
	f := o.Fork
	if f == nil {
		return nil
	}
	if !safeWord.MatchString(f.From) {
		return fmt.Errorf("session id %q is not usable for a fork", f.From)
	}
	if k := startKind(o.Program); k.MakesCopyWorktree() {
		return checkCopyWorktree(k, f)
	}
	instruction, err := checkInstructionText(f.Instruction)
	if err != nil {
		return err
	}
	if f.Instruction = instruction; strings.HasPrefix(instruction, "-") {
		return fmt.Errorf("the instruction can't start with a dash (the program would read it as a flag)")
	}
	if o.PromptFile != "" && startKind(o.Program).FirstPrompt != programs.PromptConfig {
		return fmt.Errorf("a forked agent keeps its parent's prompt; a prompt file is not allowed")
	}
	return nil
}

// childEnv reports whether the agent starts without the child-session
// variables (a fork or a resume).
func (o StartOptions) childEnv() bool {
	return o.Fork != nil || o.Resume != ""
}

// uuidForm is the shape of a conversation id Arbor gives with --session-id.
var uuidForm = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// NewSessionID is a new random conversation id (a version 4 UUID), for
// StartOptions.SessionID.
func NewSessionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // the RFC 4122 variant
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

var openCodeSessionForm = regexp.MustCompile(`^ses_[0-9A-Za-z]{26}$`)

const openCodeSessionLetters = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func NewOpenCodeSessionID() (string, error) {
	b := make([]byte, 26)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = openCodeSessionLetters[int(c)%len(openCodeSessionLetters)]
	}
	return "ses_" + string(out), nil
}

func OpenCodeSessionID(id string) bool { return openCodeSessionForm.MatchString(id) }

func NamedSessionID(k programs.Kind, id string) bool {
	switch {
	case !k.Learns(programs.ConversationNamed):
		return false
	case k.IsOpenCode():
		return OpenCodeSessionID(id)
	}
	return uuidForm.MatchString(id)
}

func NewNamedSessionID(k programs.Kind) (string, error) {
	switch {
	case !k.Learns(programs.ConversationNamed):
		return "", fmt.Errorf("Arbor doesn't name %s sessions", k.Name)
	case k.IsOpenCode():
		return NewOpenCodeSessionID()
	}
	return NewSessionID()
}

func namedSession(o StartOptions) string {
	if !startKind(o.Program).Learns(programs.ConversationNamed) {
		return ""
	}
	if o.Resume != "" {
		return o.Resume
	}
	return o.SessionID
}

// checkSessionID validates the new conversation's id.
func checkSessionID(o *StartOptions) error {
	switch {
	case o.SessionID == "":
		return nil
	case o.Resume == "" && NamedSessionID(startKind(o.Program), o.SessionID):
		return nil
	case o.Program == ProgramCodex:
		return fmt.Errorf("a conversation id can only be given to Claude Code")
	case o.Resume != "" || o.Fork != nil:
		return fmt.Errorf("a new conversation's id can't go with a resume or a fork")
	case !uuidForm.MatchString(o.SessionID):
		return fmt.Errorf("conversation id %q is not a UUID", o.SessionID)
	}
	return nil
}

// checkResume validates the resume option.
func checkResume(o *StartOptions) error {
	if o.Resume == "" {
		return nil
	}
	switch {
	case !safeWord.MatchString(o.Resume):
		return fmt.Errorf("session id %q is not usable for a resume", o.Resume)
	case o.Fork != nil:
		return fmt.Errorf("an agent is either resumed or forked, not both")
	}
	// A prompt file is allowed on a resume: the appended prompt is not kept in
	// the conversation, so a resumed agent gets it again (Arbor's project
	// brief lines rely on this).
	return nil
}

// sessionPlumbing are the variables that tie a program to the Claude Code
// session it was started from: a fork, a resume or a brief starts without them
// (childEnvNames), and an environment setting on the Command line can't set
// them (checkEnvWord).
var sessionPlumbing = []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_ENTRYPOINT",
	"CLAUDE_CODE_SSE_PORT", "CLAUDE_CODE_EXECPATH", "CLAUDE_CODE_MESSAGING_SOCKET"}

// keyEnv is Arbor's own environment as a program of row l gets it when Arbor
// runs the program itself, outside a pane (the copy of an OpenCode session
// for a branch): whole when the row keeps the person's keys
// (programs.Launch.KeepsKeys), else without the key variables its start
// removes (keyVariables and the row's StripEnv).
func keyEnv(l programs.Launch) []string {
	if l.KeepsKeys {
		return os.Environ()
	}
	return keys.Environ(func(name string) bool { return slices.Contains(l.StripEnv, name) })
}

// childEnvNames are the variables a child session must not inherit: the ones
// in Arbor's own environment that keys.ChildStripped names, plus the common
// ones (the new session also inherits the tmux server's environment, which
// Arbor cannot list).
func childEnvNames() []string {
	set := map[string]bool{}
	for _, name := range sessionPlumbing {
		set[name] = true
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if keys.ChildStripped(name) {
			set[name] = true
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// SanitizeName makes a wanted name safe for tmux the way the owner's
// claude-in-tmux function does: a dot or colon becomes a dash (tmux itself
// would not accept them). Spaces become dashes too, so a folder called
// "my project" still works. The result may still be invalid; Start checks it.
func SanitizeName(name string) string {
	name = strings.TrimSpace(name)
	return strings.Map(func(r rune) rune {
		if r == '.' || r == ':' || r == ' ' {
			return '-'
		}
		return r
	}, name)
}

// ValidName reports whether name is an acceptable session name for Start.
func ValidName(name string) bool { return validName.MatchString(name) }

// Start creates a new detached tmux session running claude (or codex, see
// StartOptions.Program) and returns the
// session's final name (a "-2", "-3" suffix is added when the name is taken).
// It never attaches: the caller decides whether to jump in afterwards.
func (d *Desk) Start(ctx context.Context, o StartOptions) (string, error) {
	name, err := checkStartOptions(&o)
	if err != nil {
		return "", err
	}
	program, written, err := d.programFor(ctx, &o)
	if err != nil {
		return "", err
	}
	name, nothing, err := d.startChecked(ctx, o, name, program)
	if nothing {
		dropNewSettings(written)
	}
	return name, err
}

func (d *Desk) startChecked(outer context.Context, o StartOptions, name, program string) (string, bool, error) {
	// One time limit covers all the tmux calls below.
	ctx, cancel := context.WithTimeout(outer, d.StartTimeout)
	defer cancel()

	name, err := d.freeName(ctx, name, o.Taken, o.SeriesOf)
	if err != nil {
		return "", true, err
	}
	if o.childEnv() {
		o.unset = d.serverEnvStrip(ctx)
	}
	if o, err = d.besideOwnersOpenCode(ctx, o, program); err != nil {
		return "", true, err
	}
	copied, err := d.copyForFork(outer, program, o)
	if err != nil {
		return "", true, err
	}
	if copied {
		ctx, cancel = context.WithTimeout(outer, d.StartTimeout)
		defer cancel()
	}
	o = d.withOwnEvents(ctx, d.withMail(o, name), name, program)
	args := startArgs(name, program, o)
	record, watch := startMCPPrint(o, args) != "", o.helpersHeld().sideloaded()
	call := args
	if record || watch {
		// The record goes on the pane the start made, named by the id tmux
		// prints: a hook in the owner's tmux.conf may split a new window, so
		// the session's active pane need not be the agent's.
		call = append([]string{args[0], args[1], "-P", "-F", "#{pane_id}"}, args[2:]...)
	}
	out, err := d.tmux(ctx, d.StartTimeout, call...)
	if err != nil {
		nothing := StartedNothing(newSessionAnswer(err, out))
		if nothing && copied {
			err = d.dropCopy(outer, program, o, err)
		}
		if again, ok := o.linesRefused(ctx, newSessionAnswer(err, out)); ok {
			return d.startChecked(outer, again, name, program)
		}
		return "", nothing, startError(o, err)
	}
	pane := strings.TrimSpace(out)
	d.watchHelpers(o, pane)
	if record && paneIDRe.MatchString(pane) {
		d.setMCPOption(ctx, pane, o, args) // which list of Arbor's MCP servers it got (mcp.go)
	}
	return name, false, nil
}

// lookProgram finds the absolute path of the program that Start runs.
func (d *Desk) lookProgram(program string) (string, error) {
	k := programs.ByProgram(program)
	bin := k.Program
	switch {
	case k.IsClaudeCode():
		bin = d.ClaudeBin
	case k.IsCodex():
		bin = d.CodexBin
	case k.IsOpenCode():
		bin = d.OpenCodeBin
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%s was not found: %w", program, err)
	}
	return path, nil
}

func (d *Desk) FindProgram(program string) (string, error) { return d.lookProgram(program) }

type startUncertain struct{ err error }

func (u *startUncertain) Error() string { return u.err.Error() }

func (u *startUncertain) Unwrap() error { return u.err }

var ErrConversationRuns = errors.New("running right now")

func StartMayHaveRun(err error) bool {
	var u *startUncertain
	return errors.As(err, &u) || StartUnsure(err)
}

// startedNothingErr marks an error a start returned before it sent any
// command that could start the program, or one tmux itself answered as a
// refusal of the new session (StartedNothing).
type startedNothingErr struct{ err error }

func (e *startedNothingErr) Error() string { return e.err.Error() }

func (e *startedNothingErr) Unwrap() error { return e.err }

// NothingStarted marks err as the answer of a start that provably started
// nothing (StartedNothing); nil stays nil.
func NothingStarted(err error) error {
	if err == nil || StartedNothing(err) {
		return err
	}
	return &startedNothingErr{err}
}

// StartedNothing reports whether err is the answer of a start that provably
// started nothing (NothingStarted). Every other error, one this package
// could not classify too, is a start that may have run.
func StartedNothing(err error) bool {
	var n *startedNothingErr
	return errors.As(err, &n)
}

// newSessionAnswer is the error of a start whose tmux new-session failed
// with err after printing out: one that may have run when tmux did not
// answer in time or was killed (uncertainStart); one that started nothing
// when tmux is not there, or when it answered with an exit code of its own
// and printed nothing (tmux prints the new pane even when a hook in the
// person's tmux config fails after the session and its program started);
// and else unclassified, so one that may have run.
func newSessionAnswer(err error, out string) error {
	if u := uncertainStart(err); StartMayHaveRun(u) {
		return u
	}
	var e *Error
	if !errors.As(err, &e) {
		return err
	}
	if errors.Is(e.Cause, exec.ErrNotFound) || errors.Is(e.Cause, os.ErrNotExist) || !e.TimedOut && exitCode(e.Cause) >= 0 && strings.TrimSpace(out) == "" {
		return NothingStarted(err)
	}
	return err
}

func uncertainStart(err error) error {
	var e *Error
	if !errors.As(err, &e) || errors.Is(e.Cause, exec.ErrNotFound) || errors.Is(e.Cause, os.ErrNotExist) {
		return err
	}
	if e.TimedOut || exitCode(e.Cause) < 0 {
		return &startUncertain{err}
	}
	return err
}

func (d *Desk) programOf(o *StartOptions) (string, error) {
	path, _, err := d.programWritten(o)
	return path, err
}

func (d *Desk) programWritten(o *StartOptions) (string, string, error) {
	path, err := d.lookProgram(o.Program)
	if err != nil {
		return "", "", err
	}
	d.prepareMCP(o)
	d.prepareHelpers(o, path)
	written, err := d.writeOpenCodeConfig(o)
	return path, written, err
}

func startError(o StartOptions, err error) error {
	if o.openCodeConfig != "" && o.PromptFile != "" && strings.Contains(err.Error(), "unknown option") {
		return fmt.Errorf("an OpenCode agent from an identity needs tmux 3.2 or later, which can hand a session its own variables (new-session -e); update tmux or start it without an identity: %w", err)
	}
	if o.openCodeConfig != "" && o.Model == "" && len(o.mcpOpenCode()) == 0 && strings.Contains(err.Error(), "unknown option") {
		return fmt.Errorf("an OpenCode agent with your workers as its own subagents needs tmux 3.2 or later, which can hand a session its own variables (new-session -e); update tmux or delete the workers that fit OpenCode: %w", err)
	}
	if o.openCodeConfig != "" && o.Model == "" && strings.Contains(err.Error(), "unknown option") {
		return fmt.Errorf("an OpenCode agent handed Arbor's MCP servers needs tmux 3.2 or later, which can hand a session its own variables (new-session -e); update tmux or turn Arbor's servers off for this project: %w", err)
	}
	if o.openCodeConfig != "" && strings.Contains(err.Error(), "unknown option") {
		return fmt.Errorf("an OpenCode agent with a model needs tmux 3.2 or later, which can hand a session its own variables (new-session -e); update tmux or start it without a model: %w", err)
	}
	return err
}

func (d *Desk) writeOpenCodeConfig(o *StartOptions) (string, error) {
	l := startKind(o.Program).Launch()
	if l.ModelConfigEnv == "" || o.Model == "" && o.PromptFile == "" && len(o.mcpOpenCode()) == 0 && len(o.helperOpenCode()) == 0 {
		return "", nil
	}
	dir := d.OpenCodeConfigDir
	if (dir == "" || !filepath.IsAbs(dir)) && o.Model == "" && o.PromptFile == "" {
		if len(o.mcpOpenCode()) > 0 {
			noteMCP("OpenCode was handed none of Arbor's MCP servers: Arbor's folder for OpenCode settings is not known")
		}
		if len(o.helperOpenCode()) > 0 {
			noteHelpers("OpenCode starts without your workers as its own subagents: Arbor's folder for OpenCode settings is not known")
		}
		o.mcp = nil
		return "", nil
	}
	if dir == "" || !filepath.IsAbs(dir) {
		what := "the model can't be set"
		if o.PromptFile != "" {
			what = "the identity can't be given"
		}
		return "", fmt.Errorf("Arbor's folder for OpenCode settings is not known, so %s", what)
	}
	settings := map[string]any{}
	if o.Model != "" {
		settings["model"] = o.Model
	}
	if o.PromptFile != "" {
		if l.PromptConfigKey == "" {
			return "", fmt.Errorf("Arbor knows no setting of %s for an identity's prompt", startKind(o.Program).Name)
		}
		if err := checkInstructionPath(o.PromptFile); err != nil {
			return "", err
		}
		settings[l.PromptConfigKey] = []string{o.PromptFile}
	}
	if mcp := o.mcpOpenCode(); len(mcp) > 0 {
		settings["mcp"] = mcp
	}
	if agents := o.helperOpenCode(); len(agents) > 0 {
		settings[l.Helpers.Key] = agents
	}
	path, fresh, err := writeSettingsFile(dir, settings)
	if err != nil {
		return "", err
	}
	o.openCodeConfig = path
	if fresh {
		return path, nil
	}
	return "", nil
}

func writeSettingsFile(dir string, settings map[string]any) (path string, fresh bool, err error) {
	data, err := json.Marshal(settings)
	if err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, fmt.Errorf("the OpenCode settings folder can't be made: %w", err)
	}
	sum := sha256.Sum256(data)
	path = filepath.Join(dir, hex.EncodeToString(sum[:8])+".json")
	tmp, err := os.CreateTemp(dir, ".model-*")
	if err != nil {
		return "", false, fmt.Errorf("the OpenCode settings file can't be written: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	_, statErr := os.Lstat(path)
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return "", false, fmt.Errorf("the OpenCode settings file can't be written: %w", err)
	}
	return path, errors.Is(statErr, os.ErrNotExist), nil
}

func dropNewSettings(written string) {
	if filepath.IsAbs(written) {
		_ = os.Remove(written)
	}
}

func checkInstructionPath(path string) error {
	base := filepath.Base(path)
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\n\r") || strings.ContainsAny(base, "*?[]{}\\") || strings.HasPrefix(base, "!") {
		return fmt.Errorf("the identity's prompt file %s can't be named in OpenCode's settings: OpenCode reads a file name with *, ?, [, ], {, } or \\ in it, or one that starts with !, as a pattern", path)
	}
	return nil
}

func openCodeEnvArgs(l programs.Launch, o StartOptions) []string {
	switch {
	case l.ModelConfigEnv == "" || o.openCodeConfig == "":
		return nil
	case strings.HasPrefix(o.openCodeConfig, "{") && l.ConfigContentEnv != "":
		return []string{"-e", l.ConfigContentEnv + "=" + o.openCodeConfig}
	}
	return []string{"-e", l.ModelConfigEnv + "=" + o.openCodeConfig}
}

func (d *Desk) besideOwnersOpenCode(ctx context.Context, o StartOptions, programPath string) (StartOptions, error) {
	l := startKind(o.Program).Launch()
	if o.openCodeConfig == "" || strings.HasPrefix(o.openCodeConfig, "{") || l.ModelConfigEnv == "" || l.ConfigContentEnv == "" {
		return o, nil
	}
	own, err := d.ownersOpenCodeSettings(ctx, l)
	if err != nil && o.onlyLines(ctx) {
		noteLines(o.Name, bothSettingsSet(l))
		o.PromptFile = ""
		if o.bareOpenCode() {
			o.openCodeConfig = ""
			return o, nil
		}
	}
	if err != nil && o.Model == "" && o.PromptFile == "" && len(o.mcpOpenCode())+len(o.helperOpenCode()) > 0 {
		why := ": " + bothSettingsSet(l)
		if len(o.mcpOpenCode()) > 0 {
			noteMCP(startKind(o.Program).Name + " was handed none of Arbor's MCP servers" + why)
		}
		if len(o.helperOpenCode()) > 0 {
			noteHelpers(startKind(o.Program).Name + " starts without your workers as its own subagents" + why)
		}
		o.mcp, o.openCodeConfig = nil, ""
		return o, nil
	}
	if err != nil || !own {
		return o, err
	}
	data, err := os.ReadFile(o.openCodeConfig)
	if err != nil {
		return o, fmt.Errorf("the OpenCode settings file Arbor wrote can't be read: %w", err)
	}
	o.openCodeConfig = strings.TrimSpace(string(data))
	if len(o.helperOpenCode()) > 0 {
		fitted, left, err := fitOpenCode(o, programPath, data)
		if err != nil {
			return o, err
		}
		k := startKind(o.Program)
		saidLeft(k, left)
		rememberLeft(k, left)
		return fitted, nil
	}
	return o, nil
}

func (d *Desk) OpenCodeSettingsProblem(ctx context.Context) error {
	l := programs.ByID(programs.IDOpenCode).Launch()
	if l.ModelConfigEnv == "" || l.ConfigContentEnv == "" {
		return nil
	}
	_, err := d.ownersOpenCodeSettings(ctx, l)
	return err
}

func (d *Desk) ownersOpenCodeSettings(ctx context.Context, l programs.Launch) (bool, error) {
	own, err := d.serverEnvValue(ctx, l.ModelConfigEnv)
	if err != nil || own == "" {
		return false, err
	}
	inline, err := d.serverEnvValue(ctx, l.ConfigContentEnv)
	if err != nil {
		return true, err
	}
	if inline != "" {
		return true, fmt.Errorf("your tmux environment sets both %s and %s, and Arbor won't replace either of yours to give this OpenCode agent its model or identity: start it without them, or unset %s in tmux", l.ModelConfigEnv, l.ConfigContentEnv, l.ConfigContentEnv)
	}
	return true, nil
}

func (d *Desk) serverEnvValue(ctx context.Context, name string) (string, error) {
	out, err := d.tmux(ctx, d.Timeout, "show-environment", "-g", name)
	if err != nil {
		if strings.Contains(err.Error(), "unknown variable") {
			return "", nil
		}
		return os.Getenv(name), nil
	}
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), name+"="); ok {
			return v, nil
		}
	}
	return "", nil
}

// checkProgramFields refuses options that do not fit the chosen program.
// Each program has its own flags, so a field for the other one is an error
// (not silently ignored: the owner would think it took effect).
func checkProgramFields(o *StartOptions) error {
	switch o.Program {
	case "", ProgramClaude:
		o.Program = ProgramClaude
		if o.Effort != "" || o.Sandbox != "" {
			return fmt.Errorf("Effort and Sandbox are for Codex; for Claude use --effort in Args and Permission")
		}
		return nil
	case ProgramCodex:
		return checkCodexFields(o)
	case ProgramOpenCode:
		return checkOpenCodeFields(o)
	}
	if k := programs.ByProgram(o.Program); k.Limited() {
		return checkBasicFields(o, k)
	}
	return fmt.Errorf("program %q is not supported (claude or codex)", o.Program)
}

// checkCodexFields validates the options of a Codex agent.
func checkCodexFields(o *StartOptions) error {
	if o.PromptFile != "" {
		return fmt.Errorf("a Codex agent cannot take a prompt file: the Codex CLI has no system-prompt flag, so give the prompt as the first message")
	}
	if o.Permission != "" {
		return fmt.Errorf("Permission is for Claude; for Codex use Sandbox")
	}
	if len(o.Args) > 0 {
		return fmt.Errorf("extra Args are not supported for Codex")
	}
	if o.Effort != "" && !safeWord.MatchString(o.Effort) {
		return fmt.Errorf("effort %q is not a plain word", o.Effort)
	}
	if sandboxes := startKind(ProgramCodex).Launch().Sandboxes; o.Sandbox != "" && !slices.Contains(sandboxes, o.Sandbox) {
		return fmt.Errorf("sandbox %q is not allowed (%s)", o.Sandbox, strings.Join(sandboxes, ", "))
	}
	if o.Sandbox == "danger-full-access" && !o.SkipPermissions {
		return fmt.Errorf("sandbox danger-full-access needs SkipPermissions: it turns the sandbox off")
	}
	return nil
}

func checkOpenCodeFields(o *StartOptions) error {
	k := programs.ByProgram(ProgramOpenCode)
	switch {
	case o.Fork != nil && !k.Allows(programs.Branch):
		return errors.New(k.Rule(programs.Branch).Reason)
	case o.Fork != nil && (o.Resume != "" || !OpenCodeSessionID(o.Fork.From) || !OpenCodeSessionID(o.SessionID)):
		return fmt.Errorf("a branch of an OpenCode agent needs the session id of Arbor's it copies and a new one for the copy")
	case o.Resume != "" && o.SessionID != "":
		return fmt.Errorf("a new session's id can't go with a resume")
	case o.Resume != "" && !OpenCodeSessionID(o.Resume), o.SessionID != "" && !OpenCodeSessionID(o.SessionID):
		return fmt.Errorf("%q is not an OpenCode session id of Arbor's, so Arbor will not continue it", o.Resume+o.SessionID)
	case o.Permission != "" || len(o.Args) > 0 || len(o.ExtraFlags) > 0 || o.Effort != "" || o.Sandbox != "" || o.SkipPermissions:
		return fmt.Errorf("an OpenCode agent takes only a folder, a name, a model and its identity's prompt file")
	case o.Model == "":
		return nil
	}
	return CheckOpenCodeModel(o.Model)
}

func checkBasicFields(o *StartOptions, k programs.Kind) error {
	switch {
	case o.Fork != nil && !k.Allows(programs.Branch):
		return errors.New(k.Rule(programs.Branch).Reason)
	case o.Fork != nil && (o.Resume != "" || o.SessionID != "" || !NamedSessionID(k, o.Fork.From) || !paneIDRe.MatchString(o.Fork.Pane)):
		return fmt.Errorf("a branch of a %s agent needs the session id of Arbor's it copies and the pane of that agent, and %s names the copy itself", k.Name, k.Name)
	case o.Fork != nil && len(o.Args) > 0:
		return fmt.Errorf("a copied %s session keeps what it was started with, so it is given no identity prompt again", k.Name)
	case o.Resume != "" && k.Allows(programs.BringBack) && len(k.Launch().Resume) > 0 && !uuidForm.MatchString(o.Resume):
		return fmt.Errorf("%q is not a %s conversation id, so Arbor will not resume it", o.Resume, k.Name)
	case o.Resume != "" && !(k.Allows(programs.BringBack) && len(k.Launch().Resume) > 0):
		return errors.New(k.Rule(programs.BringBack).Reason)
	case o.SessionID != "" && !NamedSessionID(k, o.SessionID):
		return errors.New(k.Rule(programs.BringBack).Reason)
	case o.Resume != "" && o.SessionID != "":
		return fmt.Errorf("a new session's id can't go with a resume")
	case o.Resume != "" && len(o.Args) > 0 && k.FirstPrompt == programs.PromptArg:
		return fmt.Errorf("a resumed %s session keeps what it was started with, so it is given no identity prompt again", k.Name)
	case o.PromptFile != "" || o.Permission != "" || len(o.ExtraFlags) > 0 || o.Sandbox != "" || len(o.Args) > 1 || len(o.Args) == 1 && k.FirstPrompt != programs.PromptArg:
		return fmt.Errorf("a %s agent takes only a folder, a name, a model, an effort, the permissions choice and its identity's prompt", k.Name)
	case o.Model != "" && k.Launch().ModelFlag == "":
		return fmt.Errorf("Arbor knows no model flag for %s, so it starts on its own model", k.Name)
	case o.Effort != "" && !slices.Contains(k.Launch().Efforts, o.Effort):
		return fmt.Errorf("effort %q is not one of %s's levels Arbor knows", o.Effort, k.Name)
	case len(o.Args) == 1 && strings.TrimSpace(o.Args[0]) == "":
		return fmt.Errorf("the identity's prompt for a %s agent is empty", k.Name)
	case o.SkipPermissions && k.Launch().SkipFlag == "":
		return fmt.Errorf("%s has no flag Arbor knows for skipping its permission prompts, so Arbor can't start it that way", k.Name)
	}
	return nil
}

func CheckOpenCodeModel(model string) error {
	if strings.Contains(model, "#") {
		return fmt.Errorf("a #variant can't be set for an OpenCode agent yet: give the model alone")
	}
	if why := programs.ByProgram(ProgramOpenCode).CheckModel(model); why != "" {
		return errors.New(why)
	}
	return nil
}

// checkStartOptions validates the options, makes o.Dir absolute, and returns
// the sanitized name (the folder name when none was given).
func checkStartOptions(o *StartOptions) (string, error) {
	turn, err := takeFirstTurn(o)
	if err != nil {
		return "", err
	}
	name, err := checkOptions(o)
	if len(turn) > 0 {
		o.Args = slices.Concat(o.Args, turn)
	}
	return name, err
}

func checkOptions(o *StartOptions) (string, error) {
	if err := checkProgramFields(o); err != nil {
		return "", err
	}
	if o.Dir == "" {
		return "", fmt.Errorf("no folder given for the agent")
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return "", fmt.Errorf("folder %s: %w", o.Dir, err)
	}
	// tmux expands #(command) and #{...} formats in the value of -c, and
	// #(command) runs a shell command on the tmux server. A "#" is never
	// needed in a project folder here, so refuse it.
	if strings.Contains(dir, "#") {
		return "", fmt.Errorf("folder %s contains #, which tmux would expand", dir)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}
	o.Dir = dir

	name := o.Name
	if name == "" {
		name = filepath.Base(dir)
	}
	name = SanitizeName(name)
	if !ValidName(name) {
		return "", fmt.Errorf("%q is not a usable tmux session name (letters, digits, - and _, at most 41 characters, starting with a letter or digit)", name)
	}
	if o.Again != "" {
		o.Again = SanitizeName(o.Again)
		if !ValidName(o.Again) {
			return "", fmt.Errorf("%q is not a usable tmux session name", o.Again)
		}
	}
	if o.ProjectID != "" && !projectIDPattern.MatchString(o.ProjectID) {
		return "", fmt.Errorf("%q is not a usable project id for the session option", o.ProjectID)
	}
	if o.PromptFile != "" {
		// Made absolute here: claude starts in o.Dir, so a relative path
		// would mean something else to it than it does to Arbor.
		prompt, err := filepath.Abs(o.PromptFile)
		if err != nil {
			return "", fmt.Errorf("prompt file %s: %w", o.PromptFile, err)
		}
		o.PromptFile = prompt
		if info, err := os.Stat(o.PromptFile); err != nil || info.IsDir() {
			return "", fmt.Errorf("prompt file %s was not found", o.PromptFile)
		}
	}
	if o.Model != "" {
		if err := checkModelName(o.Model); err != nil {
			return "", err
		}
	}
	if o.Permission != "" && !slices.Contains(startKind(o.Program).Launch().Permissions, o.Permission) {
		return "", fmt.Errorf("permission mode %q is not allowed", o.Permission)
	}
	if programs.ByProgram(o.Program).FirstPrompt != programs.PromptArg {
		if err := checkArgs(o.Args); err != nil {
			return "", err
		}
	}
	if len(o.ExtraFlags) > 0 {
		if !startKind(o.Program).Launch().ExtraFlags {
			return "", fmt.Errorf("extra flags are for Claude Code agents only: %s", startKind(o.Program).Lacks(programs.ExtraFlags))
		}
		if err := CheckExtraFlags(o.ExtraFlags); err != nil {
			return "", err
		}
		if _, err := withEnvSettings(statusLineSettings(o.Dir), envOf(o.ExtraFlags)); err != nil {
			return "", fmt.Errorf("the environment settings can't be given to claude: %w", err)
		}
	}
	if err := checkExtraEnv(o.ExtraEnv); err != nil {
		return "", err
	}
	if err := checkFork(o); err != nil {
		return "", err
	}
	if err := checkSessionID(o); err != nil {
		return "", err
	}
	if err := checkResume(o); err != nil {
		return "", err
	}
	return name, nil
}

// checkExtraEnv refuses any variable that is not ARBOR_ plus capitals, digits
// and underscores, and any value with a newline. A value may hold "=": env
// splits NAME=value at the first one.
func checkExtraEnv(env map[string]string) error {
	for name, value := range env {
		if !extraEnvName.MatchString(name) {
			return fmt.Errorf("environment variable %q is not allowed (only ARBOR_ names)", name)
		}
		if strings.ContainsAny(value, "\n\r") {
			return fmt.Errorf("the value of %s may not hold a newline", name)
		}
	}
	return nil
}

// checkModelName refuses a model name the program could take for a flag, one
// with a space or a control character in it, and one too long to be a name.
func checkModelName(model string) error {
	if err := checkValue("model", model); err != nil {
		return err
	}
	if len(model) > programs.MaxModelName {
		return fmt.Errorf("a model name is at most %d characters", programs.MaxModelName)
	}
	for _, r := range model {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("model %q has a space or a control character in it", model)
		}
	}
	return nil
}

// checkValue refuses an empty value, or one that claude could take for a flag.
func checkValue(what, v string) error {
	if v == "" || strings.HasPrefix(v, "-") {
		return fmt.Errorf("%s %q is not allowed", what, v)
	}
	return nil
}

// checkArgs allows only a short list of flags, each with the kind of value it
// takes. Anything else is refused, including empty arguments, so nothing can
// change the permission mode, the settings or the allowed tools by this door.
func checkArgs(args []string) error {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--verbose":
			// no value
		case "--effort", "--name":
			i++
			if i >= len(args) || !safeWord.MatchString(args[i]) {
				return fmt.Errorf("%s needs a plain word as its value", args[i-1])
			}
		case "--add-dir":
			i++
			if i >= len(args) {
				return fmt.Errorf("--add-dir needs a folder")
			}
			if err := checkValue("--add-dir folder", args[i]); err != nil {
				return err
			}
		default:
			return fmt.Errorf("argument %q is not allowed", args[i])
		}
	}
	return nil
}

// freeName returns name, or name-2, name-3, ... for the first one that is not
// the name of an existing session or called taken. A name that is a numbered
// name of the series seriesOf (the start's name book numbered it) continues
// that series: exp-2 taken gives exp-3, and only when the series runs out does
// it go on from the whole name.
func (d *Desk) freeName(ctx context.Context, name string, taken func(string) bool, seriesOf string) (string, error) {
	free := func(candidate string) (bool, error) {
		held, err := d.hasSession(ctx, candidate)
		return !held && (taken == nil || !taken(candidate)), err
	}
	if ok, err := free(name); err != nil || ok {
		return name, err
	}
	if seriesOf != "" && name != seriesOf && PlainName(name) == seriesOf {
		number, _ := strconv.Atoi(name[len(seriesOf)+1:])
		for n := number + 1; n <= maxClashSuffix; n++ {
			candidate := seriesOf + "-" + strconv.Itoa(n)
			if !ValidName(candidate) {
				break
			}
			if ok, err := free(candidate); err != nil || ok {
				return candidate, err
			}
		}
	}
	for n := 2; n <= maxClashSuffix; n++ {
		candidate := name + "-" + strconv.Itoa(n)
		if !ValidName(candidate) {
			return "", fmt.Errorf("session name %q is taken and no short free name was found", name)
		}
		if ok, err := free(candidate); err != nil || ok {
			return candidate, err
		}
	}
	return "", fmt.Errorf("session name %q is taken by too many sessions", name)
}

// ErrNoServer is returned by Start when no tmux server is running. A server
// started by Start itself would load the owner's tmux configuration with no
// terminal, which can hang, so the owner starts the first one in their own
// terminal.
var ErrNoServer = errors.New("no tmux server is running; start one first (for example `tmux new -d`) so your tmux configuration loads in your own terminal, then try again")

// hasSession asks tmux whether a session with exactly this name exists. The
// "=" before the name means exact match; without it tmux would also accept a
// session whose name merely starts with it.
func (d *Desk) hasSession(ctx context.Context, name string) (bool, error) {
	_, err := d.tmux(ctx, d.Timeout, "has-session", "-t", "="+name)
	if err == nil {
		return true, nil
	}
	if noServer(err) {
		return false, ErrNoServer
	}
	if exitCode(err) == 1 { // tmux's "no such session"
		return false, nil
	}
	return false, err
}

// startArgs builds the tmux arguments that create the session. The agent
// (claude or codex) is started through /usr/bin/env with -u for every key variable, so
// that even a key sitting in the tmux server's own environment (which new
// sessions inherit) cannot reach claude. A row that keeps the person's keys
// (programs.Launch.KeepsKeys) gets no -u for them. env replaces itself with claude, so
// the pane's process id is claude's. Everything after "--" is the program and
// its arguments, run directly without a shell, so nothing needs quoting.
func startArgs(name, programPath string, o StartOptions) []string {
	k := startKind(o.Program)
	l := k.Launch()
	var turn []string
	o.Args, turn = splitFirstTurn(o)
	args := []string{"new-session", "-d", "-s", name}
	args = append(args, openCodeEnvArgs(l, o)...)
	if o.Dir != "" {
		args = append(args, "-c", o.Dir)
	}
	args = append(args, "--", envProgram)
	if !l.KeepsKeys {
		for _, key := range keyVariables {
			args = append(args, "-u", key)
		}
		for _, key := range l.StripEnv {
			args = append(args, "-u", key)
		}
	}
	if o.childEnv() {
		seen := map[string]bool{}
		for _, key := range append(childEnvNames(), o.unset...) {
			if !seen[key] {
				seen[key] = true
				args = append(args, "-u", key)
			}
		}
	}
	if l.PassConfigDir {
		if w := configDirWord(k); w != "" {
			args = append(args, w)
		}
	}
	// The owner's environment settings (the NAME=value words at the start of
	// the extra flags, Claude only) come next, each one word for env, never a
	// shell; tmuxSafe as for the flags. They never hold an ARBOR_ name
	// (checkEnvWord refuses them), so they can't change Arbor's own ExtraEnv,
	// which comes after them.
	if l.OwnEnv {
		ownEnv, _ := SplitEnvWords(o.ExtraFlags)
		for _, w := range ownEnv {
			args = append(args, tmuxSafe(w))
		}
	}
	// NAME=value words go after the -u options and before the program: env
	// sets them and then runs the program. Sorted, so the call is the same
	// every time.
	names := make([]string, 0, len(o.ExtraEnv))
	for name := range o.ExtraEnv {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		args = append(args, name+"="+o.ExtraEnv[name])
	}
	args = append(args, programPath)
	args = append(args, l.Fixed...)
	if k.IsMuse() {
		args = append(args, o.mcpArgs()...)
		args = append(args, o.helperArgs()...)
	}
	if !k.IsClaudeCode() {
		gitWords := codexProfileWords(k, o, codexMailDir(k, o, name))
		if gitWords != nil {
			o.Sandbox = ""
		}
		switch f := o.Fork; {
		case f != nil && k.MakesCopyWorktree():
			return append(append(args, k.CopyWords(f.Worktree, f.Ref, f.From)...), launchFlags(l, o)...)
		case f != nil && len(l.Fork) > 0:
			from := f.From
			if copiesFirst(o) {
				from = o.SessionID
			}
			args = append(args, programs.Filled(l.Fork, from, o.Dir)...)
			args = append(args, launchFlags(l, o)...)
			args = append(args, gitWords...)
			args = append(args, codexMCPWords(k, o)...)
			return append(args, tmuxSafe(f.Instruction))
		case o.Resume != "" && len(l.Resume) > 0:
			args = append(args, programs.Filled(l.Resume, o.Resume, o.Dir)...)
		case o.SessionID != "" && k.Learns(programs.ConversationNamed) && len(l.NewSession) > 0:
			args = append(args, programs.Filled(l.NewSession, o.SessionID, o.Dir)...)
		case o.SessionID != "" && k.Learns(programs.ConversationNamed) && len(l.Resume) > 0:
			args = append(args, programs.Filled(l.Resume, o.SessionID, o.Dir)...)
		}
		args = append(args, launchFlags(l, o)...)
		args = append(args, gitWords...)
		args = append(args, codexMCPWords(k, o)...)
		if n := len(turn); n > 0 {
			args = append(append(args, turn[:n-1]...), tmuxSafe(turn[n-1]))
		}
		return args
	}
	if o.NameAsSession {
		o.Args = append([]string{"--name", name}, o.Args...) // o is a copy: the caller's Args stay as they were
	}
	args = append(args, claudeFlags(o)...)
	if o.Resume != "" {
		return append(args, "--resume", o.Resume)
	}
	if o.SessionID != "" {
		// Last, where --resume goes: the owner's extra flags come before it
		// (agentsview ParseLaunchWithout reads them back from there).
		return append(args, "--session-id", o.SessionID)
	}
	if f := o.Fork; f != nil {
		args = append(args, "--resume", f.From, "--fork-session", tmuxSafe(f.Instruction))
	}
	return args
}

// startKind is the program a start runs: "" is Claude Code.
func startKind(program string) programs.Kind {
	if program == "" {
		program = ProgramClaude
	}
	return programs.ByProgram(program)
}

// launchFlags are the words of the options o sets that l's program takes,
// in l.Order.
func launchFlags(l programs.Launch, o StartOptions) []string {
	var args []string
	for _, part := range l.Order {
		switch part {
		case programs.PartSkip:
			if o.SkipPermissions && l.SkipFlag != "" {
				args = append(args, l.SkipFlag)
			}
		case programs.PartPermission:
			if o.Permission != "" {
				args = append(args, l.PermissionFlag, o.Permission)
			}
		case programs.PartModel:
			if o.Model != "" {
				args = append(args, l.ModelFlag, o.Model)
			}
		case programs.PartEffort:
			if o.Effort != "" {
				args = append(args, l.EffortFlag, l.EffortPrefix+o.Effort)
			}
		case programs.PartSandbox:
			if o.Sandbox != "" {
				args = append(args, l.SandboxFlag, o.Sandbox)
			}
		case programs.PartPromptFile:
			if o.PromptFile != "" {
				args = append(args, l.PromptFlag, o.PromptFile)
			}
		case programs.PartPromptArg:
			switch {
			case len(o.Args) == 1 && l.PromptFlag != "" && l.PromptJoined:
				args = append(args, l.PromptFlag+"="+tmuxSafe(o.Args[0]))
			case len(o.Args) == 1 && l.PromptFlag != "":
				args = append(args, l.PromptFlag, tmuxSafe(o.Args[0]))
			case len(o.Args) == 1:
				args = append(args, "--", tmuxSafe(o.Args[0]))
			}
		}
	}
	return args
}

// configDirWord is env=DIR, Arbor's own value of the program's settings
// folder variable env with ~ expanded, or "" when it is unset or not an
// absolute path.
func configDirWord(k programs.Kind) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := k.SettingsFolderSet(home)
	if dir == "" {
		return ""
	}
	return k.Launch().ConfigDirEnv + "=" + tmuxSafe(dir)
}

// ProgramWords are the program of a start other than Claude Code and the
// words its row puts after it for o's model, effort and permissions choice,
// in command-line order: what the picker's Command line shows. The prompt,
// the folder and the environment are left out.
func ProgramWords(o StartOptions) []string {
	l := startKind(o.Program).Launch()
	o.Args, o.PromptFile = nil, ""
	words := append([]string{startKind(o.Program).Program}, l.Fixed...)
	return append(words, launchFlags(l, o)...)
}

// claudeFlags are the flags after the claude program: its row's (skip,
// permission mode, model, prompt file), then Arbor's settings and MCP
// servers, o.Args and the owner's extra flags.
func claudeFlags(o StartOptions) []string {
	args := launchFlags(startKind(ProgramClaude).Launch(), o)
	// The owner's environment settings go in the env block too: Claude Code
	// applies the owner's settings.json env over the process environment, and
	// this --settings one over that.
	// checkStartOptions refuses a start whose settings can't take them; should
	// Arbor's own settings stop parsing after that check, the env block is kept
	// and the status line dropped, never the other way round.
	env, flags := SplitEnvWords(o.ExtraFlags)
	settings, err := withEnvSettings(statusLineSettings(o.Dir), env)
	if err != nil {
		settings, _ = withEnvSettings("", env)
	}
	if settings != "" {
		args = append(args, "--settings", tmuxSafe(settings))
	}
	// Arbor's MCP servers (mcp.go). --mcp-config takes several files, so it
	// goes here, where a flag always follows it (o.Args and the owner's
	// flags are flags with their values, then --resume) or the line ends.
	args = append(args, mcpFlags(o)...)
	args = append(args, helperFlags(o)...)
	args = append(args, o.Args...)
	// Each word goes to tmux as one argument of its command line, and tmux
	// reads an argument that ends in ";" as the end of its command (the next
	// words would run as another tmux command): tmuxSafe, as for a first
	// message. tmuxCommand puts it back for a respawn.
	for _, w := range flags {
		args = append(args, tmuxSafe(w))
	}
	return args
}

// StatusLineExe and StatusLineConfigDir make every Claude agent report the
// usage figures back: when StatusLineExe (Arbor's own path) is set, claude is
// started with a --settings status line that runs `arbor statusline` (see
// internal/usagehook). main sets them once at start; empty means no hook.
var (
	StatusLineExe       string
	StatusLineConfigDir string
)

// statusLineSettings is the --settings JSON for an agent working in dir, or ""
// when the hook is off or the owner already has a status line of their own.
var statusLineSettings = func(dir string) string {
	if StatusLineExe == "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	return usagehook.Settings(StatusLineExe, StatusLineConfigDir, home, dir)
}

// WithClaudeEffort returns args (a StartOptions.Args list) with the --effort
// flag set to level. Any "--effort X" already in args is taken out first, so
// the new level replaces it rather than being given twice. An empty level only
// takes the flag out: Claude Code then uses its own default. args itself is
// not changed. The flag is for Claude only; a Codex agent has the Effort field
// instead, so callers leave Codex options alone.
func WithClaudeEffort(args []string, level string) []string {
	flag := startKind(ProgramClaude).Launch().EffortFlag
	var out []string
	for i := 0; i < len(args); i++ {
		if args[i] == flag {
			i++ // skip its value too
			continue
		}
		out = append(out, args[i])
	}
	if level != "" {
		out = append(out, flag, level)
	}
	return out
}

// tmuxSafe makes text safe to pass as one tmux command argument. tmux reads an
// argument that ends in ";" as the end of a command and drops it; "\;" at the
// end is read as a literal ";" (it removes one backslash). So a trailing ";"
// is written "\;", which comes out as the original text.
func tmuxSafe(arg string) string {
	if strings.HasSuffix(arg, ";") {
		return strings.TrimSuffix(arg, ";") + `\;`
	}
	return arg
}

// serverEnvStrip lists the variables in the tmux server's global environment
// that a child session must not inherit: a new session gets that environment
// whatever Arbor's own is (a server started from inside Claude Code carries its
// variables). Best effort: when tmux can't say, only Arbor's own list applies.
func (d *Desk) serverEnvStrip(ctx context.Context) []string {
	out, err := d.tmux(ctx, d.Timeout, "show-environment", "-g")
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		name, _, _ := strings.Cut(strings.TrimPrefix(line, "-"), "=")
		if name != "" && (keys.ChildStripped(name) || slices.Contains(keyVariables, name)) {
			names = append(names, name)
		}
	}
	return names
}
