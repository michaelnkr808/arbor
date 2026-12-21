package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// homeRecorder is a stand-in codex that writes the CODEX_HOME it got and
// its arguments to a file, then waits.
func homeRecorder(t *testing.T) (seen, program string) {
	t.Helper()
	seen = filepath.Join(t.TempDir(), "seen")
	program = filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\n{ echo \"home=$CODEX_HOME\"; printf '%s\\n' \"$@\"; } > '" + seen + ".part'\nmv '" + seen + ".part' '" + seen + "'\nexec sleep 600\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return seen, program
}

func readSeen(t *testing.T, seen string) []string {
	t.Helper()
	for range 100 {
		if b, err := os.ReadFile(seen); err == nil {
			return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("codex never started")
	return nil
}

func TestTheAgentReadsTheCodexFolderArborReadEvenWhenTmuxHasAnother(t *testing.T) {
	ours, theirs := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(ours, "config.toml"), []byte("notify = [\"/opt/ours\", \"x\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(theirs, "config.toml"), []byte("notify = [\"/opt/other\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", ours)
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "CODEX_HOME", theirs)
	seen, prog := homeRecorder(t)
	d.CodexBin = prog
	d.ReportExe = filepath.Join(t.TempDir(), "arbor")
	d.ReportHome = t.TempDir()
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := d.ReportOf(st.Pane, st.PID)
	if !ok || r.Own || r.Name == "" {
		t.Fatalf("report %+v %v", r, ok)
	}
	got := readSeen(t, seen)
	if got[0] != "home="+ours {
		t.Errorf("codex read %q, Arbor read %q", got[0], ours)
	}
	i := slices.Index(got, "-c")
	if i < 0 || i+1 >= len(got) {
		t.Fatalf("codex got %q", got)
	}
	want := slices.Concat(ReportCommand(d.ReportExe, d.ReportHome, r), []string{"--", "/opt/ours", "x"})
	if list := notifyList(t, got[i:i+2]); !slices.Equal(list, want) {
		t.Errorf("notify %q, want %q", list, want)
	}
}

func TestNoReportWhenTheCodexFolderArborReadIsNotThere(t *testing.T) {
	for name, folder := range map[string]string{
		"missing":  filepath.Join(t.TempDir(), "gone"),
		"a file":   filepath.Join(t.TempDir(), "file"),
		"relative": "codex-home",
	} {
		if name == "a file" {
			if err := os.WriteFile(folder, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("CODEX_HOME", folder)
		d := &Desk{ReportExe: filepath.Join(t.TempDir(), "arbor"), ReportHome: t.TempDir()}
		program, _ := versionCodex(t, "codex-cli 0.166.0")
		g := giveFor(t, d, program)
		if g.report.Name != "" || g.words != nil || g.env != "" || !g.report.Missing && !g.report.Own {
			t.Errorf("%s: %+v %q %q", name, g.report, g.words, g.env)
		}
	}
}

func TestTheFolderWordGoesRightBeforeTheProgram(t *testing.T) {
	g := given{words: []string{"-c", "notify=[\"x\"]"}, env: "CODEX_HOME=/h"}
	args := startArgsWith("cx", "/bin/codex", StartOptions{Program: ProgramCodex, Name: "cx", Dir: "/w", ExtraEnv: map[string]string{"CODEX_HOME": "/other"}}, g)
	p := slices.Index(args, "/bin/codex")
	if p < 1 || args[p-1] != "CODEX_HOME=/h" || args[p+1] != "-c" || args[p+2] != "notify=[\"x\"]" {
		t.Errorf("args %q", args)
	}
	if o := slices.Index(args, "CODEX_HOME=/other"); o < 0 || o > p-1 {
		t.Errorf("another CODEX_HOME word comes after Arbor's: %q", args)
	}
	if plain := startArgsWith("cx", "/bin/codex", StartOptions{Program: ProgramCodex, Name: "cx", Dir: "/w"}, given{}); slices.ContainsFunc(plain, func(w string) bool { return strings.HasPrefix(w, "CODEX_HOME=") }) {
		t.Errorf("a start with no report got a folder word: %q", plain)
	}
}
