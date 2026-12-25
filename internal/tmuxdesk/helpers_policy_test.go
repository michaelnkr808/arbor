package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestEverySourceOfTheBanIsRead(t *testing.T) {
	for what, c := range map[string]struct {
		file, text string
		off        bool
	}{
		"the settings the server sent":        {"remote-settings.json", "{\"disableSideloadFlags\": true}", true},
		"the same inside another object":      {"remote-settings.json", "{\"settings\": {\"disableSideloadFlags\": true}}", true},
		"the server's, and it is not on":      {"remote-settings.json", "{\"disableSideloadFlags\": false}", false},
		"the server's, and it can't be read":  {"remote-settings.json", "{", false},
		"a macOS profile":                     {"profile.plist", "true", true},
		"a macOS profile, and it is not on":   {"profile.plist", "false", false},
		"a macOS profile with nothing of it":  {"profile.plist", "", false},
		"the owner's own settings do not ban": {"settings.json", "{\"disableSideloadFlags\": true}", false},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := helpersRig(t, litFile("Lit search"))
			path := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), c.file)
			writeOwn(t, path, c.text)
			was := preferenceSays
			t.Cleanup(func() { preferenceSays = was })
			managedPreferences = func() []string {
				return []string{filepath.Join(filepath.Dir(path), "gone.plist"), filepath.Join(filepath.Dir(path), "profile.plist")}
			}
			preferenceSays = func(path, key string) bool {
				data, _ := os.ReadFile(path)
				return key == "disableSideloadFlags" && string(data) == "true"
			}
			_, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
			if slices.Contains(args, "--plugin-dir") == c.off {
				t.Errorf("%q", args)
			}
			notes := strings.Join(TakeHelperNotes(), "\n")
			if strings.Contains(notes, "disableSideloadFlags") != c.off || c.off != (notes != "") {
				t.Errorf("notes %q", notes)
			}
			if data, _ := os.ReadFile(path); string(data) != c.text {
				t.Errorf("the file was changed: %s", data)
			}
		})
	}
}

func TestAProfilesFileIsReadWithPlutil(t *testing.T) {
	if _, err := os.Stat("/usr/bin/plutil"); err != nil {
		t.Skip("plutil is a macOS program")
	}
	for value, want := range map[string]bool{"<true/>": true, "<false/>": false} {
		path := filepath.Join(t.TempDir(), "com.anthropic.claudecode.plist")
		text := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\"><dict><key>disableSideloadFlags</key>" + value + "</dict></plist>\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := preferenceSays(path, sideloadKey); got != want {
			t.Errorf("%s: %v", value, got)
		}
		if data, _ := os.ReadFile(path); string(data) != text || preferenceSays(path, "another") {
			t.Errorf("%s: the file changed, or another key is on", value)
		}
	}
}

