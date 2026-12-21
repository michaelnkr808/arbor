package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const cuHelper = "/Applications/Codex.app/Contents/Resources/x/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient"

// ownNotifyHome is a temp Codex folder whose config.toml holds text, and a
// Desk with Arbor's own program and home for the report.
func ownNotifyHome(t *testing.T, text string) *Desk {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if text != "" {
		if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Desk{ReportExe: filepath.Join(t.TempDir(), "arbor"), ReportHome: t.TempDir()}
}

// versionCodex is a stand-in codex whose --version prints text; runs counts
// the times it was asked.
func versionCodex(t *testing.T, text string) (program, runs string) {
	t.Helper()
	dir := t.TempDir()
	program, runs = filepath.Join(dir, "codex"), filepath.Join(dir, "runs")
	script := "#!/bin/sh\necho run >> '" + runs + "'\n[ \"$1\" = --version ] && echo '" + text + "'\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, runs
}

// notifyList is the list a start's report words give Codex for notify.
func notifyList(t *testing.T, words []string) []string {
	t.Helper()
	if len(words) != 2 || words[0] != "-c" || !strings.HasPrefix(words[1], "notify=") {
		t.Fatalf("report words %q", words)
	}
	var doc struct{ Notify []string }
	if _, err := toml.Decode(words[1], &doc); err != nil {
		t.Fatalf("%q is not TOML: %v", words[1], err)
	}
	return doc.Notify
}

func giveFor(t *testing.T, d *Desk, program string) given {
	t.Helper()
	return givenOf(d.giveReport(context.Background(), StartOptions{Program: ProgramCodex, Dir: t.TempDir()}, program))
}

func TestAPlainNotifyOfThePersonsOwnRunsAfterArborsReport(t *testing.T) {
	d := ownNotifyHome(t, "notify = [\"/usr/local/bin/say done\", \"--to\", \"me; rm -rf /\", \"$HOME\"]\n")
	program, runs := versionCodex(t, "codex-cli 0.166.0")
	g := giveFor(t, d, program)
	if g.report.Own || g.report.Missing || g.report.Name == "" || g.report.Key == "" {
		t.Fatalf("report %+v", g.report)
	}
	want := slices.Concat(ReportCommand(d.ReportExe, d.ReportHome, g.report), []string{"--", "/usr/local/bin/say done", "--to", "me; rm -rf /", "$HOME"})
	if got := notifyList(t, g.words); !slices.Equal(got, want) {
		t.Errorf("notify %q, want %q", got, want)
	}
	if b, _ := os.ReadFile(runs); len(b) != 0 {
		t.Error("a plain notify asked codex for its version")
	}
	noFileHolds(t, d.ReportHome, "say done")
	noFileHolds(t, d.ReportHome, g.report.Key)
}

func TestTheComputerUseHelperIsCarriedAsTheCodexAboutToStartRunsIt(t *testing.T) {
	plainLine := "notify = [\"" + cuHelper + "\", \"turn-ended\"]\n"
	enc, _ := json.Marshal([]string{"/bin/echo", "hi"})
	chainLine := "notify = [\"" + cuHelper + "\", \"turn-ended\", \"--previous-notify\", '" + string(enc) + "']\n"
	for _, c := range []struct {
		what, config, version string
		want                  func(d *Desk, r Report) []string
	}{
		{"an older Codex: wrapped, all its words and the whole note", plainLine, "codex-cli 0.166.0", func(d *Desk, r Report) []string {
			return slices.Concat(ReportCommand(d.ReportExe, d.ReportHome, r), []string{"--", cuHelper, "turn-ended"})
		}},
		{"an older Codex with a chain: wrapped, the chain untouched", chainLine, "codex-cli 0.174.0", func(d *Desk, r Report) []string {
			return slices.Concat(ReportCommand(d.ReportExe, d.ReportHome, r), []string{"--", cuHelper, "turn-ended", "--previous-notify", string(enc)})
		}},
		{"a Codex with the chain: Arbor's report is the previous notifier", plainLine, "codex-cli 0.175.0", func(d *Desk, r Report) []string {
			prev, _ := json.Marshal(ReportCommand(d.ReportExe, d.ReportHome, r))
			return []string{cuHelper, "turn-ended", "--previous-notify", string(prev)}
		}},
		{"a Codex with the chain, and a chain already there: nothing", chainLine, "codex-cli 0.177.4", nil},
		{"a version between the two: nothing", plainLine, "codex-cli 0.174.3", nil},
		{"a development build: nothing", plainLine, "codex-cli 0.0.0", nil},
		{"an alpha: nothing", plainLine, "codex-cli 0.176.0-alpha.2", nil},
		{"no version: nothing", plainLine, "Codex", nil},
	} {
		d := ownNotifyHome(t, c.config)
		program, _ := versionCodex(t, c.version)
		g := giveFor(t, d, program)
		if c.want == nil {
			if !g.report.Own || g.report.Unread || g.words != nil || g.report.Name != "" {
				t.Errorf("%s: %+v %q", c.what, g.report, g.words)
			}
			continue
		}
		if g.report.Own || g.report.Name == "" {
			t.Errorf("%s: report %+v", c.what, g.report)
			continue
		}
		if got, want := notifyList(t, g.words), c.want(d, g.report); !slices.Equal(got, want) {
			t.Errorf("%s: notify %q, want %q", c.what, got, want)
		}
	}
}

func TestAChainedReportIsTheJSONListCodexReadsBack(t *testing.T) {
	d := ownNotifyHome(t, "notify = [\""+cuHelper+"\", \"turn-ended\"]\n")
	d.ReportHome = filepath.Join(t.TempDir(), "Arbor <home> & \"x\"")
	if err := os.MkdirAll(d.ReportHome, 0o700); err != nil {
		t.Fatal(err)
	}
	program, _ := versionCodex(t, "codex-cli 0.175.0")
	g := giveFor(t, d, program)
	list := notifyList(t, g.words)
	if len(list) != 4 || list[2] != "--previous-notify" {
		t.Fatalf("notify %q", list)
	}
	var prev []string
	if err := json.Unmarshal([]byte(list[3]), &prev); err != nil || !slices.Equal(prev, ReportCommand(d.ReportExe, d.ReportHome, g.report)) {
		t.Errorf("previous notifier %q (%v)", list[3], err)
	}
	if !strings.Contains(list[3], "<home> &") {
		t.Errorf("the list escapes what JSON need not: %q", list[3])
	}
}

func TestAnyOtherNotifyLayerMeansNoOverride(t *testing.T) {
	for name, text := range map[string]string{
		"a profile's notify":       "notify = [\"x\"]\n[profiles.p]\nnotify = [\"y\"]\n",
		"a value it can't run":     "notify = [\"x\", 2]\n",
		"a config that won't read": "notify = [\"x\"\n",
	} {
		d := ownNotifyHome(t, text)
		program, _ := versionCodex(t, "codex-cli 0.166.0")
		if g := giveFor(t, d, program); !g.report.Own || g.words != nil {
			t.Errorf("%s: %+v %q", name, g.report, g.words)
		}
	}
	d := ownNotifyHome(t, "notify = [\"x\"]\n")
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex", "config.toml"), []byte("notify = [\"p\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	program, _ := versionCodex(t, "codex-cli 0.166.0")
	if g := givenOf(d.giveReport(context.Background(), StartOptions{Program: ProgramCodex, Dir: project}, program)); !g.report.Own || g.words != nil {
		t.Errorf("a project's notify: %+v %q", g.report, g.words)
	}
}

func TestAStartForAPersonWithTheirOwnNotifyGetsAReportOfItsOwn(t *testing.T) {
	d, _, argv := reportDesk(t, true)
	was := ownReportWords
	ownReportWords = func(key, dir string) ([]string, bool) { return []string{"/opt/notify me", "--done"}, true }
	t.Cleanup(func() { ownReportWords = was })
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := d.ReportOf(st.Pane, st.PID)
	if !ok || r.Own || r.Name == "" || r.Key == "" {
		t.Fatalf("report %+v %v", r, ok)
	}
	args := strings.Split(strings.TrimSuffix(readArgvFile(t, argv), "\x00"), "\x00")
	i := slices.Index(args, "-c")
	if i < 0 || i+1 >= len(args) {
		t.Fatalf("codex got %q", args)
	}
	want := slices.Concat(ReportCommand(d.ReportExe, d.ReportHome, r), []string{"--", "/opt/notify me", "--done"})
	if got := notifyList(t, args[i:i+2]); !slices.Equal(got, want) {
		t.Errorf("notify %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(d.ReportHome, workspace.TurnReportDir, r.Name+".json")); err != nil {
		t.Errorf("no report file: %v", err)
	}
	noFileHolds(t, d.ReportHome, r.Key)
	noFileHolds(t, d.ReportHome, "notify me")
	if codexcli.HelperLine([]string{"/opt/notify me", "--done"}) {
		t.Error("a plain command taken for the helper")
	}
}
