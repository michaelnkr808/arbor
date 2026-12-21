package codexcli

import (
	"fmt"
	"github.com/BurntSushi/toml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const turnID = "0199a2b3-c4d5-7e6f-8a9b-0c1d2e3f4a5b"

func turnPayload(thread string) string {
	return `{"type":"agent-turn-complete","thread-id":"` + thread + `","turn-id":"12345","cwd":"/w","client":"codex-tui","input-messages":["a secret message"],"last-assistant-message":"an answer"}`
}

func TestTurnThreadTakesOnlyTheThreadOfAFinishedTurn(t *testing.T) {
	if id, ok := TurnThread(turnPayload(turnID)); !ok || id != turnID {
		t.Errorf("a finished turn: %q %v", id, ok)
	}
	for name, payload := range map[string]string{
		"another type":     strings.Replace(turnPayload(turnID), "agent-turn-complete", "approval-requested", 1),
		"not JSON":         "{not json",
		"an id of a path":  turnPayload("../../etc/passwd"),
		"no id":            `{"type":"agent-turn-complete"}`,
		"too long":         turnPayload(turnID) + strings.Repeat(" ", MaxTurnPayload),
		"an id in a list":  `{"type":"agent-turn-complete","thread-id":["` + turnID + `"]}`,
		"an empty payload": "",
	} {
		if id, ok := TurnThread(payload); ok || id != "" {
			t.Errorf("%s: %q %v", name, id, ok)
		}
	}
}

func notifyFiles(t *testing.T) (home, project string) {
	t.Helper()
	was := systemConfigDir
	systemConfigDir = filepath.Join(t.TempDir(), "etc-codex")
	t.Cleanup(func() { systemConfigDir = was })
	return t.TempDir(), filepath.Join(t.TempDir(), "proj", "sub")
}

func writeConfig(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestThePersonsOwnNotifyIsFoundAtTheTopAndInAProfile(t *testing.T) {
	for name, text := range map[string]string{
		"at the top":               "model = \"gpt-x\"\nnotify = [\"notify-send\", \"done\"]\n",
		"quoted":                   "\"notify\" = [\"x\"]\n",
		"in a profile":             "[profiles.work]\nmodel = \"gpt-x\"\nnotify = [\"x\"]\n",
		"as a dotted profile key":  "profiles.work.notify = [\"x\"]\n",
		"in an inline profile":     "[profiles]\nwork = { model = \"gpt-x\", notify = [\"x\"] }\n",
		"after a table of another": "[tui]\nnotifications = true\n[profiles.\"my work\"]\nnotify = [\"x\"]\n",
		"spread over lines":        "notify = [\n  \"x\",\n]\n",
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), text)
		if !OwnSetting(home, project, "notify") {
			t.Errorf("%s: not found", name)
		}
	}
}

func TestOtherSettingsAreNotThePersonsNotify(t *testing.T) {
	home, project := notifyFiles(t)
	if OwnSetting(home, project, "notify") {
		t.Error("no files: found")
	}
	writeConfig(t, filepath.Join(home, "config.toml"), "# notify = [\"x\"]\n[tui]\nnotifications = true\nnotify = [\"x\"]\ntui2 = { notifications = true }\n[mcp_servers.notify]\ncommand = \"x\"\n")
	if OwnSetting(home, project, "notify") {
		t.Error("settings of other tables, and a comment, count as the person's notify")
	}
}

func TestEveryFileCodexReadsIsLookedAt(t *testing.T) {
	for _, where := range []string{"managed_config.toml", "system config.toml", "system managed_config.toml", "project", "folder above"} {
		home, project := notifyFiles(t)
		path := map[string]string{
			"managed_config.toml":        filepath.Join(home, "managed_config.toml"),
			"system config.toml":         filepath.Join(systemConfigDir, "config.toml"),
			"system managed_config.toml": filepath.Join(systemConfigDir, "managed_config.toml"),
			"project":                    filepath.Join(project, ".codex", "config.toml"),
			"folder above":               filepath.Join(filepath.Dir(project), ".codex", "config.toml"),
		}[where]
		writeConfig(t, path, "notify = [\"x\"]\n")
		if !OwnSetting(home, project, "notify") {
			t.Errorf("%s: not found", where)
		}
	}
}

