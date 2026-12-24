package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const cantTell = "Arbor can't tell whether Claude Code is installed"

func answeringShell(t *testing.T, dir, first string) string {
	t.Helper()
	path := filepath.Join(dir, "loginshell")
	writeScript(t, path, "#!/bin/sh\necho \"$1\" >> "+path+".asked\n"+first+"\neval \"$2\"\n")
	return path
}

func shellStarts(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("SHELL") + ".asked")
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

func silentRig(t *testing.T) string {
	t.Helper()
	home := noClaudeRig(t, "codex", oneCodexTmux)
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "exit 1"))
	return home
}

type lineReader struct {
	lines int
	each  func(n int) error
	last  string
}

func (r *lineReader) Write(p []byte) (int, error) {
	r.lines++
	r.last = string(p)
	return len(p), r.each(r.lines)
}

var errGone = errors.New("the reader went away")

func TestTheContinuousReportStopsWhenItCantTellAboutClaudeCode(t *testing.T) {
	home := silentRig(t)
	out := &lineReader{each: func(int) error { return errGone }}
	var errOut bytes.Buffer
	if code := runReport(nil, home, out, &errOut); code != 1 || out.lines != 0 {
		t.Errorf("exit %d after %d lines: %s", code, out.lines, out.last)
	}
	said := strings.TrimSpace(errOut.String())
	if !strings.Contains(said, "claude not found on PATH") || !strings.Contains(said, "can't tell") || strings.Contains(said, "\n") {
		t.Errorf("the other computer is told %q", said)
	}
}

func TestTheContinuousReportGoesOnWhenClaudeCodeIsNotInstalled(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	out := &lineReader{each: func(int) error { return errGone }}
	var errOut bytes.Buffer
	runReport(nil, home, out, &errOut)
	if out.lines != 1 || !strings.Contains(out.last, "codex:cx") || errOut.Len() != 0 {
		t.Errorf("%d lines, last %q, err %q", out.lines, out.last, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(home, "login-path.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the report wrote to Arbor's home: %v", err)
	}
}

func TestTheContinuousReportFindsAClaudeInstalledMeanwhile(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	later := t.TempDir()
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "PATH=$PATH:"+later))
	out := &lineReader{each: func(n int) error {
		if n == 1 {
			writeScript(t, filepath.Join(later, "claude"), "#!/bin/sh\nexit 1\n")
			return nil
		}
		return errGone
	}}
	var errOut bytes.Buffer
	runReport(nil, home, out, &errOut)
	if out.lines != 2 || !onPath("claude") {
		t.Errorf("%d lines, claude found: %v", out.lines, onPath("claude"))
	}
}

