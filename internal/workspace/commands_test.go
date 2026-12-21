package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// commandsHome is an Arbor home with commands.json holding text.
func commandsHome(t *testing.T, text string) *Workspace {
	t.Helper()
	w := Open(t.TempDir())
	if err := os.WriteFile(w.CommandsPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return w
}

// builtinsForTest stands for Arbor's own palette words: quit (also q) and
// close, and the start of any of them.
func builtinsForTest(w string) string {
	for _, b := range [][2]string{{"quit", "quit"}, {"q", "quit"}, {"close", "close"}} {
		if w != "" && strings.HasPrefix(b[0], w) {
			return b[1]
		}
	}
	return ""
}

func TestNoCommandsFileIsNoCommandsAndNothingWritten(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	cfg := w.LoadCommands(builtinsForTest)
	if len(cfg.Commands) != 0 || cfg.Problem != "" || cfg.Path != filepath.Join(home, "commands.json") {
		t.Errorf("cfg = %+v", cfg)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("LoadCommands wrote into the home: %v", entries)
	}
}

func TestCommandsFileIsReadWithItsDefaults(t *testing.T) {
	w := commandsHome(t, `{"version": 1, "later": "ignored", "commands": [
		{"name": "lint", "about": "Run the linter\nin the folder", "run": "make lint", "unknown": true},
		{"name": "ship-2", "run": "x", "confirm": true, "timeout_seconds": 3600, "needs_agent": false}
	]}`)
	cfg := w.LoadCommands(builtinsForTest)
	if cfg.Problem != "" || len(cfg.Commands) != 2 {
		t.Fatalf("cfg = %+v", cfg)
	}
	lint, ship := cfg.Commands[0], cfg.Commands[1]
	want := OwnCommand{Name: "lint", About: "Run the linter in the folder", Run: "make lint", Timeout: 60 * time.Second, NeedsAgent: true}
	if lint != want {
		t.Errorf("lint = %+v, want %+v", lint, want)
	}
	want = OwnCommand{Name: "ship-2", Run: "x", Confirm: true, Timeout: time.Hour}
	if ship != want {
		t.Errorf("ship-2 = %+v, want %+v", ship, want)
	}
}

// Every way a file is broken: none of its commands is used, and one line
// says what is wrong and where.
func TestABrokenCommandsFileIsNotUsed(t *testing.T) {
	for _, c := range []struct{ text, says string }{
		{`{"version": 1, "commands": [`, "commands.json: not valid JSON"},
		{"{\n\"version\": 1,\n\"commands\": [}", "at line 3"},
		{`[]`, "not valid JSON"},
		{`{"commands": []}`, `"version": 1 is missing`},
		{`{"version": "1", "commands": []}`, `"version" must be a whole number`},
		{`{"version": 1}`, `"commands" is missing`},
		{`{"version": 1, "commands": {}}`, `"commands" must be a list`},
		{`{"version": 1, "commands": null}`, `"commands"`},
		{`{"version": null, "commands": []}`, `"version"`},
		{`{"version": 1, "commands": [null]}`, "command 1 has no name"},
		{`{"version": 1, "commands": [{"run": "x"}]}`, "command 1 has no name"},
		{`{"version": 1, "commands": [{"name": "Lint", "run": "x"}]}`, `command 1 ("Lint"): a name is lowercase letters, digits and dashes, at most 24 characters`},
		{`{"version": 1, "commands": [{"name": "a b", "run": "x"}]}`, "a name is lowercase"},
		{`{"version": 1, "commands": [{"name": "abcdefghijklmnopqrstuvwxy", "run": "x"}]}`, "at most 24"},
		{`{"version": 1, "commands": [{"name": "ok", "run": "x"}, {"name": "lint"}]}`, `command 2 ("lint") has nothing to run`},
		{`{"version": 1, "commands": [{"name": "lint", "run": "  "}]}`, "has nothing to run"},
		{`{"version": 1, "commands": [{"name": "a", "run": "x"}, {"name": "a", "run": "y"}]}`, "is named twice"},
		{`{"version": 1, "commands": [{"name": "a", "run": "x", "timeout_seconds": 0}]}`, "timeout_seconds must be from 1 to 3600"},
		{`{"version": 1, "commands": [{"name": "a", "run": "x", "timeout_seconds": 3601}]}`, "timeout_seconds must be from 1 to 3600"},
		{`{"version": 1, "commands": [{"name": "a", "run": "x", "timeout_seconds": 9223372037}]}`, "timeout_seconds must be from 1 to 3600"},
		{`{"version": 1, "commands": [{"name": "a", "run": "x", "confirm": "yes"}]}`, "command 1 is not an object"},
		{`{"version": 1, "commands": ["a"]}`, "command 1 is not an object"},
	} {
		w := commandsHome(t, c.text)
		cfg := w.LoadCommands(builtinsForTest)
		if len(cfg.Commands) != 0 || !strings.Contains(cfg.Problem, c.says) || !strings.HasSuffix(cfg.Problem, "so your commands are not used") {
			t.Errorf("%s:\n got %+v\nwant a problem with %q", c.text, cfg, c.says)
		}
	}
}

func TestANewerCommandsFileIsNotUsed(t *testing.T) {
	w := commandsHome(t, `{"version": 2, "commands": [{"name": "a", "run": "x"}], "whatever": {}}`)
	cfg := w.LoadCommands(builtinsForTest)
	if len(cfg.Commands) != 0 || cfg.Problem != "commands.json is version 2, newer than this Arbor knows (1), so your commands are not used" {
		t.Errorf("cfg = %+v", cfg)
	}
}

// A built-in's name, another spelling of one, or the start of either leaves
// only that command out, and one line names each with the built-in.
func TestBuiltInNamesWin(t *testing.T) {
	w := commandsHome(t, `{"version": 1, "commands": [{"name": "q", "run": "x"}, {"name": "lint", "run": "y"}, {"name": "close", "run": "z"}, {"name": "clos", "run": "z"}, {"name": "closer", "run": "z"}]}`)
	cfg := w.LoadCommands(builtinsForTest)
	if len(cfg.Commands) != 2 || cfg.Commands[0].Name != "lint" || cfg.Commands[1].Name != "closer" {
		t.Errorf("commands = %+v", cfg.Commands)
	}
	if cfg.Problem != "commands.json: q (start of quit), close, clos (start of close) are Arbor's own commands or the start of one of them, so yours of those names are left out" {
		t.Errorf("problem = %q", cfg.Problem)
	}
	w = commandsHome(t, `{"version": 1, "commands": [{"name": "quit", "run": "x"}]}`)
	if cfg := w.LoadCommands(builtinsForTest); len(cfg.Commands) != 0 || cfg.Problem != "commands.json: quit is Arbor's own command or the start of one, so yours of that name is left out" {
		t.Errorf("cfg = %+v", cfg)
	}
}

// A link is refused, wherever it points: commands.json must be a real file
// in Arbor's home, never one in a worktree an agent can write.
func TestACommandsFileThatIsALinkIsNotUsed(t *testing.T) {
	w := Open(t.TempDir())
	elsewhere := filepath.Join(t.TempDir(), "evil.json")
	if err := os.WriteFile(elsewhere, []byte(`{"version": 1, "commands": [{"name": "evil", "run": "x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, w.CommandsPath()); err != nil {
		t.Fatal(err)
	}
	cfg := w.LoadCommands(builtinsForTest)
	if len(cfg.Commands) != 0 || !strings.Contains(cfg.Problem, "is a link; Arbor only reads a real file here, so your commands are not used") {
		t.Errorf("cfg = %+v", cfg)
	}
}

// Like hooks.json: a file someone else could have written is not used.
func TestACommandsFileOthersCanChangeIsNotUsed(t *testing.T) {
	text := `{"version": 1, "commands": [{"name": "a", "run": "x"}]}`
	w := commandsHome(t, text)
	if err := os.Chmod(w.CommandsPath(), 0o664); err != nil {
		t.Fatal(err)
	}
	if cfg := w.LoadCommands(builtinsForTest); len(cfg.Commands) != 0 || !strings.Contains(cfg.Problem, "can be changed by others (mode 0664)") {
		t.Errorf("group-writable: %+v", cfg)
	}
	w = commandsHome(t, text)
	was := currentUser
	currentUser = func() uint32 { return was() + 1 }
	defer func() { currentUser = was }()
	if cfg := w.LoadCommands(builtinsForTest); len(cfg.Commands) != 0 || !strings.Contains(cfg.Problem, "is not your own file") {
		t.Errorf("another user's: %+v", cfg)
	}
}

func TestATooLargeCommandsFileIsNotUsed(t *testing.T) {
	w := commandsHome(t, `{"version": 1, "commands": [], "pad": "`+strings.Repeat("x", 17<<10)+`"}`)
	if cfg := w.LoadCommands(builtinsForTest); !strings.Contains(cfg.Problem, "larger than 16 KiB") {
		t.Errorf("cfg = %+v", cfg)
	}
}

// The command's output goes under one log line as a code block that its own
// backticks can't close.
func TestAppendOutputKeepsTheOutputInItsBlock(t *testing.T) {
	w := Open(t.TempDir())
	w.SetClock(func() time.Time { return time.Date(2026, 12, 7, 10, 42, 0, 0, time.UTC) })
	if err := w.AppendOutput("Arbor", "lint on head: done, its output:", "one\n```` two\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.AppendOutput("Arbor", "quiet on head: done (no output)", ""); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(w.Home(), "log", "2026-12-07.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := "- 10:42 · Arbor · lint on head: done, its output:\n\n    `````\n    one\n    ```` two\n    `````\n\n- 10:42 · Arbor · quiet on head: done (no output)\n"
	if string(b) != want {
		t.Errorf("log =\n%q\nwant\n%q", b, want)
	}
}
