package tmuxdesk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// This file is the owner's own flags for claude (StartOptions.ExtraFlags).
//
// The idea in plain words: Arbor builds claude's command line itself, and the
// c picker lets the owner add words of their own on the end of it (an extra
// folder, a debug switch). The text is split the way a shell would split it,
// but it is never given to a shell: each word reaches claude as one argument.
// The flags Arbor itself decides (the agent's name, its prompt, the
// conversation it continues, the permission switch, the model and effort) are
// refused, with the reason, so an extra flag can never fight with them.
//
// Words of the form NAME=value at the start, before the first flag, are
// environment settings for that one agent, the way a shell reads
// "NAME=value claude ...": "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"
// starts the agent with Code Mode off and Chrome on. They reach claude through
// /usr/bin/env (never a shell) and also in the env block of the --settings
// JSON Arbor passes, because Claude Code applies the env block of the owner's
// settings.json over its process environment, and the --settings one over
// that. They are saved and given again with the flags, in the same text.

// maxExtraFlagsText is the longest extra flags text accepted.
const maxExtraFlagsText = 2000

// refusedFlags are the long flags Arbor controls, with the reason shown to the
// owner. A flag in either spelling (--name X or --name=X) is matched by its name.
var refusedFlags = map[string]string{
	"--name":                               "Arbor names every agent itself",
	"--append-system-prompt":               "Arbor gives each agent its prompt (the Identity line)",
	"--append-system-prompt-file":          "Arbor gives each agent its prompt (the Identity line)",
	"--system-prompt":                      "Arbor gives each agent its prompt (the Identity line)",
	"--system-prompt-file":                 "Arbor gives each agent its prompt (the Identity line)",
	"--settings":                           "Arbor adds the status line its usage figures come from",
	"--setting-sources":                    "Arbor adds the status line its usage figures come from",
	"--resume":                             "Arbor decides which conversation an agent continues",
	"--continue":                           "Arbor decides which conversation an agent continues",
	"--session-id":                         "Arbor decides which conversation an agent continues",
	"--fork-session":                       "Arbor decides which conversation an agent continues",
	"--dangerously-skip-permissions":       "the picker's Permissions line handles that",
	"--allow-dangerously-skip-permissions": "the picker's Permissions line handles that",
	"--permission-mode":                    "the identity sets the permission mode",
	"--model":                              "the picker's Model line sets it",
	"--effort":                             "the picker's Effort line sets it",
	"--print":                              "an agent here is interactive",
	"--worktree":                           "Arbor makes the agent's worktree itself",
	"--bg":                                 "an agent here runs in its own tmux window, not in the background",
	"--background":                         "an agent here runs in its own tmux window, not in the background",
	"--cloud":                              "an agent here runs on this computer",
	"--desktop":                            "an agent here runs in its tmux window",
	"--teleport":                           "an agent here runs on this computer",
	"--from-pr":                            "Arbor decides which conversation an agent continues",
	"--agent":                              "Arbor decides the agent's identity (the Identity line)",
	"--tmux":                               "Arbor runs the agent in tmux itself",
	"--remote-control":                     "an agent here is driven from Arbor",
	"--help":                               "it would print help and quit",
	// Claude Code's agent teams start their teammates with these: such a
	// process belongs to its team's lead, not to the owner's flags.
	"--agent-id":          "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--agent-name":        "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--agent-color":       "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--agent-type":        "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--team-name":         "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--parent-session-id": "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--teammate-mode":     "it belongs to a Claude Code agent team, which starts its teammates itself",
	"--version":           "it would print the version and quit",
}

// refusedShort are the short flags that stand for refused ones: letter, the long name.
var refusedShort = map[rune]string{
	'n': "--name", 'r': "--resume", 'c': "--continue", 'p': "--print", 'w': "--worktree", 'h': "--help", 'v': "--version",
}

