package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const codexFooter = "\n› Ask Codex to do anything\n\n  gpt-6-luna low · ~/work\n"

func TestARowFollowsTheModelOnItsProgramsScreen(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	opencode := read("testdata/opencode/idle-80.txt")
	for _, c := range []struct {
		id, screen, old, now string
		file, before, after  string
	}{
		{programs.IDCodex, codexFooter, "gpt-6-luna low", "gpt-6-terra high", "", "gpt-6-luna", "gpt-6-terra"},
		{programs.IDOpenCode, opencode, "Build · Big Pickle OpenCode", "Build · Small Onion OpenCode · high", "opencode/big-pickle", "opencode/big-pickle", "Small Onion OpenCode"},
		{programs.IDOpenCode, opencode, "Build · Big Pickle OpenCode", "Build · Small Onion OpenCode", "", "Big Pickle OpenCode", "Small Onion OpenCode"},
		{programs.IDOpenCode, opencode, "Build · Big Pickle OpenCode", "Build · Small Onion OpenCode", "local/own-name", "local/own-name", "Small Onion OpenCode"},
		{programs.IDGrok, grokRealScreen(t, "idle-empty"), "Grok 4.7", "Grok 5", "", "Grok 4.7", "Grok 5"},
		{programs.IDAntigravity, agyIdleScreen, "Gemini 4 Hydrogen · high", "Gemini 5 · low", "Gemini 4 Hydrogen (High)", "Gemini 4 Hydrogen (High)", "Gemini 5 (low)"},
		{programs.IDMuse, read("testdata/muse/answered-idle-120.txt"), "  echo · ", "  muse-small · ", "", "echo", "muse-small"},
	} {
		k := programs.ByID(c.id)
		t.Run(k.Name+" "+c.file, func(t *testing.T) {
			if !strings.Contains(c.screen, c.old) {
				t.Fatalf("the screen does not say %q", c.old)
			}
			s, _, alpha, _ := newState(t)
			key := k.RowKey("lit")
			shows := func(screen string) string {
				t.Helper()
				p := CodexPane{Name: "lit", PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: k.Runtime, proc: 70}
				p.takeNote(k.Program, screenLook(k.Program)(screen))
				msg := ClaudePollMsg{At: time.Now(), TokensRead: true, Models: map[string]string{}, ModelsAt: map[string]time.Time{}}
				if c.file != "" {
					msg.Models[key] = c.file
				}
				msg.Codex, msg.OpenCode, msg.Basic = CodexResult{Ok: true}, CodexResult{Ok: true}, CodexResult{Ok: true}
				switch {
				case k.IsCodex():
					msg.Codex.Panes = []CodexPane{p}
				case k.IsOpenCode():
					msg.OpenCode.Panes = []CodexPane{p}
				default:
					msg.Basic.Panes = []CodexPane{p}
				}
				s.handlePoll(msg)
				for _, r := range s.AgentRows() {
					if r.Key == key {
						return r.ShownModel
					}
				}
				t.Fatal("no row")
				return ""
			}
			switched := strings.ReplaceAll(c.screen, c.old, c.now)
			for i, step := range []struct{ screen, want string }{{c.screen, c.before}, {switched, c.after}, {"", c.after}, {c.screen, c.before}} {
				if got := shows(step.screen); got != step.want {
					t.Errorf("read %d: the row says %q, want %q", i, got, step.want)
				}
			}
		})
	}
}

func TestTheCodexSwitchIsReadBeforeTheNextTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	writeModelLines(t, path,
		`{"timestamp":"2026-12-20T10:00:00.000Z","type":"turn_context","payload":{"cwd":"/x","model":"gpt-5.4"}}`,
		`{"timestamp":"2026-12-20T10:02:00.000Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-5.5"}}}`,
		`{"timestamp":"2026-12-20T10:03:00.000Z","type":"event_msg","payload":{"type":"agent_message","thread_settings":{"model":"gpt-9"},"model":"gpt-9"}}`,
	)
	key := programs.CodexKey("b")
	names, times := readModelsAt(&modelCache{}, &tokens.Cache{}, []tokenTarget{{Key: key, Codex: true, Path: func() string { return path }}})
	if names[key] != "gpt-5.5" || times[key].Minute() != 2 {
		t.Errorf("%q at %v", names[key], times[key])
	}
}
