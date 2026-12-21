package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const childWrapOn = "ARBOR_TEST_CODEX_TURN_WRAP_ARGS"

// theirNotify is a stand-in for the person's own notify command: it writes
// its pid, its folder, one variable of its environment and its arguments to
// out, then exits 7.
func theirNotify(t *testing.T) (dir, program, out string) {
	t.Helper()
	dir = t.TempDir()
	program, out = filepath.Join(dir, "their notify"), filepath.Join(t.TempDir(), "out")
	script := "#!/bin/sh\n{ echo \"$$\"; pwd; echo \"$THEIR_VAR\"; printf '%s\\0' \"$@\"; } > '" + out + "'\nexit 7\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, program, out
}

// runWrapped runs `arbor codex-turn args...` as Codex would: a process of
// its own, in folder dir, with nothing on its input and output. It returns
// that process's pid and exit code.
func runWrapped(t *testing.T, args []string, dir string, env ...string) (pid, code int) {
	t.Helper()
	raw, _ := json.Marshal(append([]string{tmuxdesk.ReportWord}, args...))
	cmd := exec.Command(os.Args[0], "-test.run=^TestCodexTurnWrapAsAProcess$")
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), childWrapOn+"="+string(raw), "THEIR_VAR=from codex"), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	code = 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid, code
}

type theirRun struct {
	pid      int
	dir, env string
	args     []string
	ran      bool
}

func readTheirRun(t *testing.T, out string) theirRun {
	t.Helper()
	b, err := os.ReadFile(out)
	if err != nil {
		return theirRun{}
	}
	lines := strings.SplitN(string(b), "\n", 4)
	if len(lines) != 4 {
		t.Fatalf("their command wrote %q", b)
	}
	pid, _ := strconv.Atoi(lines[0])
	return theirRun{pid: pid, dir: lines[1], env: lines[2], args: strings.Split(strings.TrimSuffix(lines[3], "\x00"), "\x00"), ran: true}
}

func TestCodexTurnWrapAsAProcess(t *testing.T) {
	if raw := os.Getenv(childWrapOn); raw != "" {
		var args []string
		if json.Unmarshal([]byte(raw), &args) != nil {
			os.Exit(3)
		}
		exitIfCodexTurn(args)
		os.Exit(4)
	}
	home, name, key := reportFor(t)
	_, otherKey, _ := workspace.NewTurnReport()
	payload := turnPayload(turnThread)
	for _, c := range []struct {
		what string
		args func(program string) []string
		kept bool
	}{
		{"the right secret", func(p string) []string {
			return []string{"--config-dir", home, "--agent", name, "--key", key, "--", p, "--flag", "a word", "", payload}
		}, true},
		{"the wrong secret", func(p string) []string {
			return []string{"--config-dir", home, "--agent", name, "--key", otherKey, "--", p, "--flag", "a word", "", payload}
		}, false},
		{"a report folder that is not there", func(p string) []string {
			return []string{"--config-dir", "relative", "--agent", name, "--key", key, "--", p, "--flag", "a word", "", payload}
		}, false},
		{"words it does not know", func(p string) []string {
			return []string{"--home", home, "--who", name, "--secret", key, "--", p, "--flag", "a word", "", payload}
		}, false},
	} {
		if err := workspace.Open(home).OpenTurnReport(name, key); err != nil {
			t.Fatal(err)
		}
		folder, program, out := theirNotify(t)
		pid, code := runWrapped(t, c.args(program), folder)
		got := readTheirRun(t, out)
		if !got.ran {
			t.Errorf("%s: their command did not run", c.what)
			continue
		}
		if want := []string{"--flag", "a word", "", payload}; !slices.Equal(got.args, want) {
			t.Errorf("%s: their command got %q, want %q", c.what, got.args, want)
		}
		if got.pid != pid || code != 7 {
			t.Errorf("%s: their command ran as pid %d exit %d, not as the process Codex started (%d)", c.what, got.pid, code, pid)
		}
		if real, _ := filepath.EvalSymlinks(folder); got.dir != folder && got.dir != real {
			t.Errorf("%s: their command ran in %q, not %q", c.what, got.dir, folder)
		}
		if got.env != "from codex" {
			t.Errorf("%s: their command saw %q", c.what, got.env)
		}
		if _, _, ok := workspace.Open(home).TurnReportOf(name); ok != c.kept {
			t.Errorf("%s: kept %v", c.what, ok)
		}
	}
	noMarkerUnder(t, home)
}

func TestCodexTurnFindsTheirProgramOnThePathCodexGave(t *testing.T) {
	home, name, key := reportFor(t)
	folder, program, out := theirNotify(t)
	bare := filepath.Join(filepath.Dir(program), "their-notify")
	if err := os.Rename(program, bare); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config-dir", home, "--agent", name, "--key", key, "--", "their-notify", "x", turnPayload(turnThread)}
	runWrapped(t, args, folder, "PATH="+filepath.Dir(bare)+":/usr/bin:/bin")
	if got := readTheirRun(t, out); !got.ran || !slices.Equal(got.args, []string{"x", turnPayload(turnThread)}) {
		t.Errorf("their command: %+v", got)
	}
	if _, _, ok := workspace.Open(home).TurnReportOf(name); !ok {
		t.Error("the report was not kept")
	}
}

func TestCodexTurnRunsNothingElseWithoutTheirWords(t *testing.T) {
	home, name, key := reportFor(t)
	folder, program, out := theirNotify(t)
	for what, args := range map[string][]string{
		"a plain report":           turnArgs(home, name, key, turnPayload(turnThread)),
		"a separator and no words": {"--config-dir", home, "--agent", name, "--key", key, "--", turnPayload(turnThread)},
		"a separator elsewhere":    {"--config-dir", home, "--", program, "--key", key, "--agent", turnPayload(turnThread)},
	} {
		if _, code := runWrapped(t, args, folder); code != 0 {
			t.Errorf("%s: exit %d", what, code)
		}
		if readTheirRun(t, out).ran {
			t.Errorf("%s: ran their command", what)
		}
	}
}
