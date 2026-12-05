package keys

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	good := []struct {
		line string
		want []string
	}{
		{"gemini", []string{"gemini"}},
		{"  gemini   -p  review  ", []string{"gemini", "-p", "review"}},
		{`gemini -p "review this diff"`, []string{"gemini", "-p", "review this diff"}},
		{`/opt/bin/my-checker 'a b' "c \"d\" \\e"`, []string{"/opt/bin/my-checker", "a b", `c "d" \e`}},
		{`x a\ b`, []string{"x", "a b"}},
		{`x ''`, []string{"x", ""}},
		// Shell syntax is only characters: no shell ever reads the line.
		{"x ; rm -rf / $(touch y) `z` | a && b > c", []string{"x", ";", "rm", "-rf", "/", "$(touch", "y)", "`z`", "|", "a", "&&", "b", ">", "c"}},
		{`x 'it'\''s'`, []string{"x", "it's"}},
	}
	for _, c := range good {
		got, err := SplitCommand(c.line)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("SplitCommand(%q) = %q, %v; want %q", c.line, got, err, c.want)
		}
	}
	for _, line := range []string{"", "   ", `x "open`, "x 'open", "x\ny", "x\ty", "-x", "./checker", "bin/checker", "~/bin/checker"} {
		if got, err := SplitCommand(line); err == nil {
			t.Errorf("SplitCommand(%q) = %q, want an error", line, got)
		}
	}
}

func TestJoinCommandRoundTrips(t *testing.T) {
	for _, words := range [][]string{
		{"gemini"},
		{"gemini", "-p", "review this"},
		{"/usr/bin/x", "", "it's", `a"b`, `c\d`, "$(touch y)", ";"},
	} {
		line := JoinCommand(words)
		back, err := SplitCommand(line)
		if err != nil || !slices.Equal(back, words) {
			t.Errorf("JoinCommand(%q) = %q, read back as %q, %v", words, line, back, err)
		}
	}
}

// The checker choice and its command are saved and read back, an old file
// is Codex, and a hand-edited unknown value is Codex too.
func TestCheckerSettingsRoundTrip(t *testing.T) {
	if c := DefaultSettings().Checker(); c != CheckerCodex {
		t.Errorf("default checker %q", c)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	s := DefaultSettings()
	s.OutsideChecker = CheckerCustom
	s.OutsideCommand = []string{"gemini", "-p", "a b"}
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	back, err := LoadSettings(path)
	if err != nil || back.Checker() != CheckerCustom || !slices.Equal(back.OutsideCommand, s.OutsideCommand) {
		t.Fatalf("read back %q %q, %v", back.OutsideChecker, back.OutsideCommand, err)
	}
	clone := back.Clone()
	clone.OutsideCommand[0] = "changed"
	if back.OutsideCommand[0] != "gemini" {
		t.Error("Clone shares the command's words")
	}
	raw, _ := json.Marshal(map[string]any{"outside_checker": "gemini-typo"})
	_ = os.WriteFile(path, raw, 0o600)
	if back, _ := LoadSettings(path); back.Checker() != CheckerCodex {
		t.Errorf("unknown value read as %q", back.Checker())
	}
	_ = os.WriteFile(path, []byte(`{"outside_checker":"off"}`), 0o600)
	if back, _ := LoadSettings(path); back.Checker() != CheckerOff {
		t.Errorf("off read as %q", back.Checker())
	}
}

func TestSecretEnvName(t *testing.T) {
	for _, n := range []string{"GH_TOKEN", "GITHUB_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "AWS_SECRET_ACCESS_KEY", "AWS_REGION", "SSH_AUTH_SOCK",
		"GPG_AGENT_INFO", "GOOGLE_APPLICATION_CREDENTIALS", "GITHUB_PAT", "NPM_AUTH", "X_CREDENTIALS", "MY_PASSWD", "DB_PASSWORD",
		"SIGNING_PRIVATE", "GEMINI_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "keychain_secret"} {
		if !SecretEnvName(n) {
			t.Errorf("%s is not taken for a secret", n)
		}
	}
	for _, n := range []string{"PATH", "HOME", "LANG", "PATTERN", "GIT_AUTHOR_NAME", "TERM", "AUTHOR", "PATH_INFO"} {
		if SecretEnvName(n) {
			t.Errorf("%s is taken for a secret", n)
		}
	}
}

func TestSplitEnvNames(t *testing.T) {
	got, err := SplitEnvNames(" GEMINI_API_KEY, GOOGLE_CLOUD_PROJECT GEMINI_API_KEY ")
	if err != nil || !slices.Equal(got, []string{"GEMINI_API_KEY", "GOOGLE_CLOUD_PROJECT"}) {
		t.Errorf("%q %v", got, err)
	}
	if got, err := SplitEnvNames(""); err != nil || got != nil {
		t.Errorf("empty: %q %v", got, err)
	}
	for _, bad := range []string{"A=B", "1X", "$(id)", "A;B"} {
		if _, err := SplitEnvNames(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}
