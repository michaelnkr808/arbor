package tmuxdesk

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func reportDesk(t *testing.T, own bool) (*Desk, func(...string) string, string) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	was := reportSetting
	reportSetting = func(key, dir string) codexcli.Setting {
		if own {
			return codexcli.SettingOwn
		}
		return codexcli.SettingNone
	}
	t.Cleanup(func() { reportSetting = was })
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	argv, prog := argvRecorder(t)
	d.CodexBin = prog
	d.ReportExe = filepath.Join(t.TempDir(), "my arbor's bin", "arbor")
	d.ReportHome = filepath.Join(t.TempDir(), "Arbor home's \"place\"; $HOME #{x}")
	if err := os.MkdirAll(d.ReportHome, 0o700); err != nil {
		t.Fatal(err)
	}
	return d, run, argv
}

func reportWordsIn(t *testing.T, args []string, d *Desk, r Report) {
	t.Helper()
	want := programs.ByProgram(ProgramCodex).Launch().ReportWords(ReportCommand(d.ReportExe, d.ReportHome, r))
	if len(want) != 2 || !strings.HasPrefix(want[1], "notify=[") {
		t.Fatalf("report words %q", want)
	}
	for i := range args {
		if i+1 < len(args) && args[i] == want[0] && args[i+1] == want[1] {
			return
		}
	}
	t.Errorf("codex got %q, without %q", args, want)
}

func TestACodexStartCarriesItsReportThroughTmuxIntact(t *testing.T) {
	d, _, argv := reportDesk(t, false)
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := d.ReportOf(st.Pane, st.PID)
	if !ok || r.Own || r.Name == "" || r.Key == "" {
		t.Fatalf("report %+v %v", r, ok)
	}
	reportWordsIn(t, strings.Split(strings.TrimSuffix(readArgvFile(t, argv), "\x00"), "\x00"), d, r)
	if _, err := os.Stat(filepath.Join(d.ReportHome, workspace.TurnReportDir, r.Name+".json")); err != nil {
		t.Errorf("no report file: %v", err)
	}
	noFileHolds(t, d.ReportHome, r.Key)
}

// noFileHolds fails when a file under dir holds text.
func noFileHolds(t *testing.T, dir, text string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), text) {
			t.Errorf("%s holds the report's key", path)
		}
		return nil
	})
}

func TestACodexStartAgainGetsAReportAgain(t *testing.T) {
	d, run, argv := reportDesk(t, false)
	dir := t.TempDir()
	pane := bareShellSession(t, run, "cy", dir)
	st, reused, err := d.RestoreRecorded(WithReported(context.Background(), "t-1"), StartOptions{Program: ProgramCodex, Name: "cy", Dir: dir, Resume: "t-1", ProjectID: "p1"}, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("%+v %v %v", st, reused, err)
	}
	r, ok := d.ReportOf(st.Pane, st.PID)
	if !ok || r.Name == "" {
		t.Fatalf("report %+v %v", r, ok)
	}
	args := strings.Split(strings.TrimSuffix(readArgvFile(t, argv), "\x00"), "\x00")
	reportWordsIn(t, args, d, r)
	if !strings.Contains(strings.Join(args, " "), "resume t-1") {
		t.Errorf("not resumed: %q", args)
	}
}

func TestACodexStartPassesNoReportWhenThePersonHasTheirOwn(t *testing.T) {
	d, _, argv := reportDesk(t, true)
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cz", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := d.ReportOf(st.Pane, st.PID); !ok || r != (Report{Own: true}) {
		t.Errorf("report %+v %v", r, ok)
	}
	if got := readArgvFile(t, argv); strings.Contains(got, "notify") || strings.Contains(got, ReportWord) {
		t.Errorf("codex got %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(d.ReportHome, workspace.TurnReportDir)); len(entries) != 0 {
		t.Errorf("%d report files", len(entries))
	}
}

func TestAClaudeStartGetsNoReport(t *testing.T) {
	d, _, argv := reportDesk(t, false)
	argvClaude, prog := argvRecorder(t)
	d.ClaudeBin = prog
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "cl", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := d.ReportOf(st.Pane, st.PID); ok {
		t.Errorf("report %+v", r)
	}
	if got := readArgvFile(t, argvClaude); strings.Contains(got, "notify") || strings.Contains(got, ReportWord) {
		t.Errorf("claude got %q", got)
	}
	if _, err := os.Stat(argv); !os.IsNotExist(err) {
		t.Errorf("codex ran: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(d.ReportHome, workspace.TurnReportDir)); len(entries) != 0 {
		t.Errorf("%d report files", len(entries))
	}
}

func TestACodexStartWhoseReportCantBeMadeSaysSoAndPassesNone(t *testing.T) {
	d, _, argv := reportDesk(t, false)
	if err := os.WriteFile(filepath.Join(d.ReportHome, workspace.TurnReportDir), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cm", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := d.ReportOf(st.Pane, st.PID); !ok || r != (Report{Missing: true}) {
		t.Errorf("report %+v %v", r, ok)
	}
	if got := readArgvFile(t, argv); strings.Contains(got, "notify") || strings.Contains(got, ReportWord) {
		t.Errorf("codex got %q", got)
	}
}

func TestACodexStartWithoutArborsOwnProgramSaysItGaveNoReport(t *testing.T) {
	d, _, _ := reportDesk(t, false)
	d.ReportExe = ""
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cn", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := d.ReportOf(st.Pane, st.PID); !ok || r != (Report{Missing: true}) {
		t.Errorf("report %+v %v", r, ok)
	}
}

func TestAStartAgainRemovesTheReportItsLastStartGave(t *testing.T) {
	for _, broken := range []bool{false, true} {
		d, run, _ := reportDesk(t, false)
		ws := workspace.Open(d.ReportHome)
		old, oldKey, err := workspace.NewTurnReport()
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.OpenTurnReport(old, oldKey); err != nil {
			t.Fatal(err)
		}
		if broken {
			d.ReportExe = ""
		}
		dir := t.TempDir()
		bareShellSession(t, run, "co", dir)
		var told Report
		ctx := WithReportSink(WithOldReport(WithReported(context.Background(), "t-1"), old), &told)
		st, _, err := d.RestoreRecorded(ctx, StartOptions{Program: ProgramCodex, Name: "co", Dir: dir, Resume: "t-1", ProjectID: "p1"}, 0)
		if err != nil {
			t.Fatalf("broken %v: %v", broken, err)
		}
		if ws.HasTurnReport(old) {
			t.Errorf("broken %v: the old report is still there", broken)
		}
		if r, _ := d.ReportOf(st.Pane, st.PID); r.Missing != broken || r.Name == old || r != told {
			t.Errorf("broken %v: report %+v, the start's answer told %+v", broken, r, told)
		}
	}
}

func TestACodexStartSaysWhenItPassedNoReportForAConfigItCouldNotRead(t *testing.T) {
	d, _, argv := reportDesk(t, false)
	reportSetting = func(key, dir string) codexcli.Setting { return codexcli.SettingUnread }
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cu", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := d.ReportOf(st.Pane, st.PID); !ok || r != (Report{Own: true, Unread: true}) {
		t.Errorf("report %+v %v", r, ok)
	}
	if got := readArgvFile(t, argv); strings.Contains(got, "notify") || strings.Contains(got, ReportWord) {
		t.Errorf("codex got %q", got)
	}
}
