package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// TestSetupDryRunFakeHome runs "arbor setup --dry-run" against a throwaway
// HOME and CLAUDE_CONFIG_DIR. The files are read for real; the programs, the
// process list and tmux are fakes, so no real claude, tmux or session is
// asked anything.
func TestSetupDryRunFakeHome(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	claudeDir := filepath.Join(root, "claude-config")
	configDir := filepath.Join(root, "arborhome")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)

	shop := filepath.Join(home, "code", "shop")
	notes := filepath.Join(home, "notes")
	for _, d := range []string{filepath.Join(shop, ".git"), notes, filepath.Join(claudeDir, "projects", "shop")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, cwd := range map[string]string{"shop/a.jsonl": shop, "notes/b.jsonl": notes, crew.Slug(shop) + "/5e1b69be-0000.jsonl": shop} {
		path := filepath.Join(claudeDir, "projects", name)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		line := "{\"type\":\"mode\"}\n{\"type\":\"user\",\"cwd\":\"" + cwd + "\"}\n"
		if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	sys, err := realSetupSystem(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if sys.UserHome != home || sys.ClaudeDir != claudeDir || sys.ArborHome != configDir {
		t.Fatalf("setup reads home %q, Claude dir %q, Arbor home %q", sys.UserHome, sys.ClaudeDir, sys.ArborHome)
	}
	sys.TempDirs = nil // the test's own folders are temporary ones
	sys.LookPath = func(name string) (string, error) {
		if name == "gh" {
			return "", exec.ErrNotFound
		}
		return "/fake/" + name, nil
	}
	sys.Run = func(bin string, args ...string) (string, error) { return filepath.Base(bin) + " 9.9\n", nil }
	sys.Tmux = setupscan.ArborTmux(filepath.Join(root, "no-tmux-here")) // not installed: no Arbor server
	const start = "Sat Dec 5 08:00:00 2026"
	sys.Procs = func() ([]setupscan.Proc, error) {
		return []setupscan.Proc{
			{PID: 700, PPID: 1, TTY: "ttys001", Start: start, Command: "-zsh"},
			{PID: 701, PPID: 700, TTY: "ttys001", Start: start, Command: "claude --resume 5e1b69be-0000 --model sonnet"},
		}, nil
	}
	sys.Argv = func(pid int) ([]string, error) {
		return []string{"claude", "--resume", "5e1b69be-0000", "--model", "sonnet"}, nil
	}
	sys.Cwd = func(pid int) (string, error) { return shop, nil }

	var out, errOut bytes.Buffer
	if code := runSetup([]string{"--dry-run"}, &out, &errOut, sys); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	text := out.String()
	t.Log("\n" + text)
	for _, want := range []string{
		"ok       tmux: tmux 9.9",
		"missing  gh (optional)",
		"Claude sessions running now: 1",
		"conversation 5e1b69be in ~/code/shop, running in a terminal tab",
		"moves in when you quit it. Nothing happens to it while it runs; once its process has ended, an open Arbor window continues the same conversation (5e1b69be) in Arbor's tmux, in the same folder",
		"carries over: model sonnet, starts in your own Claude default mode",
		"[x] ~/code/shop",
		"[ ] ~/notes",
		"not a git repository, so not ticked",
		"Dry run: nothing was changed.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the checklist lacks %q", want)
		}
	}
	if _, err := os.Stat(configDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("setup made the Arbor home: %v", err)
	}

	// ~/.claude a link to the same folder: Arbor's start finds it there.
	if err := os.Symlink(claudeDir, filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runSetup([]string{"--dry-run"}, &out, &errOut, sys); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	for _, want := range []string{
		"moves in when you quit it. Nothing happens to it while it runs; once its process has ended, an open Arbor window continues the same conversation (5e1b69be) in Arbor's tmux, in the same folder",
		"carries over: model sonnet, starts in your own Claude default mode",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("with ~/.claude linked, the checklist lacks %q:\n%s", want, out.String())
		}
	}
	if err := os.Remove(filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if code := runSetupIO(nil, strings.NewReader("y\n"), "its input", &out, &errOut, sys); code != 0 || !strings.Contains(out.String(), "Nothing was changed: setup only changes something after you say yes, and its input is not a terminal.") {
		t.Errorf("arbor setup without a terminal: exit %d, output:\n%s", code, out.String())
	}
	if _, err := os.Stat(configDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("setup without a terminal made the Arbor home: %v", err)
	}
	// --dry-run in a terminal only looks, whatever is typed.
	out.Reset()
	if code := runSetupIO([]string{"--dry-run"}, strings.NewReader("y\n"), "", &out, &errOut, sys); code != 0 ||
		!strings.Contains(out.String(), "Dry run: nothing was changed.") || strings.Contains(out.String(), "y to add the ticked folders") {
		t.Errorf("--dry-run in a terminal: exit %d\n%s", code, out.String())
	}
	if _, err := os.Stat(configDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("--dry-run in a terminal made the Arbor home: %v", err)
	}
	if code := runSetup([]string{"now"}, &out, &errOut, sys); code != 2 {
		t.Errorf("an unexpected argument: exit %d, want 2", code)
	}
	if code := runSetup([]string{"--undo", "--dry-run"}, &out, &errOut, sys); code != 2 {
		t.Errorf("--undo --dry-run: exit %d, want 2", code)
	}
}

// fakeSetupHome is a throwaway HOME, CLAUDE_CONFIG_DIR and Arbor home (the
// Arbor home outside HOME, so a snapshot of HOME shows any write outside
// it), with a repository and a plain folder used lately, and fake programs,
// process list and tmux.
func fakeSetupHome(t *testing.T) (sys setupscan.System, home, configDir, shop, notes string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(root, "home")
	claudeDir := filepath.Join(home, ".claude")
	configDir = filepath.Join(root, "arborhome")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	shop = filepath.Join(home, "code", "shop")
	notes = filepath.Join(home, "notes")
	for _, d := range []string{filepath.Join(shop, ".git"), notes, filepath.Join(claudeDir, "projects", "x")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, cwd := range map[string]string{"x/a.jsonl": shop, "x/b.jsonl": notes} {
		line := "{\"type\":\"user\",\"cwd\":\"" + cwd + "\"}\n"
		if err := os.WriteFile(filepath.Join(claudeDir, "projects", name), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sys, err = realSetupSystem(configDir)
	if err != nil {
		t.Fatal(err)
	}
	sys.TempDirs = nil
	sys.LookPath = func(name string) (string, error) { return "/fake/" + name, nil }
	sys.Run = func(bin string, args ...string) (string, error) { return filepath.Base(bin) + " 9.9\n", nil }
	sys.Tmux = setupscan.ArborTmux(filepath.Join(root, "no-tmux-here"))
	sys.Procs = func() ([]setupscan.Proc, error) { return nil, nil }
	return sys, home, configDir, shop, notes
}

// homeFiles is every path below root with its mode, change time and
// contents.
func homeFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		entry := info.Mode().String() + " " + info.ModTime().String()
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry += " " + string(data)
		}
		out[path] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameFiles(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Errorf("%s changed %s, outside Arbor's home", what, p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s made %s, outside Arbor's home", what, p)
		}
	}
}

// TestSetupApplyAndUndo runs plain "arbor setup" as in a terminal, ticks the
// plain folder too and says yes, then "arbor setup --undo". Nothing outside
// the Arbor home changes, and /close's fix is only printed.
func TestSetupApplyAndUndo(t *testing.T) {
	sys, home, configDir, shop, notes := fakeSetupHome(t)
	before := homeFiles(t, home)

	var out, errOut bytes.Buffer
	if code := runSetupIO(nil, strings.NewReader("2\nq\n"), "", &out, &errOut, sys); code != 0 || !strings.Contains(out.String(), "Quit: nothing was changed.") {
		t.Fatalf("quit: exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(configDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("quitting wrote the Arbor home: %v", err)
	}

	out.Reset()
	if code := runSetupIO(nil, strings.NewReader("2\ny\n"), "", &out, &errOut, sys); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	text := out.String()
	t.Log("\n" + text)
	for _, want := range []string{
		"Nothing is changed until you say yes at the end.",
		" 1 [x] ~/code/shop",
		" 2 [ ] ~/notes",
		" 2 [x] ~/notes",
		"added    ~/code/shop, as project shop",
		"added    ~/notes, as project notes",
		"2 projects added.",
		"\"arbor setup --undo\" takes the projects setup added off Arbor's list again.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the run lacks %q", want)
		}
	}
	ws := workspace.Open(configDir)
	for _, dir := range []string{shop, notes} {
		if _, ok, err := ws.FindProject(dir); err != nil || !ok {
			t.Errorf("%s is not a project: %v", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(configDir, "setup.json")); err != nil {
		t.Errorf("no setup.json: %v", err)
	}
	sameFiles(t, "setup", before, homeFiles(t, home))

	// Not a terminal: --undo only says what it would do.
	out.Reset()
	if code := runSetupIO([]string{"--undo"}, strings.NewReader("y\n"), "its input", &out, &errOut, sys); code != 0 ||
		!strings.Contains(out.String(), "would take these projects") || !strings.Contains(out.String(), "~/code/shop (project shop)") {
		t.Errorf("undo without a terminal: exit %d\n%s", code, out.String())
	}
	if _, ok, _ := ws.FindProject(shop); !ok {
		t.Errorf("undo without a terminal removed a project")
	}

	out.Reset()
	if code := runSetupIO([]string{"--undo"}, strings.NewReader(""), "", &out, &errOut, sys); code != 0 {
		t.Fatalf("undo: exit %d\n%s%s", code, out.String(), errOut.String())
	}
	text = out.String()
	t.Log("\n" + text)
	for _, want := range []string{"removed  ~/code/shop (project shop) from Arbor's list", "removed  ~/notes (project notes)", "an Arbor window open now stops listing it; its saved data stays, and adding the folder again brings it back",
		"Kept: each removed project's saved data", "Setup's record (setup.json) is gone"} {
		if !strings.Contains(text, want) {
			t.Errorf("the undo lacks %q", want)
		}
	}
	for _, dir := range []string{shop, notes} {
		if _, ok, _ := ws.FindProject(dir); ok {
			t.Errorf("%s is still a project", dir)
		}
	}
	sameFiles(t, "setup --undo", before, homeFiles(t, home))

	out.Reset()
	if code := runSetupIO([]string{"--undo"}, strings.NewReader(""), "", &out, &errOut, sys); code != 0 || !strings.Contains(out.String(), "Nothing to undo") {
		t.Errorf("a second undo: exit %d\n%s", code, out.String())
	}
}

// "arbor setup | cat": the output is the end that is not a terminal, and
// setup says so.
func TestSetupSaysWhichEndIsNotATerminal(t *testing.T) {
	sys, _, configDir, _, _ := fakeSetupHome(t)
	var out, errOut bytes.Buffer
	if code := runSetupIO(nil, strings.NewReader("y\n"), "its output", &out, &errOut, sys); code != 0 ||
		!strings.Contains(out.String(), "and its output is not a terminal") || strings.Contains(out.String(), "its input") {
		t.Errorf("exit %d\n%s", code, out.String())
	}
	if _, err := os.Stat(configDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("setup wrote the Arbor home: %v", err)
	}
}

// What Ctrl-C during --undo says names the projects removed so far and the
// ones still listed.
func TestUndoStopLineNamesProjects(t *testing.T) {
	sys, _, configDir, _, notes := fakeSetupHome(t)
	var out, errOut bytes.Buffer
	if code := runSetupIO(nil, strings.NewReader("2\ny\n"), "", &out, &errOut, sys); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	ws := workspace.Open(configDir)
	p, _, _ := ws.FindProject(notes)
	if err := ws.SetAgentFiling("work-1", p.ID); err != nil {
		t.Fatal(err)
	}
	before, _, _ := setupscan.LoadRecord(configDir)
	if got := undoStopLine(sys, before, nil, nil); got != "Stopped. Still on Arbor's list: ~/code/shop (shop), ~/notes (notes); \"arbor setup --undo\" again takes up the ones setup added." {
		t.Errorf("before any removal: %q", got)
	}
	var line string
	if _, err := setupscan.Undo(ws, func(workspace.Project, []string) bool {
		line = undoStopLine(sys, before, nil, nil) // where Ctrl-C at notes' question stops
		return false
	}); err != nil {
		t.Fatal(err)
	}
	want := "Stopped. Removed, and they stay removed: ~/code/shop (shop). Still on Arbor's list: ~/notes (notes); \"arbor setup --undo\" again takes up the ones setup added."
	if line != want {
		t.Errorf("stop line\n got %q\nwant %q", line, want)
	}
}

// Ctrl-C while setup writes waits for the write, then says what was done:
// the projects added (and that --undo takes them back) and the session
// left waiting to move in, never "nothing was changed". The interrupt is
// sent from inside the write (the beforeAdd hook), in a child process,
// since the interrupt ends the process.
func TestSetupInterruptWhileWritingSaysWhatItDid(t *testing.T) {
	if os.Getenv("ARBOR_TEST_SETUP_INTERRUPT") != "" {
		sys, _, _, shop, _ := fakeSetupHome(t)
		const start = "Sat Dec 5 08:00:00 2026"
		sys.Procs = func() ([]setupscan.Proc, error) {
			return []setupscan.Proc{
				{PID: 700, PPID: 1, TTY: "ttys001", Start: start, Command: "-zsh"},
				{PID: 701, PPID: 700, TTY: "ttys001", Start: start, Command: "claude --resume 5e1b69be-0000 --model sonnet"},
			}, nil
		}
		sys.Argv = func(int) ([]string, error) {
			return []string{"claude", "--resume", "5e1b69be-0000", "--model", "sonnet"}, nil
		}
		sys.Cwd = func(int) (string, error) { return shop, nil }
		saved := filepath.Join(sys.ClaudeDir, "projects", crew.Slug(shop), "5e1b69be-0000.jsonl")
		_ = os.MkdirAll(filepath.Dir(saved), 0o755)
		if err := os.WriteFile(saved, []byte("{\"type\":\"user\"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sent := false
		setupscan.SetBeforeAdd(func(string) {
			if !sent {
				sent = true
				_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
				time.Sleep(300 * time.Millisecond) // the interrupt arrives while setup writes
			}
		})
		defer catchSetupInterrupt(os.Stdout)()
		runSetupIO(nil, strings.NewReader("2 3\ny\n"), "", os.Stdout, os.Stderr, sys)
		time.Sleep(10 * time.Second) // the interrupt ends the process first
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSetupInterruptWhileWritingSaysWhatItDid$")
	cmd.Env = append(os.Environ(), "ARBOR_TEST_SETUP_INTERRUPT=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 130 {
		t.Fatalf("the child ended with %v, want exit 130:\n%s", err, out)
	}
	text := string(out)
	want := "Stopped. Added to Arbor's list: ~/code/shop (shop), ~/notes (notes); \"arbor setup --undo\" takes them back." +
		" Waiting to move in when you quit them: conversation 5e1b69be in ~/code/shop; \"arbor setup\" again lets you cancel that, \"arbor setup --undo\" cancels every waiting move."
	if !strings.Contains(text, want) || strings.Contains(text, "nothing was changed") {
		t.Errorf("Ctrl-C while writing said:\n%s\nwant the line %q", text, want)
	}
}

// The stop line of a take-over, of cancelled moves, and of a write that
// changed nothing.
func TestApplyStopLine(t *testing.T) {
	home := "/Users/someone"
	inpane := setupscan.Session{Cwd: home + "/code/shop", Carry: setupscan.Carry{Name: "inpane"}} // in a project already: no Folder
	res := setupscan.Result{
		Adopted:   []setupscan.SessionDone{{Session: inpane}},
		Cancelled: []setupscan.Move{{Cwd: home + "/notes", SessionID: "0a4b2298-7890"}},
	}
	if got := applyStopLine(home, "/no/arbor/home", res, nil); got != "Stopped. Taken over where they run (no restart): \"inpane\" in ~/code/shop. Cancelled, they will not move in: ~/notes (conversation 0a4b2298)." {
		t.Errorf("got %q", got)
	}
	// Sessions are named as on the checklist, also the ones still starting
	// and the ones not brought in.
	res = setupscan.Result{
		Moving:        []setupscan.SessionDone{{Session: setupscan.Session{Cwd: home + "/other", SessionID: "f21d68f1-aaaa", Carry: setupscan.Carry{Name: "skipper"}}}},
		StillStarting: []setupscan.Move{{Cwd: home + "/far", SessionID: "bd2e30f6-bbbb", Carry: setupscan.Carry{Name: "far2"}}},
		SessionFailed: []setupscan.SessionFailure{{Session: setupscan.Session{Cwd: home + "/empty", SessionID: "c0ffee00-cccc"}, Err: errors.New("nothing saved yet")}},
	}
	got := applyStopLine(home, "/no/arbor/home", res, nil)
	for _, want := range []string{
		"Waiting to move in when you quit them: \"skipper\" in ~/other;",
		"Not cancelled, an Arbor window is starting them right now: \"far2\" in ~/far (conversation bd2e30f6).",
		"Not brought in: conversation c0ffee00 in ~/empty (nothing saved yet).",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the stop line lacks %q:\n%s", want, got)
		}
	}
	res = setupscan.Result{Added: []workspace.Project{{Name: "shop", Path: home + "/code/shop"}}}
	if got := applyStopLine(home, "/no/arbor/home", res, errors.New("disk full")); !strings.Contains(got, "setup could not note them, so \"arbor setup --undo\" will not take them back") {
		t.Errorf("got %q", got)
	}
	if got := applyStopLine(home, "/no/arbor/home", setupscan.Result{}, nil); got != "Quit: nothing was changed." {
		t.Errorf("got %q", got)
	}
}

// fakeWaitingMove makes setup take notes and shop in and leave one session
// of shop waiting to move in (the process it waits for runs on).
func fakeWaitingMove(sys *setupscan.System, shop string) {
	const start = "Sat Dec 5 08:00:00 2026"
	sys.Procs = func() ([]setupscan.Proc, error) {
		return []setupscan.Proc{
			{PID: 700, PPID: 1, TTY: "ttys001", Start: start, Command: "-zsh"},
			{PID: 701, PPID: 700, TTY: "ttys001", Start: start, Command: "claude --resume 5e1b69be-0000 --model sonnet"},
		}, nil
	}
	sys.Argv = func(int) ([]string, error) {
		return []string{"claude", "--resume", "5e1b69be-0000", "--model", "sonnet"}, nil
	}
	sys.Cwd = func(int) (string, error) { return shop, nil }
}

func saveFakeConversation(t *testing.T, sys setupscan.System, shop string) {
	t.Helper()
	saved := filepath.Join(sys.ClaudeDir, "projects", crew.Slug(shop), "5e1b69be-0000.jsonl")
	_ = os.MkdirAll(filepath.Dir(saved), 0o755)
	if err := os.WriteFile(saved, []byte("{\"type\":\"user\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// When the apply fails after the projects were noted in setup.json (here the
// write of the waiting moves), --undo does still take them back, and neither
// the printed line nor the Ctrl-C line may say it will not.
func TestSetupApplyErrorAfterProjectsNotedSaysUndoStillWorks(t *testing.T) {
	sys, home, configDir, shop, _ := fakeSetupHome(t)
	fakeWaitingMove(&sys, shop)
	saveFakeConversation(t, sys, shop)
	setupscan.SetBeforeAdd(func(string) {
		// A directory where pending-moves.json goes: its write fails.
		_ = os.MkdirAll(setupscan.MovesPath(configDir), 0o755)
	})
	defer setupscan.SetBeforeAdd(nil)
	var out, errOut bytes.Buffer
	if code := runSetupIO(nil, strings.NewReader("2 3\ny\n"), "", &out, &errOut, sys); code != 1 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if strings.Contains(errOut.String(), "will not take them back") || !strings.Contains(errOut.String(), "--undo still takes them back") {
		t.Errorf("stderr:\n%s", errOut.String())
	}
	ws := workspace.Open(configDir)
	rec, _, _ := setupscan.LoadRecord(configDir)
	res := setupscan.Result{}
	for _, a := range rec.Added {
		p, _, _ := ws.FindProject(a.Path)
		res.Added = append(res.Added, p)
	}
	if len(res.Added) == 0 {
		t.Fatal("no project was added")
	}
	got := applyStopLine(home, configDir, res, errors.New("disk full"))
	if strings.Contains(got, "will not take them back") || !strings.Contains(got, "still takes them back") {
		t.Errorf("stop line: %q", got)
	}
}

// Ctrl-C at the first question of --undo, after the waiting moves were
// cancelled, says so instead of "Nothing was changed".
func TestUndoStopLineSaysWhichMovesWereCancelled(t *testing.T) {
	sys, home, configDir, shop, notes := fakeSetupHome(t)
	fakeWaitingMove(&sys, shop)
	saveFakeConversation(t, sys, shop)
	var out, errOut bytes.Buffer
	if code := runSetupIO(nil, strings.NewReader("2 3\ny\n"), "", &out, &errOut, sys); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	ws := workspace.Open(configDir)
	p, _, _ := ws.FindProject(notes)
	if err := ws.SetAgentFiling("work-1", p.ID); err != nil {
		t.Fatal(err)
	}
	before, _, _ := setupscan.LoadRecord(configDir)
	movesBefore, _ := setupscan.LoadMoves(configDir)
	if len(movesBefore) != 1 {
		t.Fatalf("waiting moves: %d", len(movesBefore))
	}
	var line string
	if _, err := setupscan.UndoAll(ws, sys, func(workspace.Project, []string) bool {
		line = undoStopLine(sys, before, movesBefore, nil)
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "Cancelled, they will not move in: "+setupscan.MoveLabel(movesBefore[0], home)) || strings.Contains(line, "Nothing was changed") {
		t.Errorf("stop line: %q", line)
	}
}

// A setup.json that can't be read is not "noted": the line must not claim
// --undo takes the projects back.
func TestAddedNotedFalseWhenRecordUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(setupscan.RecordPath(dir), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if addedNoted(dir, setupscan.Result{Added: []workspace.Project{{ID: "p1", Name: "shop"}}}) {
		t.Error("an unreadable record counted as noting the project")
	}
}

// Ctrl-C at --undo after only the list of dropped moves was cleared says so,
// not "Nothing was changed".
func TestUndoStopLineSaysDroppedListWasCleared(t *testing.T) {
	sys, _, configDir, _, _ := fakeSetupHome(t)
	sys.Now = time.Now
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	d := setupscan.DroppedMove{SessionID: "5e1b69be-0000", Cwd: filepath.Join(t.TempDir(), "x"), Why: "its folder is gone", At: time.Now().Add(-time.Hour)}
	data, _ := json.Marshal(map[string]any{"dropped": []setupscan.DroppedMove{d}})
	if err := os.WriteFile(setupscan.MovesPath(configDir), data, 0o600); err != nil {
		t.Fatal(err)
	}
	droppedBefore, _ := setupscan.LoadDropped(configDir, time.Now())
	if len(droppedBefore) != 1 {
		t.Fatalf("dropped before: %d", len(droppedBefore))
	}
	if _, err := setupscan.UndoAll(workspace.Open(configDir), sys, func(workspace.Project, []string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	got := undoStopLine(sys, setupscan.Record{}, nil, droppedBefore)
	if !strings.Contains(got, "list of dropped moves was cleared") || strings.Contains(got, "Nothing was changed") {
		t.Errorf("stop line: %q", got)
	}
}
