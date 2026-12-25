package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/usagehook"
)

func TestAClaudeRowNamesTheModelAsSoonAsItIsSwitched(t *testing.T) {
	for _, c := range []struct{ said, told, want, again, branch string }{
		{"`Opus 5.6`", "", "Opus 5.6", "--model opus", "opus"},
		{"`Opus 5.6`", "claude-opus-5-6", "claude-opus-5-6", "--model claude-opus-5-6", "claude-opus-5-6"},
		{"`Opus 5.6 (1M context)`", "claude-opus-5-6[1m]", "claude-opus-5-6", "--model claude-opus-5-6", "claude-opus-5-6"},
		{"`Default (recommended)`", "", "Default (recommended)", "", ""},
	} {
		statusLine := c.told != ""
		t.Run(fmt.Sprintf("%s, status line %q", c.said, c.told), func(t *testing.T) {
			k := programs.ByID(programs.IDClaudeCode)
			sc := startedOnDefault(t, k, "opus")
			const start = "Sat Nov 28 09:00:00 2026"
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
			transcript := filepath.Join(sc.m.userHome, ".claude", "projects", crew.Slug(real), helperConversation+".jsonl")
			if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
				t.Fatal(err)
			}
			text, at := "", time.Now().Add(time.Second)
			says := func(line string) {
				t.Helper()
				at = at.Add(time.Second)
				text += fmt.Sprintf(line, at.UTC().Format(time.RFC3339Nano)) + "\n"
				if err := os.WriteFile(transcript, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tells := func(id string) {
				t.Helper()
				if statusLine {
					at = at.Add(time.Second)
					in := strings.NewReader(`{"session_id":"` + helperConversation + `","model":{"id":"` + id + `"},"context_window":{"used_percentage":9}}`)
					usagehook.RunCommand([]string{"--config-dir", sc.ws.Home()}, in, &strings.Builder{}, at)
				}
			}
			key := ""
			shows := func() string {
				t.Helper()
				sc.setSessions("helper")
				sc.setPanes("7300\thelper\t%73\t" + sc.a.Path + "\t" + sc.a.ID)
				sc.listing(fakeSession{ID: "a0000077", Name: "helper", Cwd: sc.a.Path, State: "idle", Status: "idle", PID: 7300, SessionID: helperConversation})
				sc.poll(t)
				for _, r := range sc.m.agents.AgentRows() {
					if r.TmuxName == "helper" {
						key = r.Key
						return r.ShownModel
					}
				}
				t.Fatal("no row")
				return ""
			}
			tells("claude-fable-5-2")
			says(`{"type":"user","timestamp":"%s","message":{"role":"user","content":"go on"}}`)
			says(`{"type":"assistant","timestamp":"%s","message":{"model":"claude-fable-5-2","content":[]}}`)
			if got := shows(); got != "claude-fable-5-2" {
				t.Fatalf("before the switch: %q", got)
			}
			says(`{"type":"user","isMeta":true,"timestamp":"%[1]s","message":{"role":"user","content":"<local-command-caveat>Caveat: a command</local-command-caveat>"}}` + "\n" +
				`{"type":"user","timestamp":"%[1]s","message":{"role":"user","content":"<command-name>/model</command-name>\n            <command-message>model</command-message>\n            <command-args></command-args>"}}` + "\n" +
				`{"type":"user","timestamp":"%[1]s","message":{"role":"user","content":"<local-command-stdout>Set model to ` + c.said + ` and saved as your default for new sessions</local-command-stdout>"}}`)
			tells(c.told)
			if got := shows(); got != c.want {
				t.Errorf("one poll after the switch the row says %q, want %q", got, c.want)
			}
			says(`{"type":"assistant","timestamp":"%s","message":{"model":"claude-fable-5-2","content":[]}}`)
			if got := shows(); got != c.want {
				t.Errorf("the answer begun before the switch took the row back to %q", got)
			}
			if got := sc.m.agents.BranchSource(key); got.Fork != helperConversation || got.Model != c.branch {
				t.Errorf("b forks %q on %q, want %q", got.Fork, got.Model, c.branch)
			}
			sc.setSessions()
			sc.setPanes()
			before := len(sc.tmuxCallsNamed(t, "new-session"))
			if _, err := sc.m.agents.ResumeAgent(context.Background(), k.Runtime, helperConversation, sc.a.Path, "helper", false); err != nil {
				t.Fatal(err)
			}
			calls := sc.tmuxCallsNamed(t, "new-session")
			if len(calls) != before+1 || !strings.Contains(strings.Join(calls[before], " "), c.again) || c.again == "" && slices.Contains(calls[before], "--model") {
				t.Errorf("started again with %v, want %q", calls[before:], c.again)
			}
		})
	}
}