func TestASilentLoginShellIsNotAnswerThatClaudeCodeIsMissing(t *testing.T) {
	home := silentRig(t)
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("list: exit %d: %s", code, errOut.String())
	}
	var doc listDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Agents) != 1 || len(doc.Unseen) != 1 || !strings.Contains(doc.Unseen[0].Reason, cantTell) || !strings.Contains(errOut.String(), cantTell) {
		t.Errorf("list: %s %s", out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "can't tell") {
		t.Errorf("report --once: exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
	ops, err := openActOps(home)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.Release()
	if got := doAct(context.Background(), ops, machines.ActRequest{Act: machines.ActReply, Pane: "%8", ID: "claude:x", Text: "hi"}); got.Done || !strings.Contains(got.Said, cantTell) {
		t.Errorf("act: %+v", got)
	}
}

func TestMCPToolsSayTheyCantTellAboutClaudeCode(t *testing.T) {
	home := silentRig(t)
	p := saveInOnlyProject(t, home, agentRecord("cx", tree.RuntimeCodex, ""), agentRecord("cl", tree.RuntimeClaude, ""))
	e := &reqEnv{t: t, home: home, ws: workspace.Open(home), project: p, paneOf: map[string]string{"%1": "cx"}, sessions: map[string]bool{"cx": true}}
	deps := mcpServeDeps{Unseen: programUnseen, Agents: func(ctx context.Context) ([]arbormcp.Agent, error) {
		list, err := mcpListAgents(ctx, home)
		return mcpAgents(list), err
	}}
	got := mcpServeAnswered(t, e.ops("%1"), deps,
		mcpToolCall("agents", "arbor_agents", map[string]any{}),
		mcpToolCall("cl", "arbor_wait", map[string]any{"name": "cl", "timeout_seconds": 1}),
	)
	for _, id := range []string{"agents", "cl"} {
		if text, _ := mcpText(t, got[id]); !strings.Contains(text, cantTell) {
			t.Errorf("%s: %q", id, text)
		}
	}
}

func TestALoginShellThatWasSilentOnceIsAskedAgain(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	there := t.TempDir()
	writeScript(t, filepath.Join(there, "claude"), "#!/bin/sh\necho '[]'\n")
	dir := t.TempDir()
	t.Setenv("SHELL", answeringShell(t, dir, "test -e "+dir+"/awake || exit 1\nPATH=$PATH:"+there))
	_, _ = mcpListAgents(context.Background(), home)
	if onPath("claude") {
		t.Fatal("claude was found by a silent shell")
	}
	if err := os.WriteFile(filepath.Join(dir, "awake"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	muchLater()
	_, _ = mcpListAgents(context.Background(), home)
	if !onPath("claude") {
		t.Errorf("the shell was started %d times and claude is still not found", shellStarts(t))
	}
}

func TestListStartsTheLoginShellAtMostOnceAndNotEveryTime(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	for run := range 3 {
		newProcess()
		var out, errOut bytes.Buffer
		if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 || !strings.Contains(out.String(), claudeGoneText) {
			t.Fatalf("run %d: exit %d: %s %s", run, code, out.String(), errOut.String())
		}
		if n := shellStarts(t); n != 1 {
			t.Fatalf("after run %d the login shell was started %d times", run, n)
		}
	}
	file := filepath.Join(home, "login-path.json")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	var kept map[string]any
	data, _ := os.ReadFile(file)
	if err := json.Unmarshal(data, &kept); err != nil {
		t.Fatal(err)
	}
	kept["at"] = "2020-01-01T00:00:00Z"
	data, _ = json.Marshal(kept)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	newProcess()
	var out, errOut bytes.Buffer
	runList(nil, home, &out, &errOut)
	if n := shellStarts(t); n != 2 {
		t.Errorf("an old answer was kept: %d starts", n)
	}
}

func putPrograms(t *testing.T, dir, says string) string {
	t.Helper()
	for _, name := range []string{"claude", "codex", "opencode", "grok", "agy", "muse"} {
		writeScript(t, filepath.Join(dir, name), "#!/bin/sh\n"+says+"\n")
	}
	return dir
}

func wantProgramsIn(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if got, err := exec.LookPath(name); got != filepath.Join(dir, name) {
			t.Errorf("%s: %q %v, want the one in %s", name, got, err, dir)
		}
	}
}

func TestAProgramLeftInAUsualFolderNeverBeatsTheOneInUse(t *testing.T) {
	home := noClaudeRig(t, "", oneCodexTmux)
	setKnown(t, putPrograms(t, t.TempDir(), "exit 1"))
	used := putPrograms(t, t.TempDir(), "echo '[]'")
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "PATH=$PATH:"+used))
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Errorf("exit %d: %s", code, errOut.String())
	}
	wantProgramsIn(t, used, "claude", "codex", "opencode", "grok", "agy", "muse")
	if n := shellStarts(t); n != 1 {
		t.Errorf("the login shell was started %d times", n)
	}
}

