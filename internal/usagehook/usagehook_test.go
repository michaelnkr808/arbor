package usagehook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const sample = `{"model":{"id":"claude-haiku-5-5","display_name":"Haiku 5.5"},
"context_window":{"used_percentage":6},
"rate_limits":{"five_hour":{"used_percentage":12.4,"resets_at":1794873600},
"seven_day":{"used_percentage":44,"resets_at":1795000000}}}`

func run(t *testing.T, home, input string, now time.Time) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code := RunCommand([]string{"--config-dir", home}, strings.NewReader(input), &out, now)
	return strings.TrimSpace(out.String()), code
}

func TestStatusLineSavesFiguresAndPrintsOneLine(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	line, code := run(t, home, sample, now)
	if code != 0 || line != "Haiku 5.5 · ctx 6% · 5h 12% · week 44%" {
		t.Fatalf("code %d line %q", code, line)
	}
	got, err := workspace.Open(home).ClaudeUsage()
	if err != nil {
		t.Fatal(err)
	}
	five, week := got["five_hour"], got["seven_day"]
	if five.Label != "5 hours" || five.Used < 0.123 || five.Used > 0.125 || week.Label != "week" || week.Used != 0.44 {
		t.Errorf("saved = %+v", got)
	}
	if week.ResetsAt.Unix() != 1795000000 || !week.SeenAt.Equal(now) {
		t.Errorf("week = %+v", week)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "write-*.tmp")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestStatusLineNewestWinsAndMissingWindowKeepsItsFigure(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	run(t, home, sample, now)
	// An older report must not replace the saved figure.
	run(t, home, `{"rate_limits":{"seven_day":{"used_percentage":90}}}`, now.Add(-time.Hour))
	got, _ := workspace.Open(home).ClaudeUsage()
	if got["seven_day"].Used != 0.44 {
		t.Errorf("an older figure replaced a newer one: %+v", got["seven_day"])
	}
	// A newer report with only the week keeps the 5-hour figure.
	run(t, home, `{"rate_limits":{"seven_day":{"used_percentage":50}}}`, now.Add(time.Minute))
	got, _ = workspace.Open(home).ClaudeUsage()
	if got["seven_day"].Used != 0.5 || got["five_hour"].Used < 0.12 {
		t.Errorf("after a newer week-only report: %+v", got)
	}
}

func TestStatusLineBadInputNeverFails(t *testing.T) {
	home := t.TempDir()
	for _, in := range []string{"", "not json", "[]", `{"rate_limits":{"seven_day":{"used_percentage":"x"}}}`, "{}"} {
		line, code := run(t, home, in, time.Now())
		if code != 0 || line == "" || strings.Contains(line, "\n") {
			t.Errorf("input %q: code %d line %q", in, code, line)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "claude_usage.json")); err == nil {
		t.Error("bad input wrote a usage file")
	}
}

func TestShellQuoteHandlesSpacesAndQuotes(t *testing.T) {
	if got := ShellQuote("/Users/me x/arbor"); got != `'/Users/me x/arbor'` {
		t.Errorf("got %s", got)
	}
	if got := ShellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("got %s", got)
	}
}

func TestSettingsInjectsQuotedCommandWithConfigDir(t *testing.T) {
	s := Settings("/Applications/My Tools/arbor", "/tmp/a home", t.TempDir(), t.TempDir())
	var parsed struct {
		StatusLine struct{ Type, Command string }
	}
	if err := json.Unmarshal([]byte(s), &parsed); err != nil {
		t.Fatalf("not JSON: %v: %s", err, s)
	}
	want := `'/Applications/My Tools/arbor' statusline --config-dir '/tmp/a home'`
	if parsed.StatusLine.Type != "command" || parsed.StatusLine.Command != want {
		t.Errorf("got %+v", parsed.StatusLine)
	}
	if Settings("", "", t.TempDir(), t.TempDir()) != "" {
		t.Error("settings without an executable")
	}
}

func TestSettingsSkippedWhenTheOwnerHasAStatusLine(t *testing.T) {
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, file := range map[string]func(home, proj string) string{
		"user":          func(h, _ string) string { return filepath.Join(h, ".claude", "settings.json") },
		"project":       func(_, p string) string { return filepath.Join(p, ".claude", "settings.json") },
		"project local": func(_, p string) string { return filepath.Join(p, ".claude", "settings.local.json") },
	} {
		home, proj := t.TempDir(), t.TempDir()
		if Settings("/bin/arbor", "", home, proj) == "" {
			t.Fatalf("%s: no settings with no files", name)
		}
		write(file(home, proj), `{"statusLine":{"type":"command","command":"x"}}`)
		if Settings("/bin/arbor", "", home, proj) != "" {
			t.Errorf("%s: injected over the owner's status line", name)
		}
		write(file(home, proj), `{"theme":"dark"}`)
		if Settings("/bin/arbor", "", home, proj) == "" {
			t.Errorf("%s: skipped although there is no status line", name)
		}
		write(file(home, proj), `{ broken`)
		if Settings("/bin/arbor", "", home, proj) != "" {
			t.Errorf("%s: a file that does not parse should skip", name)
		}
	}
}

// Two agents' status lines can save at the same moment. The read, the
// compare and the write happen under a lock, so the file never ends with the
// older figure, whichever writer goes last.
func TestTwoWritersAtOnceNeverLeaveTheOlderFigure(t *testing.T) {
	base := time.Unix(1794800000, 0)
	for round := 0; round < 200; round++ {
		home := t.TempDir()
		older := map[string]workspace.UsageFigure{keyFiveHour: {Label: "5 hours", Used: 0.1, SeenAt: base}}
		newer := map[string]workspace.UsageFigure{keyFiveHour: {Label: "5 hours", Used: 0.2, SeenAt: base.Add(time.Second)}}
		start := make(chan struct{})
		done := make(chan error, 2)
		for _, f := range []map[string]workspace.UsageFigure{older, newer} {
			go func() {
				<-start
				done <- save(home, f)
			}()
		}
		close(start)
		for i := 0; i < 2; i++ {
			if err := <-done; err != nil {
				t.Fatalf("round %d: save: %v", round, err)
			}
		}
		got, err := workspace.Open(home).ClaudeUsage()
		if err != nil {
			t.Fatal(err)
		}
		if f := got[keyFiveHour]; !f.SeenAt.Equal(newer[keyFiveHour].SeenAt) {
			t.Fatalf("round %d: the file holds the figure seen at %v, want the newer one", round, f.SeenAt)
		}
	}
}

// When CLAUDE_CONFIG_DIR is set, Claude Code reads its user settings there,
// so a statusLine in that settings.json is the owner's own and is kept.
func TestAStatusLineInTheClaudeConfigDirIsSeen(t *testing.T) {
	userHome, projectDir, configDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if HasOwnStatusLine(userHome, projectDir) {
		t.Fatal("an empty config folder counts as a status line")
	}
	if err := os.WriteFile(filepath.Join(configDir, "settings.json"), []byte(`{"statusLine":{"type":"command","command":"mine"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasOwnStatusLine(userHome, projectDir) {
		t.Error("a statusLine in $CLAUDE_CONFIG_DIR/settings.json was not seen")
	}
	if got := Settings("/Users/me/bin/arbor", "", userHome, projectDir); got != "" {
		t.Errorf("Settings replaced the owner's status line: %s", got)
	}
}