// SplitFlags splits text into words the way a shell would (single quotes,
// double quotes, a backslash before the next character), without running one.
// A word that starts with an unquoted ~ or ~/ has the home folder put in, since
// no shell does it. An empty text gives no words.
func SplitFlags(text, home string) ([]string, error) {
	if len(text) > maxExtraFlagsText {
		return nil, fmt.Errorf("the extra flags are too long (at most %d characters)", maxExtraFlagsText)
	}
	var words []string
	var cur strings.Builder
	inWord, tilde := false, false
	eqTilde := -1 // where an unquoted ~ follows "--flag=" or "NAME=" in the word, -1 for none
	flush := func() {
		if !inWord {
			return
		}
		w := cur.String()
		if tilde && home != "" && (w == "~" || strings.HasPrefix(w, "~/")) {
			w = home + w[1:]
		}
		if eqTilde >= 0 && home != "" && (w[eqTilde:] == "~" || strings.HasPrefix(w[eqTilde:], "~/")) {
			w = w[:eqTilde] + home + w[eqTilde+1:]
		}
		words = append(words, w)
		cur.Reset()
		inWord, tilde, eqTilde = false, false, -1
	}
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
		case c == '\n' || c == '\r' || c == 0:
			return nil, fmt.Errorf("the extra flags must be on one line")
		case c == '\'':
			if !inWord {
				inWord = true
			}
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j >= len(rs) {
				return nil, fmt.Errorf("a quote ' is not closed")
			}
			i = j
		case c == '"':
			if !inWord {
				inWord = true
			}
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				if rs[j] == '\\' && j+1 < len(rs) && (rs[j+1] == '"' || rs[j+1] == '\\') {
					j++
				}
				cur.WriteRune(rs[j])
			}
			if j >= len(rs) {
				return nil, fmt.Errorf("a quote \" is not closed")
			}
			i = j
		case c == '\\':
			if i+1 >= len(rs) {
				return nil, fmt.Errorf("the text ends with a backslash")
			}
			i++
			if !inWord {
				inWord = true
			}
			cur.WriteRune(rs[i])
		default:
			if !inWord {
				inWord, tilde = true, c == '~'
			} else if s := cur.String(); c == '~' && strings.HasSuffix(s, "=") && eqTilde < 0 &&
				(strings.HasPrefix(s, "--") || envName.MatchString(strings.TrimSuffix(s, "="))) {
				eqTilde = len(s)
			}
			cur.WriteRune(c)
		}
	}
	flush()
	return words, nil
}

// JoinFlags is the words written so SplitFlags gives them back: a word with
// anything but plain characters is put in single quotes. It is the form the
// flags are saved and shown in.
func JoinFlags(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = quoteFlag(w)
	}
	return strings.Join(out, " ")
}

