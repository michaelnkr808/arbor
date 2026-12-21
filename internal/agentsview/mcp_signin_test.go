package agentsview

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *statusRig) codexAndOpenCode(t *testing.T) {
	t.Helper()
	rec := tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}
	r.look(t, map[string]paneMCP{"cx1": {Rec: rec}, "oc1": {Rec: rec}})
}

func TestSignInNoticeIsSaidOncePerServerAndProgram(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	r.s.tellMCPOld()
	if want := "gh may need a sign-in in Codex: press S"; r.h.notice != want {
		t.Fatalf("notice %q, want %q", r.h.notice, want)
	}
	r.s.mcpOld.signIn.saves.Wait()
	if mcpview.LoadSignIn(r.ws.Home()).WasTold(workspace.MCPCodex, "gh") {
		t.Fatal("the notice was saved as told while it was still on show")
	}
	r.h.notice = ""
	r.s.tellMCPOld()
	if want := "gh may need a sign-in in OpenCode: press S"; r.h.notice != want {
		t.Fatalf("next program: %q, want %q", r.h.notice, want)
	}
	r.s.mcpOld.signIn.saves.Wait()
	if !mcpview.LoadSignIn(r.ws.Home()).WasTold(workspace.MCPCodex, "gh") {
		t.Fatal("the notice was not saved once it was gone")
	}
	r.h.notice = ""
	r.s.tellMCPOld()
	if r.h.notice != "" {
		t.Fatalf("said again: %q", r.h.notice)
	}
	again := &State{}
	again.Start(r.h)
	r.s.mcpOld.signIn.saves.Wait()
	again.mcpOld.look = r.s.mcpOld.look
	again.mcpOld.look.SignIn = mcpview.LoadSignIn(r.ws.Home())
	again.agents.CodexPanes, again.agents.OpenCodePanes, again.agents.Polled = r.s.agents.CodexPanes, r.s.agents.OpenCodePanes, true
	if len(again.RestartRows()) == 0 {
		t.Fatal("the new run lists no agent")
	}
	again.tellMCPSignIn()
	if r.h.notice != "" {
		t.Fatalf("a new run said it again: %q", r.h.notice)
	}
}

func TestSignInNoticeWaitsForTheStatusBarAndCanBeTurnedOff(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	r.h.notice = "something else"
	r.s.tellMCPSignIn()
	if r.h.notice != "something else" || mcpview.LoadSignIn(r.ws.Home()).WasTold(workspace.MCPCodex, "gh") {
		t.Fatalf("it took over a notice: %q", r.h.notice)
	}
	if err := mcpview.SetSignInOff(r.ws.Home(), "gh", true); err != nil {
		t.Fatal(err)
	}
	r.codexAndOpenCode(t)
	r.h.notice = ""
	r.s.tellMCPSignIn()
	if r.h.notice != "" {
		t.Fatalf("said for a server it is off for: %q", r.h.notice)
	}
	if err := mcpview.SetSignInOff(r.ws.Home(), "gh", false); err != nil {
		t.Fatal(err)
	}
	r.codexAndOpenCode(t)
	r.s.tellMCPSignIn()
	if r.h.notice != "gh may need a sign-in in Codex: press S" {
		t.Fatalf("after turning it on again: %q", r.h.notice)
	}
}

