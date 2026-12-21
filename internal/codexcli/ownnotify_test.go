package codexcli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const helperPath = "/Applications/Codex.app/Contents/Resources/computer-use/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient"

func TestOwnNotifyIsTheTopLevelListOfTheUsersConfig(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"a plain command":       {"notify = [\"notify-send\", \"Codex\"]\n", []string{"notify-send", "Codex"}},
		"the Computer Use line": {"notify = [\"" + helperPath + "\", \"turn-ended\"]\nmodel = \"m\"\n", []string{helperPath, "turn-ended"}},
		"words with spaces":     {"notify = ['/opt/my tools/say it', \"a 'b' \\\"c\\\"\"]\n", []string{"/opt/my tools/say it", "a 'b' \"c\""}},
		"a profile without it":  {"notify = [\"x\"]\n[profiles.work]\nmodel = \"m\"\n", []string{"x"}},
		"a byte order mark":     {"\xef\xbb\xbfnotify = [\"x\"]\n", []string{"x"}},
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), c.text)
		got, ok := OwnNotify(home, project, "notify")
		if !ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q %v, want %q", name, got, ok, c.want)
		}
	}
}

func TestOwnNotifyStandsBackWhenAnotherFileCouldChangeIt(t *testing.T) {
	top := "notify = [\"notify-send\", \"Codex\"]\n"
	for name, extra := range map[string]func(home, project string){
		"a profile has one": func(home, _ string) {
			writeConfig(t, filepath.Join(home, "config.toml"), top+"profile = \"work\"\n[profiles.work]\nnotify = [\"other\"]\n")
		},
		"a profile that is not a table": func(home, _ string) {
			writeConfig(t, filepath.Join(home, "config.toml"), top+"profiles = 3\n")
		},
		"managed_config.toml in the Codex folder": func(home, _ string) {
			writeConfig(t, filepath.Join(home, "managed_config.toml"), "notify = [\"managed\"]\n")
		},
		"the system config.toml": func(_, _ string) {
			writeConfig(t, filepath.Join(systemConfigDir, "config.toml"), "notify = [\"system\"]\n")
		},
		"the system managed_config.toml": func(_, _ string) {
			writeConfig(t, filepath.Join(systemConfigDir, "managed_config.toml"), "notify = [\"managed\"]\n")
		},
		"the project's .codex/config.toml": func(_, project string) {
			writeConfig(t, filepath.Join(project, ".codex", "config.toml"), "notify = [\"project\"]\n")
		},
		"a folder above the project": func(_, project string) {
			writeConfig(t, filepath.Join(filepath.Dir(project), ".codex", "config.toml"), "[profiles.p]\nnotify = [\"project\"]\n")
		},
		"an unreadable project file": func(_, project string) {
			writeConfig(t, filepath.Join(project, ".codex", "config.toml"), "notify = [")
		},
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), top)
		extra(home, project)
		if got, ok := OwnNotify(home, project, "notify"); ok {
			t.Errorf("%s: wraps %q", name, got)
		}
	}
}

func TestOwnNotifyStandsBackOnAnyValueItCanNotRunExactly(t *testing.T) {
	many := make([]string, maxOwnWords+1)
	for i := range many {
		many[i] = "\"w\""
	}
	for name, text := range map[string]string{
		"none":                    "model = \"m\"\n",
		"an empty list":           "notify = []\n",
		"an empty program":        "notify = [\"\", \"x\"]\n",
		"a string":                "notify = \"notify-send\"\n",
		"a number in it":          "notify = [\"x\", 3]\n",
		"a list in it":            "notify = [\"x\", [\"y\"]]\n",
		"a table":                 "[notify]\nx = 1\n",
		"too many words":          "notify = [" + strings.Join(many, ",") + "]\n",
		"too long a word":         "notify = [\"x\", \"" + strings.Repeat("a", maxOwnWord+1) + "\"]\n",
		"too long altogether":     "notify = [\"" + strings.Repeat("a", maxOwnWord) + "\", \"" + strings.Repeat("b", maxOwnWord) + "\", \"c\"]\n",
		"a NUL in a word":         "notify = [\"x\\u0000y\"]\n",
		"a file that won't parse": "notify = [\"x\"\n",
	} {
		home, project := notifyFiles(t)
		writeConfig(t, filepath.Join(home, "config.toml"), text)
		if got, ok := OwnNotify(home, project, "notify"); ok {
			t.Errorf("%s: wraps %q", name, got)
		}
	}
	if got, ok := OwnNotify("", "/x", "notify"); ok {
		t.Errorf("no Codex folder: %q", got)
	}
}

func TestOwnNotifyReadsTheFileAsItIsNow(t *testing.T) {
	home, project := notifyFiles(t)
	path := filepath.Join(home, "config.toml")
	writeConfig(t, path, "notify = [\"first\"]\n")
	if got, ok := OwnNotify(home, project, "notify"); !ok || !slices.Equal(got, []string{"first"}) {
		t.Fatalf("%q %v", got, ok)
	}
	writeConfig(t, path, "notify = [\"second\", \"x\"]\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if got, ok := OwnNotify(home, project, "notify"); !ok || !slices.Equal(got, []string{"second", "x"}) {
		t.Errorf("after a change: %q %v", got, ok)
	}
}
