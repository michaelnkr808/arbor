package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestListShowsOtherProgramsAgentsWhenClaudeFails(t *testing.T) {
	first := claudeFirstTry
	claudeFirstTry = 3 * time.Second
	t.Cleanup(func() { claudeFirstTry = first })
	for name, c := range map[string]struct{ body, why string }{
		"exits with an error": {"echo 'not signed in' >&2; exit 1", "not signed in"},
		"prints nonsense":     {"echo 'Welcome to Claude'", "did not print a JSON list"},
		"hangs":               {"exec sleep 60", "took too long"},
	} {
		t.Run(name, func(t *testing.T) {
			home := noClaudeRig(t, "codex", oneCodexTmux)
			writeScript(t, filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "claude"), "#!/bin/sh\n"+c.body+"\n")
			saveInOnlyProject(t, home, agentRecord("cl", tree.RuntimeClaude, ""))
			var out, errOut bytes.Buffer
			if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
				t.Fatalf("exit %d: %s", code, errOut.String())
			}
			var doc listDoc
			if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, a := range doc.Agents {
				found = found || a.Name == "cx" && a.Program == "codex" && a.State == "idle"
			}
			if !found {
				t.Errorf("the Codex agent is not listed: %s", out.String())
			}
			if len(doc.Unseen) != 1 || doc.Unseen[0].Program != "claude" || !strings.Contains(doc.Unseen[0].Reason, "couldn't be read") || !strings.Contains(doc.Unseen[0].Reason, c.why) {
				t.Errorf("unseen: %+v", doc.Unseen)
			}
			if !strings.Contains(errOut.String(), "couldn't be read") {
				t.Errorf("stderr: %q", errOut.String())
			}
		})
	}
}

func TestListWithOnlyAFailingClaudeIsAnError(t *testing.T) {
	home := noClaudeRig(t, "claude", "#!/bin/sh\nexit 0\n")
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "could not list the Claude sessions") {
		t.Errorf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}
