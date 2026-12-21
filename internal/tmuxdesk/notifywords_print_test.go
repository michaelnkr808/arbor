//go:build arbor_notifywords

package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// TestPrintCodexNotifyWords prints what Arbor's start of a Codex agent
// would run (giveReport and startArgsWith, the code every start runs) for
// the Codex folder in ARBOR_NOTIFYWORDS_CODEX_HOME, the codex binary in
// ARBOR_NOTIFYWORDS_CODEX (asked for its version only when the notify is
// the Computer Use helper), the agent folder in ARBOR_NOTIFYWORDS_DIR (a
// temp one when empty), Arbor's program in ARBOR_NOTIFYWORDS_EXE and
// Arbor's home in ARBOR_NOTIFYWORDS_HOME (a temp one when empty), where the
// report's file is made as a start makes it. With ARBOR_NOTIFYWORDS_OUT, a
// folder, it also writes there: argv, the tmux new-session arguments of the
// start one to a line, for the session named in ARBOR_NOTIFYWORDS_SESSION;
// report, the report's name; or standback, why Arbor adds nothing to this
// start. Built only with the arbor_notifywords tag.
func TestPrintCodexNotifyWords(t *testing.T) {
	home, program := os.Getenv("ARBOR_NOTIFYWORDS_CODEX_HOME"), os.Getenv("ARBOR_NOTIFYWORDS_CODEX")
	if home == "" || program == "" {
		t.Fatal("set ARBOR_NOTIFYWORDS_CODEX_HOME and ARBOR_NOTIFYWORDS_CODEX")
	}
	t.Setenv("CODEX_HOME", home)
	dir := os.Getenv("ARBOR_NOTIFYWORDS_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	exe := os.Getenv("ARBOR_NOTIFYWORDS_EXE")
	if exe == "" {
		exe = "/path/to/arbor"
	}
	arborHome := os.Getenv("ARBOR_NOTIFYWORDS_HOME")
	if arborHome == "" {
		arborHome = filepath.Join(t.TempDir(), "arbor-home")
	}
	session := os.Getenv("ARBOR_NOTIFYWORDS_SESSION")
	if session == "" {
		session = "arbor-notifywords"
	}
	if err := os.MkdirAll(arborHome, 0o700); err != nil {
		t.Fatal(err)
	}
	d := &Desk{ReportExe: exe, ReportHome: arborHome}
	o := StartOptions{Program: ProgramCodex, Name: session, Dir: dir, Effort: "low"}
	g := givenOf(d.giveReport(context.Background(), o, program))
	fmt.Printf("report: own=%v unread=%v missing=%v reported=%v\n", g.report.Own, g.report.Unread, g.report.Missing, g.report.Name != "")
	out := os.Getenv("ARBOR_NOTIFYWORDS_OUT")
	put := func(name, text string) {
		if out == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if len(g.words) == 0 || g.report.Name == "" {
		why := "Arbor adds no report to this start"
		switch {
		case g.report.Unread:
			why = "Arbor could not read your Codex config for certain, so it would add no notify of its own"
		case g.report.Own:
			why = startKind(ProgramCodex).OwnReportReason()
		case g.report.Missing:
			why = "Arbor could not make the report (no Arbor program or home, or the Codex folder " + home + " is not a folder that is there)"
		}
		fmt.Println("standback: " + why)
		put("standback", why+"\n")
		return
	}
	args := startArgsWith(session, program, o, g)
	for _, w := range args {
		if strings.ContainsAny(w, "\n\x00") {
			t.Fatalf("a word with a line break or NUL: %q", w)
		}
	}
	fmt.Println("env: " + g.env)
	for _, w := range g.words {
		fmt.Printf("word: %s\n", w)
	}
	put("argv", strings.Join(args, "\n")+"\n")
	put("report", g.report.Name+"\n")
}

// TestPrintCodexReportChoice prints the conversations the report named
// ARBOR_NOTIFYWORDS_REPORT holds in Arbor's home ARBOR_NOTIFYWORDS_HOME,
// newest first with their times, and the one Arbor takes as the agent's
// (codexcli.AgentConversation over them, as agentops reportedConversation
// does) for the agent folder ARBOR_NOTIFYWORDS_DIR and the Codex folder
// ARBOR_NOTIFYWORDS_CODEX_HOME. With ARBOR_NOTIFYWORDS_OUT it also writes
// there: ids, one "id time" a line, and uses, the one taken ("" for none).
// Built only with the arbor_notifywords tag.
func TestPrintCodexReportChoice(t *testing.T) {
	home, dir := os.Getenv("ARBOR_NOTIFYWORDS_HOME"), os.Getenv("ARBOR_NOTIFYWORDS_DIR")
	codexHome, name := os.Getenv("ARBOR_NOTIFYWORDS_CODEX_HOME"), os.Getenv("ARBOR_NOTIFYWORDS_REPORT")
	if home == "" || dir == "" || codexHome == "" || name == "" {
		t.Fatal("set ARBOR_NOTIFYWORDS_HOME, ARBOR_NOTIFYWORDS_DIR, ARBOR_NOTIFYWORDS_CODEX_HOME and ARBOR_NOTIFYWORDS_REPORT")
	}
	var reported []codexcli.Reported
	var lines strings.Builder
	for _, r := range workspace.Open(home).TurnReportsOf(name) {
		fmt.Fprintf(&lines, "%s %s\n", r.Thread, r.At.Format(time.RFC3339Nano))
		if codexcli.ThreadIDShaped(r.Thread) {
			reported = append(reported, codexcli.Reported{ID: r.Thread, At: r.At})
		}
	}
	uses := codexcli.AgentConversation(codexHome, dir, reported)
	fmt.Print(lines.String())
	fmt.Println("uses: " + uses)
	if out := os.Getenv("ARBOR_NOTIFYWORDS_OUT"); out != "" {
		for file, text := range map[string]string{"ids": lines.String(), "uses": uses + "\n"} {
			if err := os.WriteFile(filepath.Join(out, file), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
