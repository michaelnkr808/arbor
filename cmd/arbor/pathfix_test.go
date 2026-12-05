package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// noisy is what a login shell can print around the answer: a banner, terminal
// codes, a prompt, a startup file that prints a fake PATH of its own.
func noisy(marker string) []byte {
	return []byte("Last login: Tue Nov 18 on ttys001\n" +
		"\x1b]7;file://studio/Users/me\a\x1b[?2004h" +
		"PATH=/evil/bin:/usr/bin\n" +
		"fortune: you will find what you seek\r\n" +
		"\n" +
		"\x1b[0m" + marker + "/opt/homebrew/bin:/Users/me/.local/bin:relative/bin:/usr/bin:/bin\r\n" +
		"\x1b[?2004lgoodbye\n")
}

func TestParseShellPathIgnoresTheNoise(t *testing.T) {
	const marker = "ARBOR_PATH_0123abcd="
	got, ok := parseShellPath(noisy(marker), marker)
	if !ok {
		t.Fatal("the marker line was not found")
	}
	if want := "/opt/homebrew/bin:/Users/me/.local/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseShellPathWithoutTheMarker(t *testing.T) {
	for _, out := range []string{"", "PATH=/opt/homebrew/bin\n", "ARBOR_PATH_other=/bin\n", "ARBOR_PATH_0123abcd=relative:also/relative\n"} {
		if got, ok := parseShellPath([]byte(out), "ARBOR_PATH_0123abcd="); ok {
			t.Errorf("%q: got %q, want nothing", out, got)
		}
	}
}

func TestMergePath(t *testing.T) {
	if got := mergePath("/opt/homebrew/bin:/usr/bin", "/usr/bin:/bin:/sbin"); got != "/opt/homebrew/bin:/usr/bin:/bin:/sbin" {
		t.Fatalf("got %q", got)
	}
}

// fakePath is a PATH where only the programs in have are found.
type fakePath struct {
	path  string
	found map[string]string // program -> the PATH folder that has it
	asked int
	shell string
	flags []string // the shell's flags, each time it was asked
	reply func(flags, script string) []byte
}

