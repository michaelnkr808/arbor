package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

// deskRig fakes tmux for runDesk: sessions maps a session name to its
// @arbor-desk mark ("1" for Arbor's desk).
func deskRig(sessions map[string]string) (deskOps, *[][]string, *[]string) {
	var calls [][]string
	var execed []string
	ops := deskOps{
		Repair: func([]string) error { return nil },
		Tmux: func(args ...string) (string, error) {
			calls = append(calls, args)
			name := ""
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "-t" {
					name = strings.TrimSuffix(strings.TrimPrefix(args[i+1], "="), ":")
				}
			}
			mark, ok := sessions[name]
			if !ok {
				return "", errors.New("can't find session")
			}
			if args[0] == "show-options" {
				return mark + "\n", nil
			}
			return "", nil
		},
		LookPath: func(string) (string, error) { return "/opt/bin/tmux", nil },
		Exec: func(path string, argv, env []string) error {
			execed = append([]string{path}, argv...)
			return errors.New("exec refused in the test")
		},
	}
	return ops, &calls, &execed
}

// A desk is there: it becomes tmux attach to it, with -u, whatever folder it
// was opened for (the folder is never asked).
func TestDeskAttachesToTheRunningDesk(t *testing.T) {
	ops, calls, execed := deskRig(map[string]string{"arbor": "1"})
	var errOut bytes.Buffer
	code, fallback := runDesk(nil, &errOut, ops)
	if fallback || code != 1 { // 1 only because the fake Exec returned
		t.Fatalf("code %d, fallback %v", code, fallback)
	}
	want := []string{"/opt/bin/tmux", "tmux", "-u", "attach-session", "-t", "=arbor"}
	if !slices.Equal(*execed, want) {
		t.Fatalf("exec %q, want %q", *execed, want)
	}
	for _, c := range *calls {
		if c[0] != "has-session" && c[0] != "show-options" {
			t.Errorf("a tmux call that is not a question: %q", c)
		}
		if slices.Contains(c, "@arbor-desk-root") {
			t.Errorf("the desk's folder was asked: %q", c)
		}
	}
}

// No session called arbor: plain arbor (the caller starts it in the home
// folder).
func TestDeskWithoutADeskFallsBack(t *testing.T) {
	ops, _, execed := deskRig(map[string]string{"other": "1"})
	var errOut bytes.Buffer
	if _, fallback := runDesk(nil, &errOut, ops); !fallback || len(*execed) != 0 || errOut.Len() != 0 {
		t.Fatalf("fallback %v, exec %q, said %q", fallback, *execed, errOut.String())
	}
	// No tmux at all: plain arbor too (it says what it can do without).
	ops.Repair = func([]string) error { return errors.New("tmux not found") }
	if _, fallback := runDesk(nil, &errOut, ops); !fallback {
		t.Fatal("no tmux did not fall back")
	}
}

// A session called arbor without Arbor's mark is someone else's: not
// attached, one line, exit 1.
func TestDeskRefusesAnUnmarkedSession(t *testing.T) {
	for _, mark := range []string{"", "0", "yes"} {
		ops, _, execed := deskRig(map[string]string{"arbor": mark})
		var errOut bytes.Buffer
		code, fallback := runDesk(nil, &errOut, ops)
		if code != 1 || fallback || len(*execed) != 0 {
			t.Fatalf("mark %q: code %d, fallback %v, exec %q", mark, code, fallback, *execed)
		}
		if got := errOut.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "not Arbor's desk") {
			t.Fatalf("mark %q: said %q", mark, got)
		}
	}
}

func TestDeskTakesNoArguments(t *testing.T) {
	ops, _, _ := deskRig(nil)
	var errOut bytes.Buffer
	if code, fallback := runDesk([]string{"now"}, &errOut, ops); code != 2 || fallback {
		t.Fatalf("code %d, fallback %v", code, fallback)
	}
}

// The plain arbor of the fallback gets the flags, never the word desk (it
// would run desk again inside its own tmux).
func TestWithoutDesk(t *testing.T) {
	for _, c := range []struct {
		args []string
		n    int
		want []string
	}{
		{[]string{"desk"}, 1, []string{}},
		{[]string{"--config-dir", "/x", "desk"}, 1, []string{"--config-dir", "/x"}},
		{[]string{"-no-tmux", "desk"}, 1, []string{"-no-tmux"}},
		{[]string{"--config-dir", "desk"}, 0, []string{"--config-dir", "desk"}}, // desk is the flag's value
	} {
		if got := withoutDesk(c.args, c.n); !slices.Equal(got, c.want) {
			t.Errorf("withoutDesk(%q, %d) = %q, want %q", c.args, c.n, got, c.want)
		}
	}
}
