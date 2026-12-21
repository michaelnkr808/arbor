package setupscan

import (
	"path/filepath"
	"regexp"
	"strings"
)

// What a move carries over. The idea in plain words: a session started by
// hand may have been given a model or a permission mode on its command line.
// When Arbor resumes its conversation it gives exactly those two again (and
// the --name the user gave it, when there is one), read from the old command
// line, and nothing else: no promise of "the same flags". Each one is either
// known (read, or plainly absent, so Claude's default) or unknown (the command
// line could not be read, or its value is not one Arbor passes on), and the
// checklist says which.

// Carry is what a move carries over from a session's command line.
type Carry struct {
	// Read says the command line was read. When it is false nothing is
	// known: the move starts with Claude's defaults.
	Read bool `json:"read"`
	// Model is --model ("" for none: Claude's default); ModelKnown is false
	// when it could not be told (the line was not read, or the value is not
	// one Arbor passes on), and then no model is given.
	Model      string `json:"model,omitempty"`
	ModelKnown bool   `json:"model_known"`
	// Permission is --permission-mode, "bypassPermissions" for
	// --dangerously-skip-permissions ("" for none: Claude's default);
	// PermissionKnown as ModelKnown.
	Permission      string `json:"permission,omitempty"`
	PermissionKnown bool   `json:"permission_known"`
	// Name is the --name the user gave it ("" for none, or one Arbor can't
	// pass on: then Arbor names it after its folder).
	Name string `json:"name,omitempty"`
	// Left are the names of the other flags it was started with, which are
	// not carried over (names only: values can hold paths and secrets).
	Left []string `json:"left,omitempty"`
}

var (
	carryModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]{0,79}$`)
	carryName  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,59}$`)
	// carryPermission are the permission modes Arbor passes on (the ones
	// agentsview.ParseLaunch keeps), plus bypassPermissions.
	carryPermission = map[string]bool{"default": true, "manual": true, "acceptEdits": true, "auto": true, "dontAsk": true, "plan": true, "bypassPermissions": true}
)

// carryOf reads what a move carries over from a process's argument list.
func carryOf(argv []string) Carry {
	at := -1
	for i := 0; i < len(argv) && i < 2; i++ { // claude itself, or node running it
		if b := filepath.Base(argv[i]); b == "claude" || b == "cli.js" || b == "claude-code" {
			at = i
		}
	}
	if at < 0 {
		return Carry{}
	}
	c := Carry{Read: true, ModelKnown: true, PermissionKnown: true}
	skip := false
	args := argv[at+1:]
	left := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := a, "", false
		if strings.HasPrefix(a, "--") {
			if k, v, ok := strings.Cut(a, "="); ok {
				name, val, hasVal = k, v, true
			}
		}
		value := func() (string, bool) {
			if hasVal {
				return val, true
			}
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				return args[i], true
			}
			return "", false
		}
		switch name {
		case "--model":
			v, ok := value()
			c.Model, c.ModelKnown = "", ok && carryModel.MatchString(v)
			if c.ModelKnown {
				c.Model = v
			}
		case "--permission-mode":
			v, ok := value()
			c.Permission, c.PermissionKnown = "", ok && carryPermission[v]
			if c.PermissionKnown && v != "default" {
				c.Permission = v
			}
		case "--dangerously-skip-permissions":
			skip = true
		case "--name", "-n":
			if v, ok := value(); ok && carryName.MatchString(v) {
				c.Name = v
			} else {
				c.Name = ""
			}
		case "--resume", "-r", "--session-id":
			value() // the conversation: the move resumes it by its own id
		case "--continue", "-c", "--verbose":
		default:
			flag, _, _ := strings.Cut(a, "=")
			if strings.HasPrefix(flag, "-") && carryName.MatchString(strings.TrimLeft(flag, "-")) && !left[flag] && len(c.Left) < 10 {
				left[flag] = true
				c.Left = append(c.Left, flag)
			}
		}
	}
	if skip {
		c.Permission, c.PermissionKnown = "bypassPermissions", true
	}
	return c
}