func (f *fakePath) repair() pathRepair {
	return pathRepair{
		LookPath: func(name string) (string, error) {
			dir, ok := f.found[name]
			if ok && strings.Contains(":"+f.path+":", ":"+dir+":") {
				return dir + "/" + name, nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(k string) string {
			switch k {
			case "PATH":
				return f.path
			case "SHELL":
				return "/bin/zsh"
			}
			return ""
		},
		Setenv: func(k, v string) error {
			if k == "PATH" {
				f.path = v
			}
			return nil
		},
		AskShell: func(_ context.Context, shell, flags, script string) ([]byte, error) {
			f.asked++
			f.shell = shell
			f.flags = append(f.flags, flags)
			return f.reply(flags, script), nil
		},
	}
}

// markerOf finds the marker in the script the way a shell would print it:
// the two quoted halves put together.
func markerOf(script string) string {
	parts := strings.Split(script, "'")
	return parts[3] + parts[5]
}

func TestRepairPathAsksTheLoginShellOnce(t *testing.T) {
	f := &fakePath{path: "/usr/bin:/bin:/usr/sbin:/sbin", found: map[string]string{"tmux": "/opt/homebrew/bin", "claude": "/Users/me/.local/bin"}}
	f.reply = func(_, script string) []byte {
		if strings.Contains(script, markerOf(script)) {
			t.Fatalf("the script holds the whole marker: %s", script)
		}
		return noisy(markerOf(script))
	}
	if err := f.repair().repair([]string{"tmux", "claude"}); err != nil {
		t.Fatal(err)
	}
	if f.asked != 1 || f.shell != "/bin/zsh" || f.flags[0] != "-lc" {
		t.Fatalf("asked %d times (%q), shell %q", f.asked, f.flags, f.shell)
	}
	if !strings.HasPrefix(f.path, "/opt/homebrew/bin:") || !strings.Contains(f.path, ":/sbin") {
		t.Fatalf("PATH is %q", f.path)
	}
}

func TestRepairPathLeavesAGoodPathAlone(t *testing.T) {
	f := &fakePath{path: "/opt/homebrew/bin:/usr/bin", found: map[string]string{"tmux": "/opt/homebrew/bin"}}
	f.reply = func(string, string) []byte { t.Fatal("the shell was asked"); return nil }
	if err := f.repair().repair([]string{"tmux"}); err != nil || f.asked != 0 {
		t.Fatalf("err %v, asked %d", err, f.asked)
	}
}

func TestRepairPathNamesWhatIsStillMissing(t *testing.T) {
	f := &fakePath{path: "/usr/bin:/bin", found: map[string]string{"tmux": "/opt/homebrew/bin"}}
	f.reply = func(_, script string) []byte { return noisy(markerOf(script)) } // no claude anywhere
	err := f.repair().repair([]string{"tmux", "claude"})
	if err == nil || !strings.Contains(err.Error(), "claude not found") || strings.Contains(err.Error(), "tmux and") {
		t.Fatalf("got %v", err)
	}
	f = &fakePath{path: "/usr/bin:/bin"}
	f.reply = func(string, string) []byte { return []byte("no marker here") }
	err = f.repair().repair([]string{"tmux"})
	if err == nil || !strings.Contains(err.Error(), "tmux not found") {
		t.Fatalf("got %v", err)
	}
}

func TestRealLoginShellAnswers(t *testing.T) {
	// A plain /bin/sh as a login shell, in a throwaway home so none of the
	// owner's own startup files run.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ENV", "")
	ctx, cancel := context.WithTimeout(context.Background(), loginShellTimeout)
	defer cancel()
	marker, err := newMarker()
	if err != nil {
		t.Fatal(err)
	}
	half := len(marker) / 2
	out, _ := askLoginShell(ctx, "/bin/sh", "-lc", "printf '\\n%s%s%s\\n' '"+marker[:half]+"' '"+marker[half:]+"' \"$PATH\"")
	if _, ok := parseShellPath(out, marker); !ok {
		t.Fatalf("no answer in %q", out)
	}
}

// The interactive login shell (-ilc, which runs the files meant for a
// terminal) is asked only when the plain login shell (-lc) did not have
// everything.
func TestRepairPathAsksTheInteractiveShellOnlyWhenNeeded(t *testing.T) {
	f := &fakePath{path: "/usr/bin:/bin", found: map[string]string{"tmux": "/opt/homebrew/bin", "claude": "/Users/me/.local/bin"}}
	f.reply = func(flags, script string) []byte {
		if flags == "-lc" { // the login files put homebrew on PATH; the rc files add ~/.local/bin
			return []byte(markerOf(script) + "/opt/homebrew/bin:/usr/bin:/bin\n")
		}
		return []byte(markerOf(script) + "/Users/me/.local/bin:/opt/homebrew/bin:/usr/bin:/bin\n")
	}
	if err := f.repair().repair([]string{"tmux"}); err != nil || strings.Join(f.flags, " ") != "-lc" {
		t.Fatalf("tmux only: err %v, asked %q", err, f.flags)
	}
	f.flags = nil
	if err := f.repair().repair([]string{"tmux", "claude"}); err != nil || strings.Join(f.flags, " ") != "-lc -ilc" {
		t.Fatalf("claude too: err %v, asked %q", err, f.flags)
	}
	f = &fakePath{path: "/usr/bin:/bin", found: map[string]string{"claude": "/Users/me/.local/bin"}}
	f.reply = func(flags, script string) []byte {
		if flags == "-lc" {
			return []byte(markerOf(script) + "/usr/bin:/bin\n")
		}
		return []byte(markerOf(script) + "/Users/me/.local/bin:/usr/bin:/bin\n")
	}
	if err := f.repair().repair([]string{"claude"}); err != nil || strings.Join(f.flags, " ") != "-lc -ilc" {
		t.Fatalf("err %v, asked %q", err, f.flags)
	}
}

// Over ssh the desk also looks for claude; at a plain terminal it only asks
// for tmux.
func TestStartNeedsClaudeOnlyOverSSH(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, "tmux"},
		{map[string]string{"SSH_CONNECTION": "1.2.3.4 22 5.6.7.8 22"}, "tmux claude"},
		{map[string]string{"SSH_TTY": "/dev/pts/3"}, "tmux claude"},
		{map[string]string{"SSH_CLIENT": ""}, "tmux"},
	} {
		got := strings.Join(startNeeds(func(k string) string { return c.env[k] }), " ")
		if got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}

// A desk over ssh with tmux found but claude only on the login shell's PATH:
// the repair asks the shell and claude is found (the old desk start asked
// only when tmux was missing).
func TestRepairFindsClaudeWhenTmuxIsAlreadyThere(t *testing.T) {
	f := &fakePath{path: "/usr/bin:/bin", found: map[string]string{"tmux": "/usr/bin", "claude": "/home/me/.npm-global/bin"}}
	f.reply = func(_, script string) []byte {
		return []byte(markerOf(script) + "/home/me/.npm-global/bin:/usr/bin:/bin\n")
	}
	if err := f.repair().repair([]string{"tmux", "claude"}); err != nil {
		t.Fatal(err)
	}
	if f.asked != 1 || !strings.HasPrefix(f.path, "/home/me/.npm-global/bin:") {
		t.Fatalf("asked %d times, PATH %q", f.asked, f.path)
	}
}
