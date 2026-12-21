package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The person's own palette commands (docs/reference/your-commands.md) in the
// real Arbor: commands.json in the desk's Arbor home names a command that
// writes its environment to a file, one that asks first, and one that fails.
// Each runs on the agent under the cursor, from the palette (a few letters
// and Enter) and from the ":" line with an argument; an edit of the file is
// picked up without a restart.
func TestYourOwnPaletteCommands(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	out := filepath.Join(d.Root, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOwnCommands(t, d, `{"version": 1, "commands": [
		{"name": "envdump", "about": "write the environment", "run": "env | grep '^ARBOR_' | sort > '`+out+`'/\"env-${ARBOR_ARG:-none}\"; echo dumped"},
		{"name": "touchy", "run": "touch '`+out+`/touched'", "confirm": true},
		{"name": "boom", "run": "echo first-words; echo last-words; exit 3"}
	]}`)
	selectRow(d, pane, name)

	// From the palette: a few letters find it, marked as the person's own,
	// and Enter runs the best match.
	d.Press(pane, ":", "the palette", func(s string) bool { return paletteShows(s, "") })
	d.Type(pane, "envd")
	d.WaitText(pane, "envdump  yours · write the environment")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "envdump: done · dumped")
	env := readEnv(t, d, filepath.Join(out, "env-none"))
	_, p, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no pane for %s\n%s", name, d.Dump())
	}
	for k, want := range map[string]string{
		"ARBOR_AGENT_NAME": name, "ARBOR_AGENT_TMUX_SESSION": name, "ARBOR_AGENT_TMUX_PANE": p.ID,
		"ARBOR_PROJECT_DIR": d.Project, "ARBOR_HOME": d.ArborHome, "ARBOR_AGENT_STATE": "idle", "ARBOR_ARG": "",
	} {
		if got, ok := env[k]; !ok || got != want {
			t.Errorf("%s = %q (set %v), want %q", k, got, ok, want)
		}
	}
	// The agent works in a worktree Arbor made for it (or the project's folder).
	if dir := env["ARBOR_AGENT_DIR"]; dir != d.Project && !strings.HasPrefix(dir, filepath.Join(d.ArborHome, "worktrees")+"/") {
		t.Errorf("ARBOR_AGENT_DIR = %q, want the agent's folder", dir)
	}
	for _, k := range []string{"ARBOR_AGENT_BRANCH", "ARBOR_AGENT_CONVERSATION", "ARBOR_PROJECT"} {
		if _, ok := env[k]; !ok {
			t.Errorf("%s is not set", k)
		}
	}
	if env["ARBOR_AGENT_BRANCH"] == "" || env["ARBOR_PROJECT"] == "" {
		t.Errorf("branch %q project %q", env["ARBOR_AGENT_BRANCH"], env["ARBOR_PROJECT"])
	}

	// From the ":" line, with an argument.
	command(d, pane, "envdump two words")
	if env := readEnv(t, d, filepath.Join(out, "env-two words")); env["ARBOR_ARG"] != "two words" || env["ARBOR_AGENT_NAME"] != name {
		t.Errorf("with an argument: %v", env)
	}

	// One that asks first: n leaves it, y runs it.
	command(d, pane, "touchy")
	d.WaitText(pane, "Run touchy on "+name+"? y/n")
	d.Keys(pane, "n")
	d.WaitText(pane, "touchy: not run")
	if _, err := os.Stat(filepath.Join(out, "touched")); err == nil {
		t.Fatal("n ran it")
	}
	command(d, pane, "touchy")
	d.WaitText(pane, "Run touchy on "+name+"? y/n")
	d.Keys(pane, "y")
	d.WaitText(pane, "touchy: done")
	if _, err := os.Stat(filepath.Join(out, "touched")); err != nil {
		t.Errorf("y did not run it: %v", err)
	}

	// One that fails: its last line on the bottom line, all of it in the log.
	command(d, pane, "boom")
	d.WaitText(pane, "boom: failed (exit 3) · last-words")
	logText := ""
	d.Wait("boom's output in the daily log", Timeout, func() bool {
		b, _ := os.ReadFile(filepath.Join(d.ArborHome, "log", time.Now().Format("2006-01-02")+".md"))
		logText = string(b)
		return strings.Contains(logText, "    last-words")
	})
	for _, want := range []string{"boom on " + name + ": failed (exit 3), its output:", "    first-words", "envdump on " + name + ": done, its output:"} {
		if !strings.Contains(logText, want) {
			t.Errorf("the daily log lacks %q:\n%s", want, logText)
		}
	}

	// An edit of the file is picked up the next time the line opens.
	writeOwnCommands(t, d, `{"version": 1, "commands": [{"name": "later", "run": "touch '`+out+`/later'"}]}`)
	d.Press(pane, ":", "the palette", func(s string) bool { return paletteShows(s, "") })
	d.Type(pane, "later")
	d.WaitText(pane, "later  yours")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "later: done")
	if _, err := os.Stat(filepath.Join(out, "later")); err != nil {
		t.Errorf("the new command did not run: %v", err)
	}
}

// writeOwnCommands writes commands.json in the desk's Arbor home.
func writeOwnCommands(t *testing.T, d *Desk, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.ArborHome, "commands.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readEnv waits for a file of NAME=value lines and reads it.
func readEnv(t *testing.T, d *Desk, path string) map[string]string {
	t.Helper()
	var text string
	d.Wait(path, Timeout, func() bool {
		b, err := os.ReadFile(path)
		text = string(b)
		return err == nil && strings.Contains(text, "ARBOR_HOME=")
	})
	env := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			env[k] = v
		}
	}
	return env
}
