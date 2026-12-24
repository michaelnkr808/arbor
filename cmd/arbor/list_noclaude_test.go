package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func noClaudeRig(t *testing.T, program, tmux string) string {
	t.Helper()
	bin, project, home := t.TempDir(), t.TempDir(), t.TempDir()
	project, _ = filepath.EvalSymlinks(project)
	writeScript(t, filepath.Join(bin, "tmux"), strings.ReplaceAll(tmux, "DIR", project))
	if program != "" {
		writeScript(t, filepath.Join(bin, program), "#!/bin/sh\nexit 1\n")
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHELL", answeringShell(t, bin, ""))
	nothingKnown(t)
	t.Setenv("TMUX", "")
	os.Unsetenv("TMUX")
	if _, err := workspace.Open(home).AddProject(project); err != nil {
		t.Fatal(err)
	}
	return home
}

const oneCodexTmux = "#!/bin/sh\ncase \"$*\" in\n*pane_start_command*) printf 'cx\\t%%1\\tcodex\\tDIR\\t1700000000\\tcodex\\n';;\n*capture-pane*) printf '\\342\\200\\272 Ask Codex to do anything\\n\\n  ? for shortcuts\\n';;\nesac\n"

func TestListShowsOtherProgramsAgentsWithoutClaude(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "\"name\":\"cx\"") || !strings.Contains(out.String(), "\"program\":\"codex\"") {
		t.Errorf("the Codex agent is not listed: %s", out.String())
	}
	if !strings.Contains(errOut.String(), "Claude Code wasn't found on PATH") {
		t.Errorf("nothing says Claude Code is missing: %q", errOut.String())
	}
}

func TestListWithoutClaudeAndWithTmuxFailingIsAnError(t *testing.T) {
	home := noClaudeRig(t, "codex", "#!/bin/sh\necho 'tmux: badly wrong' >&2\nexit 1\n")
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "could not ask tmux") {
		t.Errorf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestListWithNoAgentProgramIsAnError(t *testing.T) {
	home := noClaudeRig(t, "", oneCodexTmux)
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "claude not found on PATH") {
		t.Errorf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}
func TestListSaysInItsJSONThatClaudeCodeWasNotLookedAt(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	var doc listDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != 1 || len(doc.Agents) != 1 || len(doc.Unseen) != 1 || doc.Unseen[0].Program != "claude" || doc.Unseen[0].Reason != claudeGoneText {
		t.Errorf("%s", out.String())
	}
}

func TestListJSONWithNothingUnseenHasNoSuchField(t *testing.T) {
	out, err := json.Marshal(listDoc{Version: listVersion, Agents: []listAgent{}})
	if err != nil || string(out) != "{\"version\":1,\"agents\":[]}" {
		t.Errorf("%s %v", out, err)
	}
}
