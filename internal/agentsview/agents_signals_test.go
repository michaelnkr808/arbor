package agentsview

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAnIdleOpenCodeAgentThatAskedSaysSoAndWStopsThere(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.Tokens = map[string]tokens.Figure{"opencode:oc": {Tokens: 1000, Asked: true}}
	m.agents.OpenCodePanes = []CodexPane{ocPane(CodexIdle)}
	row := m.openCodeRow(ocPane(CodexIdle))
	if !row.Asked || row.State != "asked?" {
		t.Errorf("row %q asked %v", row.State, row.Asked)
	}
	if rows := m.nextUpRows(); len(rows) != 1 || rows[0].Key != "opencode:oc" {
		t.Errorf("W visits %+v", rows)
	}
}

func TestAFrozenScreenIsQuietForEveryProgramArborReads(t *testing.T) {
	for _, id := range []string{programs.IDOpenCode, programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		k := programs.ByID(id)
		m, _, _, _ := newState(t)
		start := time.Now()
		now := start
		m.agents.QuietAfter, m.agents.Now = time.Minute, func() time.Time { return now }
		pane := CodexPane{Name: "a", State: CodexWorking, PaneID: "%5", Path: "/p", Runtime: k.Runtime, Created: start}
		row := func() Row {
			if k.IsOpenCode() {
				return m.openCodeRow(pane)
			}
			return m.basicRow(pane)
		}
		if k.IsOpenCode() {
			m.agents.OpenCodePanes = []CodexPane{pane}
		} else {
			m.agents.BasicPanes = []CodexPane{pane}
		}
		res := QuietResult{Ran: true, Prints: map[string]string{"a": "same"}}
		m.ApplyQuiet(res, now)
		now = start.Add(2 * time.Minute)
		if evs := m.ApplyQuiet(res, now); len(evs) != 1 {
			t.Errorf("%s: events %+v", id, evs)
		}
		if got := row(); got.State != "quiet 2m" {
			t.Errorf("%s: row %q", id, got.State)
		}
	}
}

func TestAStatusLineThatMovesByItselfDoesNotHideAFrozenScreen(t *testing.T) {
	for name, screens := range map[string][2]string{
		"opencode":    {"  ran a tool\n   ■⬝⬝ esc interrupt   9.9K (5%)", "  ran a tool\n   ⬝⬝■ esc again to interrupt   9.9K (5%)"},
		"grok":        {"  ◆ Running\n ⠙ sleep 30… 59s   59s [stop]", "  ◆ Running\n ⠦ sleep 30… 1m 2s   1m 2s [stop]"},
		"antigravity": {"  ls\n ⣾ Generating... (59s)\nesc to cancel", "  ls\n ⣽ Generating... (1m 2s)\nesc to cancel"},
	} {
		if Fingerprint(screens[0]) != Fingerprint(screens[1]) {
			t.Errorf("%s: the moving status line changed the fingerprint", name)
		}
		if Fingerprint(screens[0]) == Fingerprint("  new output\n"+screens[0]) {
			t.Errorf("%s: new output did not change the fingerprint", name)
		}
	}
}

func codexThreadFile(t *testing.T, home, dir, id string, at time.Time, used int, forkedFrom string) {
	t.Helper()
	stamp := at.UTC().Format("2006-01-02T15-04-05")
	meta := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + dir + `","originator":"codex-tui","source":"cli","forked_from_id":"` + forkedFrom + `","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"}}`
	count := `{"timestamp":"` + tsAgo(time.Minute) + `","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":` + strconv.Itoa(used) + `},"model_context_window":100000}}}`
	day := at.UTC().Format("2006/01/02")
	putFile(t, filepath.Join(home, ".codex", "sessions", filepath.FromSlash(day), "rollout-"+stamp+"-"+id+".jsonl"), meta+"\n"+count+"\n")
}

func TestTwoCodexAgentsInOneFolderDoNotShareFigures(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	codexThreadFile(t, home, dir, "newest", start.Add(time.Minute), 10000, "")
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}, {Name: "b", Path: dir, PaneID: "%2", Created: start}}
	got, _ := readFiles(&tokens.Cache{}, tokenTargets(home, codexHome(home), nil, nil, panes))
	if len(got) != 0 {
		t.Errorf("figures shared by two agents: %+v", got)
	}
}

func TestABranchedCodexAgentShowsItsOwnFigures(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	codexThreadFile(t, home, dir, "parent", start.Add(-time.Minute), 70000, "")
	codexThreadFile(t, home, dir, "branch", start.Add(time.Minute), 10000, "parent")
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}}
	got, _ := readFiles(&tokens.Cache{}, tokenTargets(home, codexHome(home), nil, nil, panes))
	if got["codex:a"].Text() != "10%" {
		t.Errorf("the branch shows %+v", got)
	}
}
