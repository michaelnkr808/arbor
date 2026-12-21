package agentsview

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is how :restart keeps the way an agent was launched.
//
// The idea in plain words: the owner often starts Claude by hand with flags
// (a model, an effort, a role prompt file, permissions). A bare "claude
// --resume <id>" would lose all of that. So before an agent is stopped, its
// exact argument list is read from the system, and the same flags are given to
// the new start. Flags Arbor does not pass itself are carried over as the
// agent's extra flags, by the same table and rules as the c picker's Command
// line (tmuxdesk.ExtraFlagAt), and the env block of its --settings as
// environment settings (NAME=value words). A flag Arbor controls, its own
// --settings with anything else in it, or an argument list it can't read means
// the agent is not restarted at all.

// RestartLaunch is what to start a restarted agent with besides --resume.
type RestartLaunch struct {
	Model      string
	PromptFile string // --append-system-prompt-file
	Permission string // --permission-mode (never bypassPermissions: that is Skip)
	Skip       bool   // --dangerously-skip-permissions
	Args       []string
	// Flags are the owner's own words, carried over as the agent's extra flags
	// (tmuxdesk.StartOptions.ExtraFlags, the c picker's Command line): the env
	// entries of its --settings as NAME=value words first, then every flag
	// ParseLaunch does not handle itself that the extra flags rules accept.
	Flags []string
}

var (
	launchWord       = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	launchPermission = map[string]bool{"default": true, "manual": true, "acceptEdits": true, "auto": true, "dontAsk": true, "plan": true}
)

// ParseLaunch turns the argument list of a Claude process into what the new
// start needs. Everything is kept except --resume/-r (with its id),
// --continue/-c and a trailing prompt. Of --settings only the env block is
// kept (as environment settings in Flags); its statusLine is dropped (Arbor
// adds its own), and any other key refuses. A flag Arbor can't pass on makes
// it return a reason, never a partial answer.
func ParseLaunch(argv []string) (RestartLaunch, string) {
	var l RestartLaunch
	var env, extra []string
	settings := 0
	at := tmuxdesk.ClaudeAt(argv)
	if at < 0 {
		return l, "can't read how it was started"
	}
	// Arbor's own --mcp-config is not the owner's: the new start gets the
	// file that is current then (tmuxdesk mcp.go), never the old one again.
	args := tmuxdesk.WithoutArborMCP(argv[at+1:])
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := a, "", false
		if strings.HasPrefix(a, "--") {
			if k, v, ok := strings.Cut(a, "="); ok {
				name, val, hasVal = k, v, true
			}
		}
		value := func() (string, bool) { // the value of a flag, in either spelling
			if hasVal {
				return val, true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return "", false
		}
		switch name {
		case "--dangerously-skip-permissions":
			l.Skip = true
		case "--verbose":
			l.Args = append(l.Args, "--verbose")
		case "--continue", "-c":
			// dropped: the new start resumes by id
		case "--resume", "-r", "--session-id":
			// dropped: which conversation a restart continues is Arbor's to
			// say (--session-id is the id :close gave a new conversation,
			// never carried into another start)
			if !hasVal && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
			}
		case "--settings":
			v, ok := value()
			if !ok {
				return l, "can't read how it was started"
			}
			if settings++; settings > 1 {
				return l, ownSettings
			}
			words, why := settingsEnv(v)
			if why != "" {
				return l, why
			}
			env = append(env, words...)
		case "--model", "--append-system-prompt-file", "--permission-mode", "--effort", "--name", "--add-dir":
			v, ok := value()
			if !ok || v == "" || strings.HasPrefix(v, "-") {
				return l, "can't read how it was started"
			}
			switch name {
			case "--model":
				l.Model = v
			case "--append-system-prompt-file":
				l.PromptFile = v
			case "--permission-mode":
				switch {
				case v == "bypassPermissions":
					l.Skip = true
				case launchPermission[v]:
					l.Permission = v
				default:
					return l, "it was started with permission mode " + v + ", which Arbor can't pass on"
				}
			case "--effort", "--name":
				if !launchWord.MatchString(v) {
					return l, "it was started with " + name + " " + v + ", which Arbor can't pass on"
				}
				l.Args = append(l.Args, name, v)
			case "--add-dir":
				l.Args = append(l.Args, name, v)
			}
		default:
			if !strings.HasPrefix(a, "-") {
				// a bare word is the prompt it was started with: not given again
				continue
			}
			n, why := tmuxdesk.ExtraFlagAt(args, i)
			if why != "" {
				shown, _, _ := strings.Cut(a, "=")
				return l, "it was started with " + common.CleanLine(shown, 40) + ", which Arbor can't pass on (" + why + ")"
			}
			extra = append(extra, args[i:i+n]...)
			i += n - 1
		}
	}
	if len(env)+len(extra) > 0 {
		// The words are saved and given again as the agent's extra flags: they
		// must pass the same check, and come back the same from the saved text.
		words := append(slices.Clone(env), extra...)
		back, err := tmuxdesk.ParseExtraFlags(tmuxdesk.JoinFlags(words), "")
		if err != nil {
			return l, "it was started with words Arbor can't carry over (" + common.CleanLine(err.Error(), 120) + ")"
		}
		if !slices.Equal(back, words) {
			return l, "can't read how it was started"
		}
		l.Flags = words
	}
	return l, ""
}

