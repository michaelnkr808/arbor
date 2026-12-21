package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const lineConversation = "019b2c3d-4e5f-7a8b-9c0d-1e2f3a4b5c6d"

func reportedCodexDesk(t *testing.T, d *Desk) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	was := reportSetting
	reportSetting = func(key, dir string) codexcli.Setting { return codexcli.SettingNone }
	t.Cleanup(func() { reportSetting = was })
	d.ReportExe = filepath.Join(t.TempDir(), "my arbor's bin", "arbor")
	d.ReportHome = filepath.Join(t.TempDir(), "Arbor home")
	if err := os.MkdirAll(d.ReportHome, 0o700); err != nil {
		t.Fatal(err)
	}
}

func checkResumes(t *testing.T, argv []string) {
	t.Helper()
	codex := programs.ByProgram(ProgramCodex)
	if !slices.ContainsFunc(argv, func(w string) bool { return strings.HasPrefix(w, "notify=") && strings.Contains(w, "my arbor's bin") }) {
		t.Fatalf("the start line %q carries no report with a space in its path", argv)
	}
	if !codex.Resumes(argv, lineConversation) {
		t.Errorf("Arbor's own start again %q is not read as resuming %s", argv, lineConversation)
	}
	for _, other := range []string{"019b2c3d-4e5f-7a8b-9c0d-1e2f3a4b5c6e", lineConversation[:8], "", "resume"} {
		if codex.Resumes(argv, other) {
			t.Errorf("the start line %q is read as resuming %q", argv, other)
		}
	}
}

func TestArborsCodexStartAgainLineResumesExactlyItsConversation(t *testing.T) {
	d := &Desk{}
	reportedCodexDesk(t, d)
	program := "/opt/homebrew/bin/codex"
	o := StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir(), Resume: lineConversation, Effort: "high", Model: "gpt-5.2"}
	g := givenOf(d.giveReport(context.Background(), o, program))
	if len(g.words) == 0 {
		t.Fatal("the start gave no report")
	}
	args := startArgsWith("cx", program, o, g)
	at := slices.Index(args, program)
	if at < 0 {
		t.Fatalf("no program in %q", args)
	}
	checkResumes(t, append([]string{"node"}, args[at:]...))
	checkResumes(t, args[at:])
}

func TestTheCodexArborStartsAgainInTmuxIsReadAsResumingItsConversation(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	reportedCodexDesk(t, d)
	dir := t.TempDir()
	node := filepath.Join(dir, "node")
	if err := os.Symlink("/bin/sh", node); err != nil {
		t.Fatal(err)
	}
	d.CodexBin = filepath.Join(dir, "codex")
	if err := os.WriteFile(d.CodexBin, []byte("#!"+node+"\nsleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir(), Resume: lineConversation, Effort: "high"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var argv []string
	for i := 0; i < 100; i++ {
		if argv, err = d.ReadArgv(st.PID); err == nil && len(argv) > 1 && filepath.Base(argv[1]) == "codex" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(argv) < 2 || filepath.Base(argv[1]) != "codex" {
		t.Fatalf("the pane's process %d reads %q (%v)", st.PID, argv, err)
	}
	checkResumes(t, argv)
}
