package tmuxdesk

import (
	"context"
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

	"github.com/michaelnkr808/arbor/internal/keys"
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

// allowedPermissions are Claude Code's permission modes, the same list as
// internal/claudecode. bypassPermissions is left out on purpose: the only way
// to run without asking is the SkipPermissions option.
var allowedPermissions = map[string]bool{
	"default":     true,
	"manual":      true,
	"acceptEdits": true,
	"auto":        true,
	"dontAsk":     true,
	"plan":        true,
}

// extraEnvName is the only shape of variable name ExtraEnv accepts.
var extraEnvName = regexp.MustCompile(`^ARBOR_[A-Z0-9_]+$`)

// Program names for StartOptions.Program.
const (
	// ProgramClaude is Claude Code, the default.
	ProgramClaude = "claude"
	// ProgramCodex is the Codex CLI.
	ProgramCodex = "codex"
)

// codexSandboxes are the sandbox modes StartOptions.Sandbox accepts.
// danger-full-access switches the sandbox off, so it also needs SkipPermissions.
var codexSandboxes = map[string]bool{
	"read-only":          true,
	"workspace-write":    true,
	"danger-full-access": true,
}

// maxClashSuffix is how far the "-2", "-3" suffix search goes before giving up.
const maxClashSuffix = 99

// StartOptions says what agent to start and where.
type StartOptions struct {
	// Program is what runs in the session: ProgramClaude (the default when
	// empty) or ProgramCodex. Each has its own flags; fields that only fit
	// the other program are refused rather than ignored.
	Program string
	// Name is the wanted session name. Empty means the folder name of Dir.
	Name string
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
	// Effort, Codex only, is passed as -c model_reasoning_effort=<Effort>.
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
	// unset are extra variable names to remove from the agent's environment
	// (set by Start from the tmux server's own environment).
	unset []string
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

// checkFork validates the fork options.
func checkFork(o *StartOptions) error {
	f := o.Fork
	if f == nil {
		return nil
	}
	if !safeWord.MatchString(f.From) {
		return fmt.Errorf("session id %q is not usable for a fork", f.From)
	}
	f.Instruction = strings.TrimSpace(f.Instruction)
	switch {
	case f.Instruction == "":
		return fmt.Errorf("a forked agent needs an instruction")
	case strings.HasPrefix(f.Instruction, "-"):
		return fmt.Errorf("the instruction can't start with a dash (the program would read it as a flag)")
	case len(f.Instruction) > maxInstruction:
		return fmt.Errorf("the instruction is longer than %d characters", maxInstruction)
	case strings.ContainsRune(f.Instruction, 0):
		return fmt.Errorf("the instruction has a NUL character")
	}
	if o.PromptFile != "" {
		return fmt.Errorf("a forked agent keeps its parent's prompt; a prompt file is not allowed")
	}
	return nil
}

// childEnv reports whether the agent starts without the child-session
// variables (a fork or a resume).
func (o StartOptions) childEnv() bool {
	return o.Fork != nil || o.Resume != ""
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
	program, err := d.lookProgram(o.Program)
	if err != nil {
		return "", err
	}
	// One time limit covers all the tmux calls below.
	ctx, cancel := context.WithTimeout(ctx, d.StartTimeout)
	defer cancel()

	name, err = d.freeName(ctx, name)
	if err != nil {
		return "", err
	}
	if o.childEnv() {
		o.unset = d.serverEnvStrip(ctx)
	}
	_, err = d.tmux(ctx, d.StartTimeout, startArgs(name, program, o)...)
	if err != nil {
		return "", err
	}
	return name, nil
}

// lookProgram finds the absolute path of the program that Start runs.
func (d *Desk) lookProgram(program string) (string, error) {
	bin, label := d.ClaudeBin, "claude"
	if program == ProgramCodex {
		bin, label = d.CodexBin, "codex"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%s was not found: %w", label, err)
	}
	return path, nil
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
	default:
		return fmt.Errorf("program %q is not supported (claude or codex)", o.Program)
	}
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
	if o.Sandbox != "" && !codexSandboxes[o.Sandbox] {
		return fmt.Errorf("sandbox %q is not allowed (read-only, workspace-write, danger-full-access)", o.Sandbox)
	}
	if o.Sandbox == "danger-full-access" && !o.SkipPermissions {
		return fmt.Errorf("sandbox danger-full-access needs SkipPermissions: it turns the sandbox off")
	}
	return nil
}

// checkStartOptions validates the options, makes o.Dir absolute, and returns
// the sanitized name (the folder name when none was given).
func checkStartOptions(o *StartOptions) (string, error) {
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
		if err := checkValue("model", o.Model); err != nil {
			return "", err
		}
	}
	if o.Permission != "" && !allowedPermissions[o.Permission] {
		return "", fmt.Errorf("permission mode %q is not allowed", o.Permission)
	}
	if err := checkArgs(o.Args); err != nil {
		return "", err
	}
	if len(o.ExtraFlags) > 0 {
		if o.Program == ProgramCodex {
			return "", fmt.Errorf("extra flags are for Claude Code agents only")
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
// the name of an existing session.
func (d *Desk) freeName(ctx context.Context, name string) (string, error) {
	candidate := name
	for n := 2; n <= maxClashSuffix+1; n++ {
		taken, err := d.hasSession(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
		candidate = name + "-" + strconv.Itoa(n)
		if !ValidName(candidate) { // the suffix made it too long
			return "", fmt.Errorf("session name %q is taken and no short free name was found", name)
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
// sessions inherit) cannot reach claude. env replaces itself with claude, so
// the pane's process id is claude's. Everything after "--" is the program and
// its arguments, run directly without a shell, so nothing needs quoting.
func startArgs(name, programPath string, o StartOptions) []string {
	args := []string{"new-session", "-d", "-s", name}
	if o.Dir != "" {
		args = append(args, "-c", o.Dir)
	}
	args = append(args, "--", envProgram)
	for _, key := range keyVariables {
		args = append(args, "-u", key)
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
	// The owner's environment settings (the NAME=value words at the start of
	// the extra flags, Claude only) come next, each one word for env, never a
	// shell; tmuxSafe as for the flags. They never hold an ARBOR_ name
	// (checkEnvWord refuses them), so they can't change Arbor's own ExtraEnv,
	// which comes after them.
	if o.Program != ProgramCodex {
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
	if o.Program == ProgramCodex {
		if o.Resume != "" {
			args = append(args, "resume", o.Resume, "-C", o.Dir, "--no-daemon")
			return append(args, codexFlags(o)...)
		}
		if f := o.Fork; f != nil {
			args = append(args, "fork", f.From, "-C", o.Dir, "--no-daemon")
			args = append(args, codexFlags(o)...)
			return append(args, tmuxSafe(f.Instruction))
		}
		return append(args, codexFlags(o)...)
	}
	if o.NameAsSession {
		o.Args = append([]string{"--name", name}, o.Args...) // o is a copy: the caller's Args stay as they were
	}
	args = append(args, claudeFlags(o)...)
	if o.Resume != "" {
		return append(args, "--resume", o.Resume)
	}
	if f := o.Fork; f != nil {
		args = append(args, "--resume", f.From, "--fork-session", tmuxSafe(f.Instruction))
	}
	return args
}

// codexFlags are the flags after the codex program: model, reasoning
// effort, sandbox, and the bypass flag only when SkipPermissions is set.
// There is no prompt flag (see StartOptions.PromptFile).
func codexFlags(o StartOptions) []string {
	var args []string
	if o.Model != "" {
		args = append(args, "-m", o.Model)
	}
	if o.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+o.Effort)
	}
	if o.Sandbox != "" {
		args = append(args, "--sandbox", o.Sandbox)
	}
	if o.SkipPermissions {
		args = append(args, "--dangerously-bypass-approvals-and-sandbox")
	}
	return args
}

// claudeFlags are the flags after the claude program.
func claudeFlags(o StartOptions) []string {
	var args []string
	if o.SkipPermissions {
		args = append(args, "--dangerously-skip-permissions")
	}
	if o.Permission != "" {
		args = append(args, "--permission-mode", o.Permission)
	}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.PromptFile != "" {
		args = append(args, "--append-system-prompt-file", o.PromptFile)
	}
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
	var out []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--effort" {
			i++ // skip its value too
			continue
		}
		out = append(out, args[i])
	}
	if level != "" {
		out = append(out, "--effort", level)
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