// Effort is the --effort it was launched with, "" for none.
func (l RestartLaunch) Effort() string {
	for i := 0; i+1 < len(l.Args); i++ {
		if l.Args[i] == "--effort" {
			return l.Args[i+1]
		}
	}
	return ""
}

// FreshWords are the owner's words a new conversation of this agent is
// started with (:close of an agent Arbor did not start): its settings, the
// flags ParseLaunch keeps in Args besides --name and --effort (Arbor gives
// those itself), then its carried flags, all as extra flags. Its own prompt
// file can't be given to a new conversation as an extra flag, so it refuses.
// home is the folder a start reads the saved words with (as extraFlagWords
// does), so what passes here is exactly what the start gives.
func (l RestartLaunch) FreshWords(home string) ([]string, string) {
	if l.PromptFile != "" {
		return nil, "it was started with its own prompt file (--append-system-prompt-file), which Arbor can't give a new conversation"
	}
	env, flags := tmuxdesk.SplitEnvWords(l.Flags)
	words := slices.Clone(env)
	for i := 0; i < len(l.Args); i++ {
		switch a := l.Args[i]; a {
		case "--name", "--effort":
			i++
		default:
			words = append(words, a)
		}
	}
	words = append(words, flags...)
	if len(words) == 0 {
		return nil, ""
	}
	back, err := tmuxdesk.ParseExtraFlags(tmuxdesk.JoinFlags(words), home)
	if err != nil || !slices.Equal(back, words) {
		why := "can't read how it was started"
		if err != nil {
			why = "it was started with words Arbor can't carry over (" + common.CleanLine(err.Error(), 120) + ")"
		}
		return nil, why
	}
	return words, ""
}

// ownSettings is the refusal for a --settings Arbor can't carry over.
const ownSettings = "it was started with its own --settings, which Arbor can't carry over"

// settingsEnv reads a --settings value Arbor can carry over: a JSON object with
// at most an env block (each entry an environment setting, checked like one
// typed on the Command line) and a statusLine (dropped: Arbor adds its own).
// A settings file, or any other key, refuses.
func settingsEnv(v string) ([]string, string) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal([]byte(v), &all); err != nil || all == nil {
		return nil, ownSettings
	}
	for k := range all {
		if k != "env" && k != "statusLine" {
			return nil, ownSettings
		}
	}
	raw, ok := all["env"]
	if !ok {
		return nil, ""
	}
	var block map[string]string
	if err := json.Unmarshal(raw, &block); err != nil {
		return nil, ownSettings
	}
	names := make([]string, 0, len(block))
	for k := range block {
		names = append(names, k)
	}
	slices.Sort(names)
	var words []string
	for _, k := range names {
		w := k + "=" + block[k]
		if err := tmuxdesk.CheckExtraFlags([]string{w}); err != nil {
			return nil, "its --settings can't be carried over: " + common.CleanLine(err.Error(), 120)
		}
		words = append(words, w)
	}
	return words, ""
}

// ParseLaunchWithout is ParseLaunch for a process started with the owner's
// extra flags (JoinFlags form): those words are taken out first, so Arbor's
// own check sees only what Arbor passes. They are taken out only where Arbor
// puts them (tmuxdesk claudeFlags): last, after every flag of Arbor's own,
// or last before "--resume ID" or "--session-id ID". The same words anywhere else (an earlier
// --append-system-prompt-file, say) stay and are checked as always. When the
// run is not there the list is parsed as it is, and a flag Arbor can't pass on
// refuses. The environment settings at the start of the text (NAME=value
// words) never reach claude's command line, so only the flags are looked for.
func ParseLaunchWithout(argv []string, flags string) (RestartLaunch, string) {
	if flags != "" {
		words, err := tmuxdesk.SplitFlags(flags, "")
		if err == nil {
			_, words = tmuxdesk.SplitEnvWords(words)
		}
		if err == nil && len(words) > 0 {
			end := len(argv)
			switch {
			case end >= 2 && (argv[end-2] == "--resume" || argv[end-2] == "--session-id"):
				end -= 2
			case end >= 1 && (strings.HasPrefix(argv[end-1], "--resume=") || strings.HasPrefix(argv[end-1], "--session-id=")):
				end--
			}
			if at := end - len(words); at >= 0 && slices.Equal(argv[at:end], words) {
				argv = append(slices.Clone(argv[:at]), argv[end:]...)
			}
		}
	}
	l, why := ParseLaunch(argv)
	if why != "" {
		return l, why
	}
	// Every word Arbor carried over must be the owner's own: the flags are
	// all in the saved text (taken out above, so none may be left), and the
	// settings are the saved ones (Arbor puts them in its --settings env
	// block). Anything else is not a command line Arbor produced.
	saved := map[string]bool{}
	if words, err := tmuxdesk.SplitFlags(flags, ""); err == nil {
		env, _ := tmuxdesk.SplitEnvWords(words)
		for _, w := range env {
			saved[w] = true
		}
	}
	env, extra := tmuxdesk.SplitEnvWords(l.Flags)
	if len(extra) > 0 {
		shown, _, _ := strings.Cut(extra[0], "=")
		return l, "it was started with " + common.CleanLine(shown, 40) + ", which Arbor did not pass"
	}
	for _, w := range env {
		if !saved[w] {
			return l, "its --settings sets " + common.CleanLine(w, 60) + ", which Arbor did not pass"
		}
	}
	return l, ""
}