func TestAConfigThatCantBeReadCountsAsTheirOwn(t *testing.T) {
	home, project := notifyFiles(t)
	if err := os.MkdirAll(filepath.Join(home, "config.toml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !OwnSetting(home, project, "notify") {
		t.Error("a config.toml that is a folder counts as no setting")
	}
	home, project = notifyFiles(t)
	writeConfig(t, filepath.Join(home, "config.toml"), strings.Repeat("a = 1\n", maxConfigFile))
	if !OwnSetting(home, project, "notify") {
		t.Error("a config.toml too long to read counts as no setting")
	}
}

func TestOwnSettingNeverWritesTheConfig(t *testing.T) {
	home, project := notifyFiles(t)
	const text = "[profiles.work]\nnotify = [\"x\"]\n"
	path := filepath.Join(home, "config.toml")
	writeConfig(t, path, text)
	OwnSetting(home, project, "notify")
	b, err := os.ReadFile(path)
	if err != nil || string(b) != text {
		t.Errorf("config now %q (%v)", b, err)
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 1 {
		t.Errorf("Codex's folder holds %d entries", len(entries))
	}
}

func TestTheConfigIsReadAsCodexReadsIt(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       bool
	}{
		{"after a multi-line array", "args = [\n  [\"a\"],\n  [\"b\"],\n]\nnotify = [\"x\"]\n", true},
		{"after a multi-line array in a table", "[mcp_servers.s]\nargs = [\n  \"a\",\n]\n[profiles.p]\nnotify = [\"x\"]\n", true},
		{"at the top before tables", "notify = [\"x\"]\n[tui]\nnotifications = true\n", true},
		{"inside another table", "[tui]\nnotify = [\"x\"]\n", false},
		{"after another table", "[mcp_servers.s]\ncommand = \"x\"\nnotify = [\"x\"]\n", false},
		{"in a table named notify", "[notify_settings]\nnotify = [\"x\"]\n", false},
		{"only in comments", "# notify = [\"x\"]\nmodel = \"m\" # notify = []\n", false},
		{"with a comment after it", "notify = [\"x\"] # mine\n", true},
		{"in a string only", "model = \"notify = [x]\"\ninstructions = '''\nnotify = [\"x\"]\n'''\n", false},
		{"a dotted key", "profiles.work.notify = [\"x\"]\n", true},
		{"a dotted key of another table", "tui.notify = true\n", false},
		{"with CRLF", "model = \"m\"\r\nnotify = [\"x\"]\r\n", true},
		{"with CRLF and none", "model = \"m\"\r\n[tui]\r\nnotifications = true\r\n", false},
		{"with a BOM", "\xef\xbb\xbfnotify = [\"x\"]\n", true},
		{"with a BOM and none", "\xef\xbb\xbfmodel = \"m\"\n", false},
		{"an empty list", "notify = []\n", true},
		{"a file that does not parse", "model = \"m\nnotify\n", true},
		{"a key given twice", "model = \"a\"\nmodel = \"b\"\n", true},
		{"profiles that is not a table", "profiles = \"x\"\n", true},
		{"a profile that is not a table", "[profiles]\nwork = 1\n", true},
		{"profiles with none", "[profiles.work]\nmodel = \"m\"\n", false},
		{"not UTF-8", "model = \"\xff\"\n", true},
		{"after a multi-line string holding a table line", "model = \"gpt-test-1\"\ndeveloper_instructions = \"\"\"\nBe brief.\n[notes]\n\"\"\"\nnotify = [\"/usr/bin/true\"]\n", true},
		{"a file that does not parse, with no notify line", "model = \"gpt-test-1\"\nthis is [[[ not toml\n", true},
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), c.text)
		if got := OwnSetting(home, project, "notify"); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// fillTo is lines of unit, each with its own number for %d, up to size
// bytes.
func fillTo(unit string, size int) string {
	var b strings.Builder
	for i := 0; ; i++ {
		line := fmt.Sprintf(unit, i)
		if b.Len()+len(line) > size {
			return b.String()
		}
		b.WriteString(line)
	}
}

func TestAHostileConfigIsAnsweredAtOnceAndCountsAsTheirOwn(t *testing.T) {
	deep := "a = " + strings.Repeat("{b=", maxConfigFile/4) + "1" + strings.Repeat("}", maxConfigFile/4)
	deepArrays := "a = " + strings.Repeat("[", maxConfigFile/2-4) + strings.Repeat("]", maxConfigFile/2-4)
	dotted := strings.Repeat("x.", maxConfigFile/2-8) + "y = 1\n"
	for name, text := range map[string]string{"deep tables": deep[:maxConfigFile], "deep arrays": deepArrays, "a long dotted key": dotted} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), text)
		start := time.Now()
		got := OwnSetting(home, project, "notify")
		if took := time.Since(start); !got || took > time.Second {
			t.Errorf("%s (%d bytes): %v after %v", name, len(text), got, took)
		}
	}
}

