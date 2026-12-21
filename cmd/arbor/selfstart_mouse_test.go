package main

import (
	"errors"
	"strings"
	"testing"
)

func mouseTmux(name string, marked bool, sets *[]string) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		line := strings.Join(args, " ")
		switch {
		case line == "display-message -p -t %3 #{session_name}":
			return name + "\n", nil
		case line == "show-options -t ="+name+": -qv @arbor-desk":
			if marked {
				return "1\n", nil
			}
			return "", nil
		case args[0] == "set-option":
			*sets = append(*sets, line)
			return "", nil
		}
		return "", errors.New("unexpected: " + line)
	}
}

func TestMouseGoesOnInArborsOwnSessionOnly(t *testing.T) {
	var sets []string
	s := selfStart{Environ: []string{"TMUX=/tmp/x,1,0", "TMUX_PANE=%3"}, Tmux: mouseTmux("arbor", true, &sets)}
	s.mouseOn()
	if len(sets) != 1 || sets[0] != "set-option -t =arbor: mouse on" {
		t.Fatalf("in Arbor's own session the sets were %q", sets)
	}

	sets = nil
	s.Tmux = mouseTmux("work", false, &sets)
	s.mouseOn()
	if len(sets) != 0 {
		t.Fatalf("in someone else's session Arbor set %q", sets)
	}

	sets = nil
	s.Environ = nil
	s.Tmux = mouseTmux("arbor", true, &sets)
	s.mouseOn()
	if len(sets) != 0 {
		t.Fatalf("outside tmux Arbor set %q", sets)
	}
}
