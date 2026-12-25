package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const olderConversation = "44444444-5555-4666-8777-888888888888"

func TestAClaudeStartsAgainOnTheModelOfTheConversationThatIsOpen(t *testing.T) {
	type said struct {
		conv, line string
		ago        time.Duration
	}
	answer := func(model string) string {
		return `{"type":"assistant","timestamp":"%s","message":{"model":"` + model + `","content":[]}}`
	}
	set := func(name string) string {
		return `{"type":"user","timestamp":"%s","message":{"role":"user","content":"<local-command-stdout>Set model to ` + name + `</local-command-stdout>"}}`
	}
	const hello = `{"type":"user","timestamp":"%s","message":{"role":"user","content":"hello"}}`
	const own, older, cleared = helperConversation, olderConversation, clearedConversation
	for name, c := range map[string]struct {
		kept, says []said
		row, again string
	}{
		"a switch, then an older conversation": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, answer("claude-fable-5-2"), 0}, {own, set("Opus 5.6"), 0}, {conv: older}},
			"claude-haiku-4-5", "claude-haiku-4-5"},
		"a switch in one with no answer": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, set("Opus 5.6"), 0}, {conv: older}},
			"claude-haiku-4-5", "claude-haiku-4-5"},
		"no switch, from Opus to Sonnet": {
			[]said{{older, answer("claude-sonnet-4-5"), time.Hour}},
			[]said{{own, answer("claude-opus-4-5"), 0}, {conv: older}},
			"claude-sonnet-4-5", "claude-sonnet-4-5"},
		"nothing said before it": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{conv: own}, {conv: older}},
			"claude-haiku-4-5", "claude-haiku-4-5"},
		"the older one was switched last": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}, {older, set("Sonnet 4.5"), time.Hour - time.Minute}},
			[]said{{own, set("Opus 5.6"), 0}, {conv: older}},
			"Sonnet 4.5", "sonnet"},
		"plan mode, then an older one on Sonnet": {
			[]said{{older, answer("claude-sonnet-4-5"), time.Hour}},
			[]said{{own, set("Opus Plan Mode"), 0}, {conv: older}},
			"claude-sonnet-4-5", "claude-sonnet-4-5"},
		"and back to where the switch was made": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, answer("claude-fable-5-2"), 0}, {own, set("Opus 5.6"), 0}, {conv: older}, {conv: own}},
			"Opus 5.6", "opus"},
		"and back to its own default": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, answer("claude-opus-4-5"), 0}, {conv: older}, {conv: own}},
			"claude-opus-4-5", ""},
		"and back to the default picked there": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, answer("claude-fable-5-2"), 0}, {own, set("Default (recommended)"), 0}, {own, answer("claude-opus-4-5"), 0}, {conv: older}, {conv: own}},
			"claude-opus-4-5", ""},
		"an older one last put in plan mode": {
			[]said{{older, set("Opus Plan Mode"), 2 * time.Hour}, {older, answer("claude-sonnet-4-5"), time.Hour}},
			[]said{{own, answer("claude-fable-5-2"), 0}, {conv: older}},
			"claude-sonnet-4-5", "opusplan"},
		"a switch in the older one": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, set("Opus 5.6"), 0}, {conv: older}, {older, set("Sonnet 4.5"), 0}},
			"Sonnet 4.5", "sonnet"},
		"a new one after the older one": {
			[]said{{older, answer("claude-haiku-4-5"), time.Hour}},
			[]said{{own, set("Opus 5.6"), 0}, {conv: older}, {cleared, hello, 0}},
			"", "claude-haiku-4-5"},
		"a new one after a switch": {
			nil,
			[]said{{own, answer("claude-fable-5-2"), 0}, {own, set("Opus 5.6"), 0}, {cleared, hello, 0}},
			"", "opus"},
		"a new one that Claude Code moved to Sonnet": {
			nil,
			[]said{{own, answer("claude-opus-4-5"), 0}, {own, set("Opus 4.5"), 0}, {cleared, answer("claude-sonnet-4-5"), 0}},
			"claude-sonnet-4-5", "claude-sonnet-4-5"},
	} {
		t.Run(name, func(t *testing.T) {
			k := programs.ByID(programs.IDClaudeCode)
			sc := startedOnDefault(t, k, "opus")
			n := agentNamed(sc.m.tree, "helper")
			const start = "Sat Nov 28 09:00:00 2026"
			window := sc.m.agents.Inner().Started["helper"]
			window.Role, window.ModelFrom, window.Pane, window.PID, window.Start = "Anyone", tree.ModelDefault, "%73", 7300, start
			sc.m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
				if pid == 7300 || pid == os.Getpid() {
					return start, nil
				}
				return "", os.ErrNotExist
			}, nil)
			real, err := filepath.EvalSymlinks(sc.a.Path)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(sc.m.userHome, ".claude", "projects", crew.Slug(real))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{}
			write := func(s said, at time.Time) {
				t.Helper()
				if s.line == "" {
					return
				}
				files[s.conv] += fmt.Sprintf(s.line, at.UTC().Format(time.RFC3339Nano)) + "\n"
				if err := os.WriteFile(filepath.Join(dir, s.conv+".jsonl"), []byte(files[s.conv]), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, s := range c.kept {
				write(s, time.Now().Add(-s.ago))
			}
			row, last := "", ""
			for _, s := range c.says {
				sc.m.agents.Inner().Started["helper"] = window
				time.Sleep(5 * time.Millisecond)
				write(s, time.Now())
				time.Sleep(5 * time.Millisecond)
				sc.setSessions("helper")
				sc.setPanes("7300\thelper\t%73\t" + sc.a.Path + "\t" + sc.a.ID)
				sc.listing(fakeSession{ID: s.conv[:8], Name: "helper", Cwd: sc.a.Path, State: "idle", Status: "idle", PID: 7300, SessionID: s.conv})
				sc.poll(t)
				sc.poll(t)
				last = s.conv
				for _, r := range sc.m.agents.AgentRows() {
					if r.TmuxName == "helper" {
						row = r.ShownModel
					}
				}
			}
			if row != c.row || n.ResumeID != last {
				t.Fatalf("the row says %q in %q, want %q in %q", row, n.ResumeID, c.row, last)
			}
			sc.setSessions()
			sc.setPanes()
			before := len(sc.tmuxCallsNamed(t, "new-session"))
			if _, err := sc.m.agents.ResumeAgent(context.Background(), k.Runtime, last, sc.a.Path, "helper", false); err != nil {
				t.Fatal(err)
			}
			calls := sc.tmuxCallsNamed(t, "new-session")
			args := strings.Join(calls[len(calls)-1], " ") + " "
			if len(calls) != before+1 || c.again == "" && strings.Contains(args, "--model ") || c.again != "" && !strings.Contains(args, "--model "+c.again+" ") {
				t.Errorf("recorded %q from %q, started again with %v, want %q", n.AgentModel, n.ModelFrom, calls[before:], c.again)
			}
		})
	}
}

