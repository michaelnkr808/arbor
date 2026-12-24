package agentsview

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type manyDesk struct {
	home     string
	sessions []claudecode.Session
	names    map[string]string
	codex    []CodexPane
	own      map[string]string
	openCode []CodexPane
	basic    []CodexPane
	convs    map[string]string
	seen     *openCodeSeen
	files    []string
	said     int
	active   map[string]int64
}

func newManyDesk(t *testing.T, count map[string]int, before int) *manyDesk {
	t.Helper()
	h := &manyDesk{home: t.TempDir(), names: map[string]string{}, own: map[string]string{}, convs: map[string]string{}, seen: &openCodeSeen{named: map[string]string{}}}
	t.Setenv("CODEX_HOME", filepath.Join(h.home, ".codex"))
	work := t.TempDir()
	lastIn := map[string]string{}
	uuid := func(kind, i int) string { return fmt.Sprintf("0199aaaa-000%d-7000-8000-%012d", kind, i) }
	began := time.Now().Add(-time.Hour)
	for _, k := range programs.All() {
		for i := range count[k.ID] {
			name, dir := fmt.Sprintf("%s-%d", k.ID, i), filepath.Join(work, fmt.Sprintf("%s-%d", k.ID, i))
			pane := CodexPane{Name: name, State: CodexIdle, Path: dir, PaneID: fmt.Sprintf("%%%d", 1000*len(h.names)+i), Created: began, Runtime: k.Runtime}
			switch k.ID {
			case programs.IDClaudeCode:
				id := uuid(1, i)
				h.sessions = append(h.sessions, claudecode.Session{ID: name, SessionID: id, Cwd: dir, Kind: claudecode.KindInteractive, State: claudecode.StateIdle})
				h.names[name] = name
				path := filepath.Join(claudeSessionDir(h.home, dir), id+".jsonl")
				putFile(t, path, strings.Repeat(manyClaudeLine("Done.", 1), before))
				h.files = append(h.files, path)
			case programs.IDCodex:
				id := uuid(2, i)
				codexThreadFile(t, h.home, dir, id, began, 1000, "")
				h.codex = append(h.codex, pane)
				h.own[name] = id
				path := codexcli.ThreadFile(codexHome(h.home), id, dir)
				h.files = append(h.files, path)
				h.write(t, path, strings.Repeat(manyCodexLine("Done.", 1), before))
			case programs.IDOpenCode:
				h.openCode = append(h.openCode, pane)
				h.seen.named[name] = fmt.Sprintf("ses_%026d", i)
			case programs.IDAntigravity:
				h.basic = append(h.basic, pane)
				h.convs[name], lastIn[dir] = uuid(3, i), uuid(3, i)
				path := filepath.Join(agycli.Home(h.home), "conversations", h.convs[name]+".db")
				copyInto(t, "../tokens/testdata/antigravity.db", path)
				h.files = append(h.files, path)
			case programs.IDGrok:
				h.basic = append(h.basic, pane)
				h.convs[name] = uuid(4, i)
				path := tokens.GrokUsageFile(h.home, h.convs[name])
				copyInto(t, "../tokens/testdata/grok-usage.json", path)
				h.files = append(h.files, path)
			default:
				h.basic = append(h.basic, pane)
			}
		}
	}
	copyInto(t, "../tokens/testdata/opencode_many.db", tokens.OpenCodeDB(h.home))
	h.files = append(h.files, tokens.OpenCodeDB(h.home))
	agyLast(t, h.home, lastIn)
	return h
}

func manyClaudeLine(text string, n int) string {
	return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":%q}]}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-12-01T10:00:00.000Z","message":{"id":"m%d","role":"assistant","model":"claude-opus-4-8","content":[{"type":"text","text":%q}],"usage":{"input_tokens":%d,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}}`+"\n", strings.Repeat("a line of output ", 200), n, text, 1000*n)
}

func manyCodexLine(text string, n int) string {
	return fmt.Sprintf(`{"timestamp":"2026-12-01T10:00:00.000Z","type":"turn_context","payload":{"model":"gpt-test"}}`+"\n"+
		`{"type":"response_item","payload":{"type":"function_call_output","output":%q}}`+"\n"+
		`{"timestamp":"2026-12-01T10:00:00.000Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":%d},"model_context_window":100000}}}`+"\n"+
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}}`+"\n", strings.Repeat("a line of output ", 200), 1000*n, text)
}