func TestSignInNoticeForClaudeAndTheOfferLasts(t *testing.T) {
	r := newStatusRig(t)
	r.s.agents.CodexPanes, r.s.agents.OpenCodePanes = nil, nil
	place(r.s, map[string]workspace.Project{"a1": r.h.project}, session("a1", claudecode.StateIdle))
	r.s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: r.print, Project: r.h.project.ID}}
	r.s.mcpOld.look = lookMCPNow(r.ws, nil, tmuxResult{MCP: r.s.agents.MCPPrints})
	now := time.Now()
	was := mcpNow
	t.Cleanup(func() { mcpNow = was })
	mcpNow = func() time.Time { return now }
	r.s.tellMCPSignIn()
	if want := "gh and odd may need a sign-in in Claude Code: press S"; r.h.notice != want {
		t.Fatalf("notice %q, want %q", r.h.notice, want)
	}
	plan, ok := r.s.MCPSignInPending()
	if !ok || plan.Word != workspace.MCPClaude || strings.Join(plan.Names, ",") != "gh,odd" {
		t.Fatalf("pending %+v %v", plan, ok)
	}
	run := r.s.MCPSignInRun(plan)
	if run.Say != "Sign in inside Claude Code: type /mcp in its pane and pick gh, odd" || len(run.Steps) != 0 {
		t.Fatalf("run %+v", run)
	}
	mcpNow = func() time.Time { return now.Add(3 * time.Minute) }
	if _, ok := r.s.TakeMCPSignIn(); ok {
		t.Fatal("an offer from three minutes ago still holds")
	}
	mcpNow = func() time.Time { return now }
	r.s.mcpOld.signIn.at = now
	r.s.mcpOld.signIn.plan = &plan
	if _, ok := r.s.TakeMCPSignIn(); !ok {
		t.Fatal("a fresh offer was not taken")
	}
	if _, ok := r.s.MCPSignInPending(); ok {
		t.Fatal("S works twice for one notice")
	}
}