const placeOpenCode = `
import json, sqlite3, sys
db, own, older, folder, now = sqlite3.connect(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4], int(sys.argv[5])
db.execute("UPDATE session_v2 SET id = ? WHERE id = ?", (own, "ses_" + "C" * 26))
db.execute("UPDATE session_message SET session_id = ? WHERE session_id = ?", (own, "ses_" + "C" * 26))
for session, began, answered, model in ((own, now, now + 1, "big-pickle"), (older, now - 7200000, now - 3600000, "model-d")):
    db.execute("UPDATE session_v2 SET directory = ?, time_created = ?, time_updated = ?, model = ? WHERE id = ?", (folder, began, answered, json.dumps({"id": model, "providerID": "opencode"}), session))
    row, raw = db.execute("SELECT id, data FROM session_message WHERE session_id = ? AND type = 'assistant'", (session,)).fetchone()
    data = json.loads(raw)
    data["time"], data["model"] = {"created": answered, "completed": answered}, {"id": model, "providerID": "opencode"}
    db.execute("UPDATE session_message SET data = ? WHERE id = ?", (json.dumps(data), row))
db.commit()
`

func TestAnOpenCodeStartsAgainOnTheModelOfTheSessionThatIsOpen(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	c, older := ocShownEnv(t)
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	if out, err := exec.Command(python, "-I", "-c", placeOpenCode, tokens.OpenCodeDB(c.m.userHome), ocOldID, older, c.wt, now).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	look := func(title, model string) string {
		t.Helper()
		setCapture(t, strings.ReplaceAll(c.screen, "Big Pickle OpenCode", model+" OpenCode"))
		c.setPanes(ocPaneLineIn(c.name, "%1", c.wt), "%1\tOC | "+title, "%1 120x40 72000")
		for range 3 {
			c.poll(t)
		}
		for _, r := range c.m.agents.AgentRows() {
			if r.TmuxName == c.name {
				return r.ShownModel
			}
		}
		return ""
	}
	if row, n := look("Fix the login page", "Big Pickle"), c.node(t); row != "opencode/big-pickle" || n.AgentModel != row || n.ResumeID != ocOldID {
		t.Fatalf("its own session: the row says %q, recorded %q in %q", row, n.AgentModel, n.ResumeID)
	}
	row, n := look("Add the missing tests", "Model D"), c.node(t)
	if row != "opencode/model-d" || n.ResumeID != older {
		t.Fatalf("the older session: the row says %q in %q", row, n.ResumeID)
	}
	if n.AgentModel != row || n.ModelShown != "" || n.ModelFrom != tree.ModelPicked {
		t.Errorf("the row says %q, recorded %q from %q, shown %q", row, n.AgentModel, n.ModelFrom, n.ModelShown)
	}
}