func TestTheUsualFoldersAreUsedOnlyWhileTheLoginShellIsSilent(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	usual, used, dir := t.TempDir(), t.TempDir(), t.TempDir()
	setKnown(t, usual)
	writeScript(t, filepath.Join(usual, "claude"), "#!/bin/sh\necho '[]'\n")
	writeScript(t, filepath.Join(used, "claude"), "#!/bin/sh\necho '[]'\n")
	t.Setenv("SHELL", answeringShell(t, dir, "test -e "+dir+"/awake || exit 1\nPATH=$PATH:"+used))
	_, _ = mcpListAgents(context.Background(), home)
	wantProgramsIn(t, usual, "claude")
	if err := os.WriteFile(filepath.Join(dir, "awake"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	muchLater()
	_, _ = mcpListAgents(context.Background(), home)
	wantProgramsIn(t, used, "claude")
}

func TestAClaudeOffThePathInAUsualFolderIsNeverLeftOutWithoutAWord(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	usual := t.TempDir()
	setKnown(t, usual)
	claude := filepath.Join(usual, "claude")
	writeScript(t, claude, "#!/bin/sh\necho '[]'\n")
	report := &lineReader{each: func(int) error { return errGone }}
	var out, errOut bytes.Buffer
	if code := runReport(nil, home, report, &errOut); code != 1 || report.lines != 0 || !strings.Contains(errOut.String(), "claude not found on PATH") || !strings.Contains(errOut.String(), claude) {
		t.Errorf("report: exit %d, %d lines, %q", code, report.lines, errOut.String())
	}
	errOut.Reset()
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("list: exit %d: %s", code, errOut.String())
	}
	var doc listDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Agents) != 1 || len(doc.Unseen) != 1 || !strings.Contains(doc.Unseen[0].Reason, claude) || !strings.Contains(errOut.String(), claude) {
		t.Errorf("list: %s %s", out.String(), errOut.String())
	}
	ops, err := openActOps(home)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.Release()
	if got := doAct(context.Background(), ops, machines.ActRequest{Act: machines.ActReply, Pane: "%8", ID: "claude:x", Text: "hi"}); got.Done || !strings.Contains(got.Said, claude) {
		t.Errorf("act: %+v", got)
	}
	if _, err := mcpListAgents(context.Background(), home); err != nil || !strings.Contains(programUnseen("claude"), claude) {
		t.Errorf("mcp: %v, %q", err, programUnseen("claude"))
	}
	if onPath("claude") {
		t.Error("the claude off the PATH was taken into use")
	}
}

func TestThePlainLoginShellIsAskedWhenTheInteractiveOneIsSilent(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	used := t.TempDir()
	writeScript(t, filepath.Join(used, "claude"), "#!/bin/sh\necho '[]'\n")
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "test \"$1\" = -ilc && exec sleep 60\nPATH=$PATH:"+used))
	began := time.Now()
	if err := findReportPrograms(home); err != nil {
		t.Error(err)
	}
	wantProgramsIn(t, used, "claude")
	if took := time.Since(began); took > agentShellTimeout+2*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestAPlainLoginShellWithoutClaudeDoesNotMeanItIsNotInstalled(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "test \"$1\" = -ilc && exit 1"))
	if err := findReportPrograms(home); err == nil || !strings.Contains(err.Error(), "can't tell") {
		t.Errorf("%v", err)
	}
}

func TestAProgramMovedAwayFromTheKeptPathIsLookedForAtOnce(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	first, second, dir := t.TempDir(), t.TempDir(), t.TempDir()
	writeScript(t, filepath.Join(first, "claude"), "#!/bin/sh\necho '[]'\n")
	t.Setenv("SHELL", answeringShell(t, dir, "PATH=$PATH:$(cat "+dir+"/where)"))
	callers := os.Getenv("PATH")
	for i, folder := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(dir, "where"), []byte(folder), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", callers)
		newProcess()
		var out, errOut bytes.Buffer
		runList([]string{"--json"}, home, &out, &errOut)
		wantProgramsIn(t, folder, "claude")
		if n := shellStarts(t); n != i+1 {
			t.Errorf("run %d: %d starts", i, n)
		}
		if i == 0 {
			if err := os.Rename(filepath.Join(first, "claude"), filepath.Join(second, "claude")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMCPSendDoesNotPromiseDeliveryToAnUnseenClaudeCodeAgent(t *testing.T) {
	e, p := provenEnv(t)
	p.parents = map[int]int{9000: 8000, 8000: 503, 503: 400, 400: 1}
	bare := t.TempDir()
	t.Setenv("PATH", bare+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	nothingKnown(t)
	send := func() string {
		got := mcpServeRunWith(t, lookingOps(p.ops(e, "%3")), p.deps(), mcpToolCall("send", "arbor_send", map[string]any{"to": "boss", "message": "please run the tests"}))
		text, isErr := mcpText(t, got["send"])
		if isErr {
			t.Fatal(text)
		}
		return text
	}
	for shell, why := range map[string]string{answeringShell(t, bare, ""): claudeGoneText, "/bin/false": cantTell} {
		t.Setenv("SHELL", shell)
		newProcess()
		if text := send(); !strings.Contains(text, why) || !strings.Contains(text, "may never arrive") || strings.Contains(text, "Sent to") {
			t.Errorf("%q", text)
		}
	}
	writeScript(t, filepath.Join(bare, "claude"), "#!/bin/sh\nexit 1\n")
	if text := send(); !strings.HasPrefix(text, "Sent to boss's mailbox. Arbor types it") {
		t.Errorf("with claude there: %q", text)
	}
}
