package programs

import (
	"path/filepath"
	"slices"
	"strings"
)

func (k Kind) Resumes(command []string, id string) bool {
	words := k.Launch().Resume
	if id == "" || !k.Known() || k.Program == "" || len(words) < 2 || words[1] != WordID {
		return false
	}
	args, ok := k.programArgs(command)
	if !ok {
		return false
	}
	if strings.HasPrefix(words[0], "-") {
		return k.invocation.flagWord(args, words[0]) == id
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
	after := k.wordsAfter(words)
	return k.Program != "" && slices.Contains(after, resume[0]) && slices.Contains(after, id)
}

func (k Kind) ResumeLine(words []string) (id string, resumes bool) {
	resume := k.Launch().Resume
	args := k.wordsAfter(words)
	if k.Program == "" || len(resume) < 2 || resume[1] != WordID || !slices.Contains(args, resume[0]) {
		return "", false
	}
	sub, rest, read := k.invocation.firstWord(args)
	switch {
	case !read:
		return "", true
	case sub != resume[0]:
		return "", false
	}
	id, _, _ = k.invocation.firstWord(rest)
	return id, true
}

func (k Kind) wordsAfter(words []string) []string {
	at := slices.IndexFunc(words, func(w string) bool {
		base := strings.TrimSuffix(filepath.Base(w), ".js")
		return base == k.Program || base == k.Process()
	})
	if at < 0 {
		return nil
	}
	return words[at+1:]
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

func (inv invocation) flagWord(args []string, flag string) string {
	got, words := "", 0
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		w := args[i]
		if !strings.HasPrefix(w, "-") {
			if words++; words == 1 && contains(inv.jobs, w) {
				return ""
			}
			continue
		}
		name, value, hasValue := strings.Cut(w, "=")
		switch {
		case name == flag:
			if !hasValue && i+1 < len(args) {
				i++
				value = args[i]
			}
			if got != "" || value == "" || strings.HasPrefix(value, "-") {
				return ""
			}
			got = value
		case contains(inv.jobFlags, name), contains(inv.forkFlags, name):
			return ""
		case contains(inv.valueFlags, name):
			if !hasValue {
				i++
			}
		case contains(inv.plainFlags, name) && !hasValue:
		default:
			return ""
		}
	}
	return got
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