func refusingClaude(t *testing.T, says string, code int) (*Desk, func(args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := helpersRig(t, litFile("Lit search"))
	helperWatch, helperWatchGap = 8*time.Second, 50*time.Millisecond
	gap := 300 * time.Millisecond
	t.Cleanup(func() { helperWatchGap = gap })
	stub := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = --plugin-dir ]; then sleep 1; echo '%s' >&2; exit %d; fi\ndone\nexec sleep 60\n", says, code)
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin, d.ClaudeBin, d.Socket = real, stub, fmt.Sprintf("arbor-refused-%d", rand.Intn(1_000_000))
	d.Timeout, d.StartTimeout = 10*time.Second, 10*time.Second
	tmux := func(args ...string) string {
		cmd := exec.Command(real, append([]string{"-L", d.Socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(cleanEnv(), "TMUX=")
		out, _ := cmd.CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	tmux("new-session", "-d", "-s", "keeper", "sleep", "120")
	t.Cleanup(func() {
		for _, name := range strings.Fields(tmux("list-sessions", "-F", "#{session_name}")) {
			tmux("kill-session", "-t", "="+name)
		}
	})
	return d, tmux
}

const refusal = "--plugin-dir is disabled by your organization'\\''s managed settings (disableSideloadFlags)"

func TestAStartClaudeCodeRefusesIsFollowedByOneWithoutTheWorkers(t *testing.T) {
	d, tmux := refusingClaude(t, refusal, 1)
	name, err := d.Start(context.Background(), StartOptions{Name: "first", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the refusal to be noticed", 15*time.Second, func() bool { return refusedLately(HelpersDir, time.Now()) })
	waitFor(t, "the ended session to go", 10*time.Second, func() bool {
		return !slices.Contains(strings.Fields(tmux("list-sessions", "-F", "#{session_name}")), name)
	})
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "did not start") || !strings.Contains(notes, "Start the agent again") {
		t.Errorf("notes %q", notes)
	}
	second, err := d.Start(context.Background(), StartOptions{Name: "second", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "ended at once") || !strings.Contains(notes, "disableSideloadFlags") {
		t.Errorf("notes %q", notes)
	}
	time.Sleep(1500 * time.Millisecond)
	if !slices.Contains(strings.Fields(tmux("list-sessions", "-F", "#{session_name}")), second) {
		t.Error("the second start did not stay up")
	}
	if a := d.HelperAnswers(context.Background())["claudecode"]; len(a.Calls) != 0 || !strings.Contains(a.None, "disableSideloadFlags") {
		t.Errorf("the page's answer: %+v", a)
	}
}

func TestAClaudeCodeThatEndsForAnotherReasonKeepsTheWorkers(t *testing.T) {
	d, tmux := refusingClaude(t, "--mcp-config is disabled (disableSideloadFlags)", 1)
	name, err := d.Start(context.Background(), StartOptions{Name: "first", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the ended session to go", 15*time.Second, func() bool {
		return !slices.Contains(strings.Fields(tmux("list-sessions", "-F", "#{session_name}")), name)
	})
	if refusedLately(HelpersDir, time.Now()) || len(TakeHelperNotes()) != 0 {
		t.Error("another failure was taken for the ban")
	}
}

func TestTheWatchLeavesTheOwnersPaneSettingAsItWas(t *testing.T) {
	d, tmux := refusingClaude(t, refusal, 1)
	for _, own := range []string{"off", "on"} {
		tmux("set-option", "-g", "remain-on-exit", own)
		pane := tmux("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "calm-"+own, "sleep", "60")
		d.watchHelperStart(pane, HelpersDir, 300*time.Millisecond, 50*time.Millisecond)
		if got := tmux("display-message", "-p", "-t", pane, "#{remain-on-exit}"); got != own {
			t.Errorf("remain-on-exit is %q, want %q", got, own)
		}
		if got := tmux("show-options", "-p", "-t", pane); strings.Contains(got, "remain-on-exit") {
			t.Errorf("a setting was left on the pane: %q", got)
		}
	}
}

func TestAWatchArborLeftBehindIsFinishedLater(t *testing.T) {
	d, tmux := refusingClaude(t, refusal, 1)
	if err := os.MkdirAll(HelpersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pane := func(name string, words ...string) string {
		return tmux(append([]string{"new-session", "-d", "-P", "-F", "#{pane_id}", "-s", name}, words...)...)
	}
	left := func(name string, end time.Time, words ...string) string {
		p := pane(name, words...)
		if mark, err := d.holdHelperPane(p, end); err != nil || mark == "" {
			t.Fatalf("%q %v", mark, err)
		}
		return p
	}
	options := func(p string) string { return tmux("show-options", "-p", "-t", p) }
	past := time.Now().Add(-time.Hour)
	alive := left("alive", past, "sleep", "60")
	young := left("young", time.Now().Add(1500*time.Millisecond), "sleep", "60")
	ended := left("ended", past, "sh", "-c", "sleep 1; echo '--plugin-dir is disabled (disableSideloadFlags)'; exit 1")
	own := pane("own", "sh", "-c", "sleep 1; exit 1")
	tmux("set-option", "-p", "-t", own, "remain-on-exit", "failed")
	waitFor(t, "the programs to end", 10*time.Second, func() bool {
		return tmux("display-message", "-p", "-t", ended, "#{pane_dead}") == "1" && tmux("display-message", "-p", "-t", own, "#{pane_dead}") == "1"
	})
	d.finishHelperWatches(HelpersDir, helperWatch, helperWatchGap, false)
	if got := options(alive); got != "" {
		t.Errorf("left on the pane: %q", got)
	}
	if got := options(young); !strings.Contains(got, "remain-on-exit failed") {
		t.Errorf("a watch still going on was ended: %q", got)
	}
	if panes := strings.Fields(tmux("list-panes", "-a", "-F", "#{pane_id}")); slices.Contains(panes, ended) || !slices.Contains(panes, own) || !slices.Contains(panes, alive) {
		t.Errorf("panes %q: ended %s, own %s, alive %s", panes, ended, own, alive)
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "did not start") || !refusedLately(HelpersDir, time.Now()) {
		t.Errorf("the refusal went unsaid: %q", notes)
	}
	d.FinishHelperWatches(HelpersDir)
	if got := options(young); got != "" {
		t.Errorf("left on the pane: %q", got)
	}
}

func TestTheReasonIsSaidAtEveryStartItHoldsFor(t *testing.T) {
	d, _ := helpersRig(t, "---\nname: Gone\nkind: worker\nwhen: x\nprompt_file: /nowhere/x.md\n---\n", litFile("Lit search"))
	if err := os.MkdirAll(HelpersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := rememberRefused(HelpersDir); err != nil {
		t.Fatal(err)
	}
	for _, id := range workspace.RoleBackends() {
		k := programs.ByID(id)
		for n := range 3 {
			preparedArgs(t, d, StartOptions{Program: k.Program, Name: "x", Dir: t.TempDir()})
			notes := strings.Join(TakeHelperNotes(), "\n")
			if strings.Contains(notes, "its prompt file was not found") != k.Has(programs.WorkerHelpers) || strings.Contains(notes, "for a day") != (id == "claudecode") {
				t.Errorf("%s, start %d: %q", id, n+1, notes)
			}
		}
	}
}

func TestAnAgentThatDidNotStartIsSaidBeforeTheOtherReasons(t *testing.T) {
	ResetHelperNotes()
	t.Cleanup(ResetHelperNotes)
	for i := range 20 {
		noteHelpers(fmt.Sprint("reason ", i))
	}
	noteHelpersFirst("did not start")
	noteHelpersFirst("did not start")
	if notes := TakeHelperNotes(); len(notes) != 21 || notes[0] != "did not start" {
		t.Errorf("%q", notes)
	}
}

func TestARefusalIsForgottenAfterADay(t *testing.T) {
	helpersRig(t, litFile("Lit search"))
	if err := os.MkdirAll(HelpersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := rememberRefused(HelpersDir); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if !refusedLately(HelpersDir, now) || refusedLately(HelpersDir, now.Add(25*time.Hour)) || refusedLately("", now) {
		t.Error("the day is not kept")
	}
	PruneHelpers(HelpersDir, []string{"zsh"}, now.Add(48*time.Hour))
	if _, err := os.Stat(filepath.Join(HelpersDir, refusedFile)); err != nil {
		t.Error("the sweep of the folders took the note")
	}
}
