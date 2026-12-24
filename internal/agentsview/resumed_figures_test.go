package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const resumedAsk = "Shall I go on?"

func ocSes(letter string) string { return "ses_" + strings.Repeat(letter, 26) }

func resumedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/opencode_resumed.db", tokens.OpenCodeDB(home))
	return home
}

func shownOpenCode(t *testing.T, home string, seen *openCodeSeen, panes ...CodexPane) map[string]tokens.Figure {
	t.Helper()
	for i := range panes {
		panes[i].Runtime, panes[i].Created = "opencode", time.UnixMilli(1800000000000)
	}
	out := map[string]tokens.Figure{}
	for key, fig := range readPrograms(&tokens.Cache{}, programTargets(home, panes, nil, nil, seen)) {
		out[strings.TrimPrefix(key, programs.ByID(programs.IDOpenCode).RowKey(""))] = fig
	}
	return out
}

func TestAnOpenCodeStartedByHandWithASessionShowsItsFigures(t *testing.T) {
	home := resumedHome(t)
	for _, line := range []string{
		"opencode --session " + ocSes("A"),
		"opencode -s " + ocSes("A") + " --auto",
		"/opt/bin/opencode --session=" + ocSes("A"),
	} {
		seen := &openCodeSeen{panes: map[string]int{"%1": 100}, parents: map[int]int{100: 1, 101: 100, 102: 101}, args: map[int]string{101: line, 102: "opencode run --session " + ocSes("B")},
			procs: []runningProc{{PID: 102, PPID: 101, Cwd: "/work/kept"}, {PID: 101, PPID: 100, Cwd: "/work/kept"}}}
		if got := shownOpenCode(t, home, seen, CodexPane{Name: "mine", Path: "/work/kept", PaneID: "%1"}); got["mine"].Tokens != 1000 || !got["mine"].Asked {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func TestTheRunningCommandDecidesOverAnOldRecord(t *testing.T) {
	home := resumedHome(t)
	seen := &openCodeSeen{panes: map[string]int{"%1": 100}, parents: map[int]int{100: 1}, procs: []runningProc{{PID: 100, Cwd: "/work/kept"}},
		named: map[string]string{"mine": ocSes("A")}}
	pane := CodexPane{Name: "mine", Path: "/work/kept", PaneID: "%1"}
	if got := shownOpenCode(t, home, seen, pane); got["mine"].Tokens != 1000 {
		t.Errorf("the command line can't be read: %+v, want the record's", got)
	}
	seen.args = map[int]string{100: "opencode"}
	if got := shownOpenCode(t, home, seen, pane); len(got) != 0 {
		t.Errorf("started again by hand with no session: %+v", got)
	}
	seen.args = map[int]string{100: "opencode --session " + ocSes("B")}
	if got := shownOpenCode(t, home, seen, pane); got["mine"].Tokens != 2000 {
		t.Errorf("started by hand in another session: %+v", got)
	}
}

func TestOpenCodeAgentsInOneFolderNeverShowEachOthersFigures(t *testing.T) {
	home := resumedHome(t)
	a, b := CodexPane{Name: "a", Path: "/work/kept", PaneID: "%1"}, CodexPane{Name: "b", Path: "/work/kept", PaneID: "%2"}
	seen := func(first, second string) *openCodeSeen {
		return &openCodeSeen{panes: map[string]int{"%1": 100, "%2": 200}, parents: map[int]int{100: 1, 200: 1},
			procs: []runningProc{{PID: 100, Cwd: "/work/kept"}, {PID: 200, Cwd: "/work/kept"}}, args: map[int]string{100: first, 200: second}}
	}
	if got := shownOpenCode(t, home, seen("opencode --session "+ocSes("A"), "opencode --session "+ocSes("B")), a, b); got["a"].Tokens != 1000 || got["b"].Tokens != 2000 {
		t.Errorf("both known: %+v", got)
	}
	if got := shownOpenCode(t, home, seen("opencode --session "+ocSes("A"), "opencode"), a, b); got["a"].Tokens != 1000 || len(got) != 1 {
		t.Errorf("one known: %+v", got)
	}
	if got := shownOpenCode(t, home, seen("opencode --session "+ocSes("A"), "opencode --session "+ocSes("A")), a, b); len(got) != 0 {
		t.Errorf("both on one session: %+v", got)
	}
	outside := seen("opencode --session "+ocSes("C"), "opencode --session "+ocSes("D"))
	outside.procs[0].Cwd, outside.procs[1].Cwd = "/work/new", "/work/new"
	if got := shownOpenCode(t, home, outside, CodexPane{Name: "a", Path: "/work/new", PaneID: "%1"}); got["a"].Tokens != 3000 {
		t.Errorf("beside one outside Arbor in the newer session: %+v", got)
	}
}

func TestAnOpenCodeRowNeverShowsASessionSomeoneElseLeft(t *testing.T) {
	home := resumedHome(t)
	for _, c := range []struct {
		who          string
		id           string
		paused, gone bool
	}{
		{"a paused agent", ocSes("D"), true, false},
		{"a paused agent that had used /new", ocSes("Y"), true, false},
		{"a deleted agent", "", false, true},
	} {
		m, h, _, _ := newState(t)
		for _, name := range []string{"mine", "other"} {
			n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.Kept, n.AgentRuntime, n.Process.TmuxSession, n.ResumeID = true, "opencode", name, ocSes("C")
			if name == "other" {
				n.ResumeID, n.Paused, n.EndedByYou = c.id, c.paused, c.gone
			}
		}
		named, held := m.openCodeSessions()
		for _, title := range []string{"", "OC | Fix the login page"} {
			seen := &openCodeSeen{named: named, held: held, titles: map[string]string{"%1": title}}
			if got := shownOpenCode(t, home, seen, CodexPane{Name: "mine", Path: "/work/new", PaneID: "%1"}); got["mine"].Tokens != 3000 || !got["mine"].Asked {
				t.Errorf("%s, title %q: %+v", c.who, title, got)
			}
		}
	}
}

func TestAnOpenCodeRowFollowsTheSessionItsPaneShows(t *testing.T) {
	home := resumedHome(t)
	seen := &openCodeSeen{named: map[string]string{"mine": ocSes("C")}, titles: map[string]string{"%1": "OC | Add the missing tests"}}
	pane := CodexPane{Name: "mine", Path: "/work/new", PaneID: "%1"}
	if got := shownOpenCode(t, home, seen, pane); got["mine"].Tokens != 4000 {
		t.Errorf("moved: %+v", got)
	}
	seen.titles["%1"] = "OpenCode"
	if got := shownOpenCode(t, home, seen, pane); got["mine"].Tokens != 3000 || got["mine"].Asked {
		t.Errorf("after a bare /new: %+v, want its figures and no asked?", got)
	}
}

func TestEveryProgramKeepsItsFiguresWhenStartedAgain(t *testing.T) {
	const old, fresh = "5b6c7d8e-4444-4abc-9def-0123456789ab", "6f1e2d3c-1111-4abc-8def-0123456789ab"
	started := time.UnixMilli(1800000000000)
	type shown struct {
		model, context string
		asked          bool
	}
	for _, k := range programs.All() {
		id, next, want := old, fresh, shown{}
		dir := t.TempDir()
		home := resumedHome(t)
		t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
		var sessions []claudecode.Session
		switch k.ID {
		case programs.IDClaudeCode:
			want = shown{"claude-opus-4-8", "38k", true}
			putFile(t, filepath.Join(claudeSessionDir(home, dir), old+".jsonl"),
				`{"type":"assistant","timestamp":"2026-12-01T10:00:00.000Z","message":{"role":"assistant","model":"claude-opus-4-8","content":[{"type":"text","text":"`+resumedAsk+`"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":10000,"cache_read_input_tokens":28000}}}`+"\n")
		case programs.IDCodex:
			want = shown{"gpt-test", "70%", true}
			codexThreadFile(t, home, dir, old, started.Add(-24*time.Hour), 70000, "")
			files, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "*.jsonl"))
			begun, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			putFile(t, files[0], string(begun)+`{"timestamp":"2026-12-01T10:00:00.000Z","type":"turn_context","payload":{"model":"gpt-test"}}`+"\n"+
				`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"`+resumedAsk+`"}]}}`+"\n")
		case programs.IDOpenCode:
			dir, id, next, want = "/work/kept", ocSes("A"), ocSes("Z"), shown{"opencode/model-a", "1k", true}
		case programs.IDGrok:
			want = shown{"", "14k", false}
			copyInto(t, "../tokens/testdata/grok-usage.json", tokens.GrokUsageFile(home, old))
		case programs.IDAntigravity:
			want = shown{"Test Model (High)", "12%", false}
			copyInto(t, "../tokens/testdata/antigravity.db", filepath.Join(agycli.Home(home), "conversations", old+".db"))
			agyLast(t, home, map[string]string{dir: old})
		}
		for _, how := range []string{"started again", "closed"} {
			m, h, _, _ := newState(t)
			h.home = home
			n, err := h.tree.AddAgentNode(tree.RootID, "ag", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.Kept, n.AgentRuntime, n.Process.TmuxSession, n.WorktreePath = true, k.Runtime, "ag", dir
			n.ResumeID, n.ReportAs, n.ResumeReported = id, "", false
			expect := want
			if how == "closed" {
				n.ResumeID, n.PrevResumeIDs = "", []string{id}
				if k.Learns(programs.ConversationNamed) {
					n.ResumeID = next
				}
				expect = shown{}
			}
			m.syncRoles()
			pane := CodexPane{Name: "ag", State: CodexIdle, Path: dir, PaneID: "%1", Created: started, Runtime: k.Runtime}
			var codex, openCode, basic []CodexPane
			key := k.RowKey("ag")
			switch k.ID {
			case programs.IDClaudeCode:
				key = programs.ClaudeKey("ab")
				session := old
				if how == "closed" {
					session = fresh
				}
				sessions = []claudecode.Session{{ID: "ab", SessionID: session, Cwd: dir, Kind: claudecode.KindInteractive}}
			case programs.IDCodex:
				codex = []CodexPane{pane}
			case programs.IDOpenCode:
				openCode = []CodexPane{pane}
			default:
				basic = []CodexPane{pane}
			}
			cache := &tokens.Cache{}
			targets := tokenTargets(home, codexHome(home), sessions, map[string]string{"ab": "ag"}, codex, codexConversations(h.ws, codexHome(home), m.codexRecords(), codex))
			m.agents.Tokens, _ = readFiles(cache, targets)
			m.agents.Models, _ = readModelsAt(&modelCache{}, cache, targets)
			named, held := m.openCodeSessions()
			mergePrograms(readPrograms(cache, programTargets(home, openCode, basic, m.roles.programConversation, &openCodeSeen{named: named, held: held})), m.agents.Tokens, m.agents.Models)
			row := Row{Key: key}
			row.Rank = RankIdle
			m.markTokens(&row)
			if got := (shown{row.ShownModel, row.Context, row.Asked}); got != expect {
				t.Errorf("%s, %s: the row shows %+v, want %+v", k.Name, how, got, expect)
			}
		}
	}
}

func TestACodexBroughtBackWithAReportShowsItsConversationBeforeItReports(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	_, h, _, _ := newState(t)
	began := time.Now().Add(-48 * time.Hour)
	mine := "0199aaaa-0000-7000-8000-000000000001"
	codexThreadFile(t, home, dir, mine, began.Add(time.Minute), 70000, "")
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", PanePID: 10, Created: time.Now()}}
	records := map[string][]codexRecord{"a": {{reportAs: "r1", conv: mine, since: began, pid: 10}}}
	show := func() map[string]tokens.Figure {
		got, _ := readFiles(&tokens.Cache{}, tokenTargets(home, codexHome(home), nil, nil, panes, codexConversations(h.ws, codexHome(home), records, panes)))
		return got
	}
	if got := show(); got["codex:a"].Text() != "70%" {
		t.Errorf("figures %+v", got)
	}
	codexThreadFile(t, home, dir, "0199aaaa-0000-7000-8000-000000000002", began.Add(time.Hour), 10000, "")
	if got := show(); len(got) != 0 {
		t.Errorf("two conversations in the folder since, and no report: %+v", got)
	}
}