func TestTheWorstConfigWithinTheBoundsIsDecodedAtOnce(t *testing.T) {
	nest := "a%d = " + strings.Repeat("{b=", maxConfigDepth-1) + "1" + strings.Repeat("}", maxConfigDepth-1) + "\n"
	arrays := "a%d = " + strings.Repeat("[", maxConfigDepth) + strings.Repeat("]", maxConfigDepth) + "\n"
	key := strings.Repeat("x.", maxConfigDots)
	for name, text := range map[string]string{
		"nested inline tables": fillTo(nest, maxConfigFile),
		"nested arrays":        fillTo(arrays, maxConfigFile),
		"dotted keys":          fillTo(key+"y%d = 1\n", maxConfigFile),
		"dotted tables":        fillTo("["+key+"y%d]\n", maxConfigFile),
		"many keys":            fillTo("k%d = 1\n", maxConfigFile),
		"one long array":       "a = [" + fillTo("%d.5, ", maxConfigFile-16) + "]\n",
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), text)
		var doc map[string]any
		if _, err := toml.Decode(text, &doc); err != nil {
			t.Fatalf("%s: not a config Codex reads: %v", name, err)
		}
		start := time.Now()
		got := OwnSetting(home, project, "notify")
		if took := time.Since(start); got || took > time.Second {
			t.Errorf("%s (%d bytes): %v after %v", name, len(text), got, took)
		}
	}
}

func TestAnOrdinaryLargeConfigIsStillRead(t *testing.T) {
	var b strings.Builder
	b.WriteString("model = \"gpt-test-1\"\nmodel_reasoning_effort = \"high\"\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "\n[mcp_servers.server_%d]\ncommand = \"npx\"\nargs = [\n  \"-y\",\n  \"@scope/server-%d@1.2.3\",\n  \"--root\", \"/srv/data/%d\",\n]\nenv = { TOKEN = \"t-%d\", LEVEL = \"debug\" }\n", i, i, i, i)
	}
	b.WriteString("\n[profiles.work]\nmodel = \"gpt-test-2\"\n")
	text := b.String()
	if len(text) < 30<<10 || len(text) > maxConfigFile {
		t.Fatalf("the config is %d bytes", len(text))
	}
	home, project := notifyFiles(t)
	path := filepath.Join(home, "config.toml")
	writeConfig(t, path, text)
	if OwnSetting(home, project, "notify") {
		t.Error("a large config with no notify counts as theirs")
	}
	writeConfig(t, path, text+"notify = [\"x\"]\n")
	if !OwnSetting(home, project, "notify") {
		t.Error("its profile's notify is not found")
	}
}

func TestAConfigIsDecodedAgainOnlyWhenItChanges(t *testing.T) {
	home, project := notifyFiles(t)
	path := filepath.Join(home, "config.toml")
	writeConfig(t, path, "model = \"m\"\n")
	if OwnSetting(home, project, "notify") {
		t.Fatal("found")
	}
	writeConfig(t, path, "notify = [\"x\"]\n")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if !OwnSetting(home, project, "notify") {
		t.Error("a changed config was not read again")
	}
}

func TestAConfigArborCantReadIsToldApartFromOneThatHasTheSetting(t *testing.T) {
	home, project := notifyFiles(t)
	writeConfig(t, filepath.Join(home, "config.toml"), "model = \"m\nthis is [[[ not toml\n")
	if got := SettingOf(home, project, "notify"); got != SettingUnread {
		t.Errorf("a file that does not parse: %v", got)
	}
	writeConfig(t, filepath.Join(project, ".codex", "config.toml"), "notify = [\"x\"]\n")
	if got := SettingOf(home, project, "notify"); got != SettingOwn {
		t.Errorf("a file that has it beside one that does not parse: %v", got)
	}
	home, project = notifyFiles(t)
	writeConfig(t, filepath.Join(home, "config.toml"), "[profiles.a]\nnotify = [\"x\"]\n")
	if got := SettingOf(home, project, "notify"); got != SettingOwn {
		t.Errorf("a profile's: %v", got)
	}
}