func (h *manyDesk) write(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func (h *manyDesk) say(t *testing.T, text string) int {
	t.Helper()
	h.said++
	at := time.Now().Add(time.Duration(h.said) * time.Second)
	for _, path := range h.files {
		if strings.HasSuffix(path, ".jsonl") {
			line := manyClaudeLine(text, h.said)
			if strings.Contains(path, "rollout-") {
				line = manyCodexLine(text, h.said)
			}
			h.write(t, path, line)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return h.said
}

type manyRead struct {
	figs   map[string]tokens.Figure
	models map[string]string
	wait   map[string]bool
	took   time.Duration
}

func (h *manyDesk) poll(cache *tokens.Cache, models *modelCache) manyRead {
	began := time.Now()
	targets := tokenTargets(h.home, codexHome(h.home), h.sessions, h.names, h.codex, h.own)
	targets = inTurn(cache, withActivity(targets, h.active))
	figs, _ := readFiles(cache, targets)
	readCatchUps(cache, targets)
	named, _ := readModelsAt(models, cache, targets)
	mergePrograms(readPrograms(cache, programTargets(h.home, h.openCode, h.basic, func(s string) string { return h.convs[s] }, h.seen)), figs, named)
	return manyRead{figs, named, waitingRows(targets), time.Since(began)}
}

func TestMeasureReadingManyAgents(t *testing.T) {
	if os.Getenv("ARBOR_MEASURE_TOKENS") == "" {
		t.Skip("set ARBOR_MEASURE_TOKENS to time the reads")
	}
	for _, c := range []struct {
		name  string
		count map[string]int
	}{
		{"40 Claude Code", map[string]int{programs.IDClaudeCode: 40}},
		{"60 Claude Code", map[string]int{programs.IDClaudeCode: 60}},
		{"40 Codex", map[string]int{programs.IDCodex: 40}},
		{"60 Codex", map[string]int{programs.IDCodex: 60}},
		{"40 Antigravity", map[string]int{programs.IDAntigravity: 40}},
		{"60 Antigravity", map[string]int{programs.IDAntigravity: 60}},
		{"40 Grok Build", map[string]int{programs.IDGrok: 40}},
		{"40 OpenCode", map[string]int{programs.IDOpenCode: 40}},
		{"60 OpenCode", map[string]int{programs.IDOpenCode: 60}},
		{"40 of six", map[string]int{programs.IDClaudeCode: 7, programs.IDCodex: 7, programs.IDOpenCode: 7, programs.IDGrok: 7, programs.IDAntigravity: 7, programs.IDMuse: 5}},
		{"60 of six", map[string]int{programs.IDClaudeCode: 10, programs.IDCodex: 10, programs.IDOpenCode: 10, programs.IDGrok: 10, programs.IDAntigravity: 10, programs.IDMuse: 10}},
		{"200 of six", map[string]int{programs.IDClaudeCode: 50, programs.IDCodex: 50, programs.IDOpenCode: 25, programs.IDGrok: 25, programs.IDAntigravity: 25, programs.IDMuse: 25}},
	} {
		h := newManyDesk(t, c.count, 300)
		cache, models := &tokens.Cache{}, &modelCache{}
		var busy, still []time.Duration
		shown := 0
		for range 21 {
			h.say(t, "Done.")
			r := h.poll(cache, models)
			busy, shown = append(busy, r.took), len(r.figs)
		}
		for range 10 {
			h.poll(cache, models)
		}
		for range 21 {
			still = append(still, h.poll(cache, models).took)
		}
		slices.Sort(busy)
		slices.Sort(still)
		t.Logf("%s: every file new %v a poll (worst %v), %d shown; nothing new %v", c.name, busy[10].Round(10*time.Microsecond), busy[20].Round(10*time.Microsecond), shown, still[10].Round(10*time.Microsecond))
	}
}
