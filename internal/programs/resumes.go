package programs

import (
	"path/filepath"
	"slices"
	"strings"
)

func (k Kind) Resumes(command []string, id string) bool {
	words := k.Launch().Resume
	if id == "" || !k.Known() || k.Program == "" || len(words) < 2 || words[1] != WordID || strings.HasPrefix(words[0], "-") {
		return false
	}
	args, ok := k.programArgs(command)
	if !ok {
		return false
	}
	sub, rest, ok := k.invocation.firstWord(args)
	if !ok || sub != words[0] {
		return false
	}
	got, _, ok := k.invocation.firstWord(rest)
	return ok && got == id
}

func (k Kind) MayResume(words []string, id string) bool {
	resume := k.Launch().Resume
	if id == "" || len(resume) < 2 || resume[1] != WordID {
		return false
	}
	at := slices.IndexFunc(words, func(w string) bool {
		base := strings.TrimSuffix(filepath.Base(w), ".js")
		return base == k.Program || base == k.Process()
	})
	return at >= 0 && k.Program != "" && slices.Contains(words[at+1:], resume[0]) && slices.Contains(words[at+1:], id)
}

func (k Kind) WorkFolder(command []string) string {
	args, ok := k.programArgs(command)
	if !ok {
		return ""
	}
	dir := ""
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		switch {
		case args[i] == "--":
			return dir
		case name != "-C" && name != "--cd":
		case hasValue:
			dir = value
		case i+1 < len(args):
			dir = args[i+1]
			i++
		}
	}
	return dir
}

func (inv invocation) firstWord(args []string) (string, []string, bool) {
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case w == "--" || w == "":
			return "", nil, false
		case !strings.HasPrefix(w, "-"):
			return w, args[i+1:], true
		}
		name, _, hasValue := strings.Cut(w, "=")
		switch {
		case contains(inv.valueFlags, name):
			if !hasValue {
				i++
			}
		case contains(inv.plainFlags, name) && !hasValue:
		default:
			return "", nil, false
		}
	}
	return "", nil, false
}