// LaunchOf reads how the Claude process pid (started at start) was launched.
// The reason is "" when it was read and every flag can be kept.
func (m *State) LaunchOf(pid int, start string) (RestartLaunch, string) {
	const cant = "can't read how it was started"
	if pid <= 1 {
		return RestartLaunch{}, cant
	}
	if m.agents.launchArgv != nil {
		argv, err := m.agents.launchArgv(pid)
		if err != nil {
			return RestartLaunch{}, cant
		}
		return m.parseLaunchHere(argv)
	}
	_, ps := m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	if got, err := ps(pid); err != nil || (start != "" && got != start) {
		return RestartLaunch{}, cant
	}
	argv, err := readArgv(pid)
	if err != nil || len(argv) == 0 {
		return RestartLaunch{}, cant
	}
	return m.parseLaunchHere(argv)
}

// parseLaunchHere is ParseLaunch with the carried words read back the way a
// start reads them (with the home folder, extraFlagWords), so a launch that
// passes here is given exactly as it was.
func (m *State) parseLaunchHere(argv []string) (RestartLaunch, string) {
	l, why := ParseLaunch(argv)
	if why != "" || len(l.Flags) == 0 {
		return l, why
	}
	back, err := tmuxdesk.ParseExtraFlags(tmuxdesk.JoinFlags(l.Flags), m.host.UserHome())
	if err != nil || !slices.Equal(back, l.Flags) {
		return RestartLaunch{}, "can't read how it was started"
	}
	return l, ""
}

// launchOptions are the start options of a restarted agent.
func launchOptions(id, dir, name string, l RestartLaunch) tmuxdesk.StartOptions {
	return tmuxdesk.StartOptions{
		Program: tmuxdesk.ProgramClaude, Name: tmuxdesk.SanitizeName(name), Dir: dir, Resume: id,
		Model: l.Model, PromptFile: l.PromptFile, Permission: l.Permission, SkipPermissions: l.Skip, Args: l.Args,
		ExtraFlags: slices.Clone(l.Flags),
	}
}

// waitNameFree waits until no session has this name (the old agent's session
// closes when its process ends), for at most max. It returns whether the name
// is free; when it is not, the start takes name-2 as it always does.
func waitNameFree(ctx context.Context, name string, list func(context.Context) ([]string, error), every, max time.Duration) bool {
	deadline := time.Now().Add(max)
	for {
		names, err := list(ctx)
		if err != nil {
			return false
		}
		free := true
		for _, n := range names {
			if n == name {
				free = false
			}
		}
		if free {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(every)
	}
}

// ResumeKeeping starts an adopted agent again in dir, continuing session id,
// with the flags it was launched with, under the tmux name it had when that
// name has been freed (the old process just ended).
func (m *State) ResumeKeeping(ctx context.Context, id, dir, name string, l RestartLaunch) (tmuxdesk.Started, error) {
	id, err := m.resumeSession(tree.RuntimeClaude, id, dir)
	if err != nil {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	if why := m.tmuxRefusalFor(tmuxdesk.ProgramClaude); why != "" {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(fmt.Errorf("%s", why))
	}
	opts := launchOptions(id, dir, name, l)
	m.keepRecordedMode(&opts, id, dir)
	project := m.projectOfDir(dir)
	if project == "" {
		project = m.roles.projectOfSession(opts.Name, id)
	}
	opts.ProjectID = project
	asked, self := m.ownRecord(project, opts.Name)
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(project, self)) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	m.givenNamesAgain(&opts, asked, self)
	if m.desk != nil {
		list := func(ctx context.Context) ([]string, error) {
			sessions, err := m.desk.Sessions(ctx)
			var out []string
			for _, s := range sessions {
				out = append(out, s.Name)
			}
			return out, err
		}
		waitNameFree(ctx, opts.Name, list, 300*time.Millisecond, 6*time.Second)
	}
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	// When the old process was started from a shell in its pane, that shell is
	// still there once it ended: a provable leftover, which is reused rather
	// than the agent starting as name-2 (tmuxdesk.Desk.RestoreRecorded).
	briefedOpts, left := m.briefed(opts, "")
	st, _, err := m.startAgain()(ctx, briefedOpts, 0)
	if err != nil {
		return tmuxdesk.Started{}, fmt.Errorf("the agent did not start: %w", err)
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.carryPositions(opts.Dir, opts.Name, st.Name) // it may have had to start as name-2
	return st, nil
}
