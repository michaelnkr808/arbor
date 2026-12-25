package flagwords

import (
	"regexp"
	"strings"
)

type Kind int

const (
	Bool Kind = iota
	One
	Optional
	Many
)

type holds int

const (
	anything holds = iota
	aPath
	aName
	aTool
	aURL
)

type flag struct {
	kind Kind
	val  holds
}

var values = map[string]flag{
	"--add-dir": {Many, aPath}, "--file": {Many, aPath}, "--mcp-config": {Many, aPath},
	"--allowedTools": {Many, aTool}, "--allowed-tools": {Many, aTool}, "--disallowedTools": {Many, aTool}, "--disallowed-tools": {Many, aTool}, "--tools": {Many, aTool},
	"--betas": {Many, aName}, "--agents": {One, anything}, "--json-schema": {One, anything}, "--plugin-url": {One, aURL},
	"--debug-file": {One, aPath}, "--plugin-dir": {One, aPath},
	"--autocompact": {One, aName}, "--environment": {One, aName}, "--fallback-model": {One, aName}, "--input-format": {One, aName}, "--output-format": {One, aName},
	"--max-budget-usd": {One, aName}, "--permission-prompts": {One, aName}, "--remote-control-session-name-prefix": {One, aName}, "--system-prompt-snapshot": {One, aName},
	"--debug": {Optional, aName}, "-d": {Optional, aName}, "--prompt-suggestions": {Optional, aName},
}

var arborsOwn = map[string]Kind{
	"--append-system-prompt": One, "--append-system-prompt-file": One, "--system-prompt": One, "--system-prompt-file": One,
	"--settings": One, "--setting-sources": One, "--session-id": One, "--permission-mode": One, "--permission-prompt-tool": One,
	"--model": One, "--effort": One, "--name": One, "-n": One, "--agent": One,
	"--agent-id": One, "--agent-name": One, "--agent-color": One, "--agent-type": One, "--team-name": One, "--parent-session-id": One, "--teammate-mode": One,
	"--resume": Optional, "-r": Optional, "--worktree": Optional, "-w": Optional, "--from-pr": Optional, "--teleport": Optional, "--remote-control": Optional, "--cloud": Optional,
}

var switches = map[string]bool{
	"--allow-account-switch": true, "--ax-screen-reader": true, "--bare": true, "--brief": true, "--chrome": true, "--no-chrome": true,
	"--disable-slash-commands": true, "--exclude-dynamic-system-prompt-sections": true, "--ide": true, "--restricted": true,
	"--safe-mode": true, "--strict-mcp-config": true,
}

func Switch(name string) bool { return switches[name] }

func KindOf(name string) Kind { return values[name].kind }

func Span(words []string, i int) int {
	name, _, given := strings.Cut(words[i], "=")
	kind, own := arborsOwn[name]
	if !own {
		kind = KindOf(name)
	}
	left := len(words) - i - 1
	if given || kind == Bool || left == 0 {
		return 1
	}
	n := 1
	if kind == Optional && strings.HasPrefix(words[i+1], "-") {
		return 1
	}
	if kind == Many {
		for n < left && !strings.HasPrefix(words[i+1+n], "-") {
			n++
		}
	}
	return 1 + n
}

var (
	longFlag  = regexp.MustCompile(`^--[A-Za-z][A-Za-z0-9-]{0,60}$`)
	shortFlag = regexp.MustCompile(`^-[A-Za-z]$`)
)

func Name(word string) (string, bool) {
	name, _, _ := strings.Cut(word, "=")
	return name, longFlag.MatchString(name) || shortFlag.MatchString(name)
}