func fakeProgram(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSignInRunUsesEachProgramsOwnLogin(t *testing.T) {
	r := newStatusRig(t)
	bins := t.TempDir()
	codex, opencode, muse := fakeProgram(t, bins, "codex"), fakeProgram(t, bins, "opencode"), fakeProgram(t, bins, "muse")
	t.Setenv("PATH", bins+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.s.desk = &tmuxdesk.Desk{ReportExe: "/opt/arbor/bin/arbor", ReportHome: r.ws.Home(), CodexBin: codex, OpenCodeBin: opencode}

	run := r.s.MCPSignInRun(SignInPlan{Word: workspace.MCPCodex, Program: "Codex", Print: r.print, Names: []string{"gh"}})
	if len(run.Steps) != 1 || run.Say != "" {
		t.Fatalf("codex run %+v", run)
	}
	argv := run.Steps[0].Argv
	if len(argv) != 6 || argv[0] != codex || argv[1] != "-c" || !strings.HasPrefix(argv[2], "mcp_servers.gh={") || strings.Join(argv[3:], " ") != "mcp login gh" {
		t.Fatalf("codex argv %q", argv)
	}

	run = r.s.MCPSignInRun(SignInPlan{Word: workspace.MCPMuse, Program: "Muse Code", Print: r.print, Names: []string{"gh"}})
	argv = run.Steps[0].Argv
	if len(argv) != 6 || argv[0] != muse || argv[1] != "-c" || !strings.HasPrefix(argv[2], "mcpServers.gh={") || strings.Join(argv[3:], " ") != "mcp login gh" {
		t.Fatalf("muse run %+v", run)
	}

	run = r.s.MCPSignInRun(SignInPlan{Word: workspace.MCPOpenCode, Program: "OpenCode", Print: r.print, Names: []string{"gh", "tok"}})
	if len(run.Steps) != 2 {
		t.Fatalf("opencode run %+v", run)
	}
	step := run.Steps[0]
	if strings.Join(step.Argv, " ") != opencode+" mcp auth --standalone gh" || len(step.Env) != 1 || !strings.HasPrefix(step.Env[0], "OPENCODE_CONFIG="+filepath.Join(r.ws.Home(), "mcp-signin")+string(os.PathSeparator)) {
		t.Fatalf("opencode step %+v", step)
	}
	data, err := os.ReadFile(step.Cleanup)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCP map[string]json.RawMessage `json:"mcp"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || len(doc.MCP) != 1 || doc.MCP["gh"] == nil {
		t.Fatalf("opencode config %s: %v", data, err)
	}
	if fi, err := os.Stat(step.Cleanup); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode: %v %v", fi, err)
	}

	run = r.s.MCPSignInRun(SignInPlan{Word: workspace.MCPCodex, Program: "Codex", Print: r.print, Names: []string{"odd"}})
	if len(run.Steps) != 0 || !strings.Contains(run.Say, "odd can't be signed in from here") {
		t.Fatalf("a server Codex was not handed: %+v", run)
	}
	run = r.s.MCPSignInRun(SignInPlan{Word: workspace.MCPCodex, Program: "Codex", Print: "ffffffffffffffff", Names: []string{"gh"}})
	if !strings.Contains(run.Say, "can't read the list") {
		t.Fatalf("a list that is gone: %+v", run)
	}
	for _, word := range []string{workspace.MCPGrok, workspace.MCPAntigravity} {
		run = r.s.MCPSignInRun(SignInPlan{Word: word, Program: word, Names: []string{"gh"}})
		if !strings.Contains(run.Say, "type /mcp in its pane") || len(run.Steps) != 0 {
			t.Fatalf("%s: %+v", word, run)
		}
	}
}

func TestSignInOfferEndsWhenItsNoticeLeavesTheStatusBar(t *testing.T) {
	for name, after := range map[string]string{"replaced": "Saved", "cleared": ""} {
		t.Run(name, func(t *testing.T) {
			r := newStatusRig(t)
			r.codexAndOpenCode(t)
			r.s.tellMCPSignIn()
			if _, ok := r.s.MCPSignInPending(); !ok {
				t.Fatalf("no offer while the notice shows: %q", r.h.notice)
			}
			r.h.notice = after
			r.s.CheckSignInOffer(after)
			if _, ok := r.s.MCPSignInPending(); ok {
				t.Fatal("the offer outlived its notice")
			}
			if _, ok := r.s.TakeMCPSignIn(); ok {
				t.Fatal("S took an offer whose notice is gone")
			}
		})
	}
}

func TestSignInNoticeReadsAndWritesNoFileOnTheCallersThread(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	if err := mcpview.SetSignInOff(r.ws.Home(), "gh", true); err != nil {
		t.Fatal(err)
	}
	r.s.tellMCPSignIn()
	if r.h.notice != "gh may need a sign-in in Codex: press S" {
		t.Fatalf("the notice read the file that was saved after the poll: %q", r.h.notice)
	}
	if _, ok := r.s.TakeMCPSignIn(); !ok {
		t.Fatal("no offer to take")
	}
	r.s.mcpOld.signIn.saves.Wait()
	saved := mcpview.LoadSignIn(r.ws.Home())
	if !saved.WasTold(workspace.MCPCodex, "gh") || !saved.NoticeOff("gh") {
		t.Fatalf("the saved state lost a write: %+v", saved)
	}
	look := lookMCPNow(r.ws, nil, tmuxResult{PaneMCP: map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}}}})
	if !look.SignIn.WasTold(workspace.MCPCodex, "gh") || !look.SignIn.NoticeOff("gh") {
		t.Fatalf("the poll did not read the saved state: %+v", look.SignIn)
	}
}

func TestSignInScriptRunsEachLoginAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "helper.json")
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(helper, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := SignInRun{Steps: []SignInStep{
		{Name: "it's gh", Argv: []string{"sh", "-c", "printf '%s|%s' \"$0\" \"$GREETING\" >> " + out, "a b'c"}, Env: []string{"GREETING=hi there"}, Cleanup: helper},
		{Name: "second", Argv: []string{"sh", "-c", "exit 3"}},
	}}
	cmd := exec.Command("sh", "-c", run.Script())
	cmd.Stdin = strings.NewReader("\n")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v\n%s", err, b)
	}
	if got, _ := os.ReadFile(out); string(got) != "a b'c|hi there" {
		t.Errorf("the first login ran as %q", got)
	}
	if _, err := os.Stat(helper); err == nil {
		t.Error("the helper file was left")
	}
}

func TestSignInScriptRemovesItsHelperFilesWhenThePaneIsClosedByHand(t *testing.T) {
	dir := t.TempDir()
	helper, started := filepath.Join(dir, "helper.json"), filepath.Join(dir, "started")
	if err := os.WriteFile(helper, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := SignInRun{Steps: []SignInStep{{
		Name:    "gh",
		Argv:    []string{"sh", "-c", ": > " + started + "; sleep 30"},
		Cleanup: helper,
	}}}
	cmd := exec.Command("sh", "-c", run.Script())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Since(start) > 10*time.Second {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Fatal("the login did not start")
		}
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if _, err := os.Stat(helper); err == nil {
		t.Error("the helper file was left after the pane was closed by hand")
	}
}

func (r *statusRig) codexAndClaudeDue(t *testing.T) {
	t.Helper()
	r.s.agents.OpenCodePanes = nil
	place(r.s, map[string]workspace.Project{"a1": r.h.project}, session("a1", claudecode.StateIdle))
	r.s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: r.print, Project: r.h.project.ID}}
	r.s.mcpOld.look = lookMCPNow(r.ws, nil, tmuxResult{
		MCP:     r.s.agents.MCPPrints,
		PaneMCP: map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}}},
	})
}

func TestTwoProgramsDueAreOfferedOneAtATimeAndNoneIsLost(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndClaudeDue(t)
	codex := "gh may need a sign-in in Codex: press S"
	claude := "gh and odd may need a sign-in in Claude Code: press S"

	r.s.tellMCPSignIn()
	if r.h.notice != codex {
		t.Fatalf("first offer %q", r.h.notice)
	}
	r.s.tellMCPSignIn()
	r.s.tellMCPSignIn()
	if r.h.notice != codex {
		t.Fatalf("the offer on show was replaced: %q", r.h.notice)
	}
	if plan, ok := r.s.MCPSignInPending(); !ok || plan.Word != workspace.MCPCodex {
		t.Fatalf("the offer on show is not Codex's: %+v %v", plan, ok)
	}
	r.s.mcpOld.signIn.saves.Wait()
	if saved := mcpview.LoadSignIn(r.ws.Home()); saved.WasTold(workspace.MCPCodex, "gh") || saved.WasTold(workspace.MCPClaude, "gh") {
		t.Fatal("something was saved as told before it had ended")
	}

	if _, ok := r.s.TakeMCPSignIn(); !ok {
		t.Fatal("S did not take the Codex offer")
	}
	r.h.notice = ""
	r.s.tellMCPSignIn()
	if r.h.notice != claude {
		t.Fatalf("after Codex's offer was answered: %q", r.h.notice)
	}
	r.s.mcpOld.signIn.saves.Wait()
	saved := mcpview.LoadSignIn(r.ws.Home())
	if !saved.WasTold(workspace.MCPCodex, "gh") || saved.WasTold(workspace.MCPClaude, "gh") {
		t.Fatalf("saved: codex %v claude %v", saved.WasTold(workspace.MCPCodex, "gh"), saved.WasTold(workspace.MCPClaude, "gh"))
	}
}

func TestAnOfferPushedOffTheBarByAnotherNoticeComesBack(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndClaudeDue(t)
	r.s.tellMCPSignIn()
	if want := "gh may need a sign-in in Codex: press S"; r.h.notice != want {
		t.Fatalf("first offer %q", r.h.notice)
	}
	r.h.notice = "Started web"
	r.s.tellMCPSignIn()
	if r.h.notice != "Started web" {
		t.Fatalf("it took over a notice: %q", r.h.notice)
	}
	r.h.notice = ""
	r.s.tellMCPSignIn()
	if want := "gh may need a sign-in in Codex: press S"; r.h.notice != want {
		t.Fatalf("the offer never seen was not made again: %q", r.h.notice)
	}
	r.s.mcpOld.signIn.saves.Wait()
	if mcpview.LoadSignIn(r.ws.Home()).WasTold(workspace.MCPCodex, "gh") {
		t.Fatal("an offer that was never seen was saved as told")
	}
}

func TestAnOfferLeftOnTheBarTooLongEndsAndTheNextOneFollows(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndClaudeDue(t)
	now := time.Now()
	was := mcpNow
	t.Cleanup(func() { mcpNow = was })
	mcpNow = func() time.Time { return now }
	r.s.tellMCPSignIn()
	mcpNow = func() time.Time { return now.Add(3 * time.Minute) }
	r.s.tellMCPSignIn()
	if want := "gh and odd may need a sign-in in Claude Code: press S"; r.h.notice != want {
		t.Fatalf("after the first offer timed out: %q", r.h.notice)
	}
	r.s.mcpOld.signIn.saves.Wait()
	if !mcpview.LoadSignIn(r.ws.Home()).WasTold(workspace.MCPCodex, "gh") {
		t.Fatal("an offer that stayed up its whole time was not saved as told")
	}
}