func quoteFlag(w string) string {
	if w != "" && strings.Trim(w, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_@%+=:,./-") == "" {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

// flagKind says how many words a claude flag takes after it.
type flagKind int

const (
	flagBool     flagKind = iota // none
	flagOne                      // exactly one value word
	flagOptional                 // an optional value word (--debug [filter])
	flagMany                     // one or more value words (variadic: --add-dir A B)
)

// knownFlags is claude's flags that take a value, from `claude --help` of
// Claude Code 2.1.334. A flag that is not here is taken as one that
// takes none: only --flag or --flag=value is accepted for it, never a separate
// value word, because a word that is not a flag's value is a positional
// argument, and claude takes that as its first message. Flags Arbor refuses
// (refusedFlags) are not listed. A new claude flag that takes a value works in the
// --flag=value form until it is added here.
var knownFlags = map[string]flagKind{
	"--add-dir": flagMany, "--allowedTools": flagMany, "--allowed-tools": flagMany,
	"--disallowedTools": flagMany, "--disallowed-tools": flagMany, "--betas": flagMany,
	"--file": flagMany, "--mcp-config": flagMany, "--tools": flagMany,
	"--agents": flagOne, "--autocompact": flagOne, "--debug-file": flagOne, "--environment": flagOne,
	"--fallback-model": flagOne, "--input-format": flagOne, "--json-schema": flagOne,
	"--max-budget-usd": flagOne, "--output-format": flagOne, "--permission-prompts": flagOne,
	"--plugin-dir": flagOne, "--plugin-url": flagOne, "--remote-control-session-name-prefix": flagOne,
	"--system-prompt-snapshot": flagOne,
	"--debug":                  flagOptional, "-d": flagOptional, "--prompt-suggestions": flagOptional,
}

// envName is what the NAME of a NAME=value word must look like.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// startBreakers are the variables an agent's start depends on, with LD_ and
// DYLD_ names (envBreaker): another value would break or redirect the start.
var startBreakers = map[string]bool{"PATH": true, "HOME": true, "SHELL": true, "TMUX": true, "TMUX_PANE": true}

// isEnvWord reports whether a word has the shape of an environment setting:
// it holds "=" and does not start with a dash. Only the words before the first
// flag are read as settings (SplitEnvWords).
func isEnvWord(w string) bool {
	return w != "" && !strings.HasPrefix(w, "-") && strings.Contains(w, "=")
}

// SplitEnvWords splits the owner's words into the environment settings at the
// start (the NAME=value words before the first flag) and the flags after them.
// Both are parts of words, not copies.
func SplitEnvWords(words []string) (env, flags []string) {
	i := 0
	for i < len(words) && isEnvWord(words[i]) {
		i++
	}
	return words[:i:i], words[i:]
}

// SplitEnvText is SplitEnvWords for the saved text (JoinFlags form): the
// settings and the flags, each in JoinFlags form. A text that can't be split
// is all flags.
func SplitEnvText(text string) (env, flags string) {
	words, err := SplitFlags(text, "")
	if err != nil {
		return "", text
	}
	e, f := SplitEnvWords(words)
	return JoinFlags(e), JoinFlags(f)
}

// EnvValue is the value the saved text (JoinFlags form) gives the variable
// name, the last one when it is given twice; ok is false when the text does
// not set it.
func EnvValue(text, name string) (value string, ok bool) {
	words, err := SplitFlags(text, "")
	if err != nil {
		return "", false
	}
	env, _ := SplitEnvWords(words)
	for _, w := range env {
		if k, v, _ := strings.Cut(w, "="); k == name {
			value, ok = v, true
		}
	}
	return value, ok
}

// plumbing reports whether name is one Arbor strips from the agents it starts
// as a child session's plumbing: sessionPlumbing, keys.ChildStripNames and the
// families of keys.ChildStripPrefixes, except CLAUDE_CODE_, which also holds
// Claude Code's own settings (CLAUDE_CODE_EXPERIMENTAL_CODE_MODE and the like).
func plumbing(name string) bool {
	if slices.Contains(sessionPlumbing, name) || slices.Contains(keys.ChildStripNames(), name) {
		return true
	}
	for _, p := range keys.ChildStripPrefixes() {
		if p != "CLAUDE_CODE_" && strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// envOf is the environment settings of the words.
func envOf(words []string) []string { env, _ := SplitEnvWords(words); return env }

// checkEnvWord refuses an environment setting whose name is not a variable
// name, would be saved to disk as a secret, would break the start, or is one
// Arbor sets or strips itself (ARBOR_ names, a session's plumbing).
func checkEnvWord(w string) error {
	name, _, _ := strings.Cut(w, "=")
	switch {
	case !envName.MatchString(name):
		return fmt.Errorf("%s isn't a variable name (letters, digits and _, not starting with a digit)", name)
	case keys.SecretWordName(name):
		return fmt.Errorf("%s can't be set here: Arbor saves these words to disk, and a secret doesn't belong there", name)
	case slices.Contains(keyVariables, name):
		return fmt.Errorf("%s can't be set here: Arbor keeps it away from agents so they use your subscription", name)
	case strings.HasPrefix(name, "ARBOR_"):
		return fmt.Errorf("%s can't be set here: ARBOR_ names are Arbor's own", name)
	case plumbing(name):
		return fmt.Errorf("%s can't be set here: Arbor keeps it away from agents (it ties a program to another Claude Code session)", name)
	case startBreakers[name] || strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_"):
		return fmt.Errorf("%s can't be set here: the agent's start depends on it", name)
	}
	return nil
}

// CheckExtraFlags refuses an extra flag Arbor controls itself, naming the flag
// and why, an empty word or one with a line break, and any word that is not a
// flag or the value of a flag that takes one (claude would take it as the agent's
// first message). The NAME=value words at the start are environment settings
// (SplitEnvWords), checked by checkEnvWord.
func CheckExtraFlags(words []string) error {
	for _, w := range words {
		if w == "" {
			return fmt.Errorf("an empty word can't be passed to claude")
		}
		if strings.ContainsAny(w, "\n\r\x00") {
			return fmt.Errorf("a flag can't hold a line break")
		}
		if strings.HasSuffix(w, `\;`) {
			return fmt.Errorf("a word can't end in a backslash and a semicolon (tmux would read it as the end of its command)")
		}
	}
	env, words := SplitEnvWords(words)
	for _, w := range env {
		if err := checkEnvWord(w); err != nil {
			return err
		}
	}
	for _, w := range words {
		if !strings.HasPrefix(w, "-") {
			continue
		}
		if w == "--" {
			return fmt.Errorf("-- can't be added here: every word after it would become the agent's first message")
		}
		switch long, short, bad := refusedFlag(w); {
		case bad && short:
			return fmt.Errorf("%s can't be added here (it stands for %s): %s", w, long, refusedFlags[long])
		case bad:
			return fmt.Errorf("%s can't be added here: %s", long, refusedFlags[long])
		}
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") {
			if name, _, ok := strings.Cut(w, "="); ok && envName.MatchString(name) {
				return fmt.Errorf("%s: an environment setting goes at the start, before the first flag", w)
			}
			return fmt.Errorf("%s isn't a flag: a separate word would become the agent's first message (a flag's value comes right after the flag; for a flag Arbor doesn't know write --flag=value)", w)
		}
		name, _, hasValue := strings.Cut(w, "=")
		if hasValue || !strings.HasPrefix(name, "-") {
			continue
		}
		n, ok := valueWords(words, i, knownFlags[name])
		if !ok {
			return fmt.Errorf("%s needs a value (write %s=value when it starts with a dash)", name, name)
		}
		i += n
	}
	return nil
}

// refusedFlag reads a flag word (one starting with a dash) against the flags
// Arbor controls: for a long flag (--name or --name=value) whether its name
// is refused, for short letters (-rc: each letter is a flag) the long flag
// the first refused letter stands for, with short set. long is the refused
// flag's name, a key of refusedFlags, when bad.
func refusedFlag(w string) (long string, short, bad bool) {
	if strings.HasPrefix(w, "--") {
		name, _, _ := strings.Cut(w, "=")
		_, bad := refusedFlags[name]
		return name, false, bad
	}
	for _, r := range w[1:] {
		if long, bad := refusedShort[r]; bad {
			return long, true, true
		}
	}
	return "", false, false
}

// isValue reports whether words[i] can be a flag's value: there is such a
// word and it does not start with a dash.
func isValue(words []string, i int) bool { return i < len(words) && !strings.HasPrefix(words[i], "-") }

// valueWords is how many value words follow the flag at words[i] of the given
// kind (knownFlags), and false when the kind needs a value and none follows. A
// flagBool takes none; what follows it is not looked at here.
func valueWords(words []string, i int, kind flagKind) (int, bool) {
	switch kind {
	case flagOne:
		return 1, isValue(words, i+1)
	case flagOptional:
		if isValue(words, i+1) {
			return 1, true
		}
	case flagMany:
		n := 0
		for isValue(words, i+1+n) {
			n++
		}
		return n, n > 0
	case flagBool:
	}
	return 0, true
}

// ExtraFlagAt reads the flag at words[i] of a command line by the same table
// and rules as the c picker's extra flags: how many words it takes (itself and
// its values), or why it can't be one of the owner's extra flags. A flag Arbor
// controls gives its reason. A flag that is not in knownFlags takes no value
// word: when a plain word follows it, that word may be its value or the
// agent's first message, and Arbor can't tell which, so it is refused too.
func ExtraFlagAt(words []string, i int) (int, string) {
	w := words[i]
	if w == "--" || !strings.HasPrefix(w, "-") || w == "-" {
		return 0, "it isn't a flag"
	}
	name, _, hasValue := strings.Cut(w, "=")
	if long, _, bad := refusedFlag(name); bad {
		return 0, refusedFlags[long]
	}
	if hasValue {
		return 1, ""
	}
	kind := knownFlags[name]
	n, ok := valueWords(words, i, kind)
	switch {
	case !ok:
		return 0, "its value can't be read"
	case kind == flagBool && isValue(words, i+1): // also every flag not in knownFlags (the map's zero value)
		return 0, "a word follows it that may be its value or the first message, and Arbor can't tell which"
	}
	return 1 + n, ""
}

// ParseExtraFlags is SplitFlags and CheckExtraFlags: the words to pass, or the
// one plain reason the text can't be used.
func ParseExtraFlags(text, home string) ([]string, error) {
	words, err := SplitFlags(text, home)
	if err != nil {
		return nil, err
	}
	if err := CheckExtraFlags(words); err != nil {
		return nil, err
	}
	return words, nil
}

// FlagsOption is the tmux session option that keeps the owner's extra flags
// (JoinFlags form, base64 so no character can upset the pane list format) on
// the session Arbor started, so a later Arbor that recognises the agent by
// its marks can tell the flags from Arbor's own when it reads the command line.
const FlagsOption = "@arbor-flags"

// EncodeFlagsOption is the option value for the flags of the session called
// name, "" for none. The session's name is inside the value: tmux gives a
// session the value of a global option of the same name when it has none of its
// own, and a value written for another session (or globally) must not count.
func EncodeFlagsOption(name string, words []string) string {
	if len(words) == 0 {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(name + "\x00" + JoinFlags(words)))
}

// DecodeFlagsOption reads the option value of the session called name back
// into the JoinFlags text. A value that is not ours, was written for another
// session, or holds a flag Arbor refuses, gives "".
func DecodeFlagsOption(v, name string) string {
	if v == "" {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return ""
	}
	who, text, found := strings.Cut(string(raw), "\x00")
	if !found || who != name {
		return ""
	}
	if _, err := ParseExtraFlags(text, ""); err != nil {
		return ""
	}
	return text
}

// CodeModeVar is the variable that turns on Claude Code's Code Mode, an
// environment setting an agent can be started with.
const CodeModeVar = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE"

// withEnvSettings is the --settings JSON with the owner's environment settings
// (NAME=value words) added to its env block, settings as it is when there are
// none. Arbor's own keys stay as they are, and a name Arbor's own env block
// already sets keeps Arbor's value. An empty settings gives a JSON of only the
// env block. Claude Code applies this env block over the owner's settings.json
// one, which a process variable alone would lose to.
//
// When settings is not a JSON object the env block can't be added: that is an
// error, and the start is refused (checkStartOptions) rather than started
// without the owner's settings.
func withEnvSettings(settings string, env []string) (string, error) {
	if len(env) == 0 {
		return settings, nil
	}
	all := map[string]any{}
	if settings != "" {
		if err := json.Unmarshal([]byte(settings), &all); err != nil || all == nil {
			return "", fmt.Errorf("Arbor's own --settings for claude can't be read as JSON")
		}
	}
	block := map[string]any{}
	if own, ok := all["env"].(map[string]any); ok {
		block = own
	}
	own := map[string]bool{}
	for k := range block {
		own[k] = true
	}
	for _, w := range env {
		if k, v, _ := strings.Cut(w, "="); !own[k] {
			block[k] = v
		}
	}
	all["env"] = block
	data, err := json.Marshal(all)
	if err != nil {
		return "", fmt.Errorf("the --settings for claude can't be written: %w", err)
	}
	return string(data), nil
}

// setFlagsOption tags a session Arbor started with its extra flags (and clears
// the tag of a reused session that has none now). Best effort, like the
// project tag: the agent is never failed for it.
func (d *Desk) setFlagsOption(ctx context.Context, name string, o StartOptions) {
	if v := EncodeFlagsOption(name, o.ExtraFlags); v != "" {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", FlagsOption, v)
	} else {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-u", "-t", "="+name+":", FlagsOption)
	}
}
