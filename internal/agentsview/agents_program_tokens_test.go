package agentsview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const agyConvID = "0b7d1c2e-4f5a-4b6c-8d9e-1a2b3c4d5e6f"

func copyInto(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func agyLast(t *testing.T, home string, byFolder map[string]string) {
	t.Helper()
	data, err := json.Marshal(byFolder)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(agycli.Home(home), "cache", "last_conversations.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestProgramTargetsOnlyWhatCanBeTied(t *testing.T) {
	start := time.UnixMilli(1800000000000)
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/antigravity.db", filepath.Join(agycli.Home(home), "conversations", agyConvID+".db"))
	agyLast(t, home, map[string]string{"/work/d": agyConvID, "/work/g": agyConvID})
	openCode := []CodexPane{
		{Name: "solo", Path: "/work/a", Created: start, Runtime: "opencode"},
		{Name: "twin1", Path: "/work/b", Created: start, Runtime: "opencode"},
		{Name: "twin2", Path: "/work/b/", Created: start, Runtime: "opencode"},
		{Name: "nofolder", Created: start, Runtime: "opencode"},
		{Name: "nostart", Path: "/work/c", Runtime: "opencode"},
	}
	basic := []CodexPane{
		{Name: "ag", Path: "/work/d", Runtime: "agy"},
		{Name: "ag-unknown", Path: "/work/e", Runtime: "agy"},
		{Name: "ag-bad", Path: "/work/f", Runtime: "agy"},
		{Name: "gr", Path: "/work/g", Runtime: "grok"},
	}
	convs := map[string]string{"ag": agyConvID, "ag-bad": "../x", "gr": agyConvID}
	got := programTargets(home, openCode, basic, func(s string) string { return convs[s] }, &openCodeSeen{})
	if len(got) != 3 {
		t.Fatalf("targets = %+v", got)
	}
	oc, ag, gr := got[0], got[1], got[2]
	if gr.Key != programs.ByID(programs.IDGrok).RowKey("gr") || !gr.Grok || gr.DB != tokens.GrokUsageFile(home, agyConvID) {
		t.Errorf("Grok Build target = %+v", gr)
	}
	if oc.Key != programs.ByID(programs.IDOpenCode).RowKey("solo") || !oc.OpenCode || oc.Dir != "/work/a" || !oc.Since.Equal(start) || oc.DB != tokens.OpenCodeDB(home) {
		t.Errorf("OpenCode target = %+v", oc)
	}
	if ag.Key != programs.ByID(programs.IDAntigravity).RowKey("ag") || ag.OpenCode || ag.DB != filepath.Join(agycli.Home(home), "conversations", agyConvID+".db") {
		t.Errorf("Antigravity target = %+v", ag)
	}
	if got := programTargets(home, nil, basic, nil, nil); len(got) != 0 {
		t.Errorf("no conversations known, yet %+v", got)
	}
}

func TestReadProgramsFromTheirOwnFiles(t *testing.T) {
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/opencode.db", tokens.OpenCodeDB(home))
	copyInto(t, "../tokens/testdata/antigravity.db", filepath.Join(agycli.Home(home), "conversations", agyConvID+".db"))
	agyLast(t, home, map[string]string{"/work/d": agyConvID})
	start := time.UnixMilli(1800000000000)
	targets := programTargets(home,
		[]CodexPane{{Name: "oc", Path: "/work/a", Created: start, Runtime: "opencode"}, {Name: "late", Path: "/work/z", Created: start, Runtime: "opencode"}},
		[]CodexPane{{Name: "ag", Path: "/work/d", Runtime: "agy"}},
		func(s string) string {
			if s == "ag" {
				return agyConvID
			}
			return ""
		}, &openCodeSeen{})
	cache := &tokens.Cache{}
	figs := readPrograms(cache, targets)
	ocKey, agKey := programs.ByID(programs.IDOpenCode).RowKey("oc"), programs.ByID(programs.IDAntigravity).RowKey("ag")
	if len(figs) != 2 || figs[ocKey].Text() != "12k" || figs[agKey].Text() != "12%" {
		t.Fatalf("figures = %+v", figs)
	}
	into, models := map[string]tokens.Figure{"claude:x": {Tokens: 5}}, map[string]string{}
	mergePrograms(figs, into, models)
	if len(into) != 3 || models[ocKey] != "opencode/big-pickle" || models[agKey] != "Test Model (High)" {
		t.Errorf("merged %v %v", into, models)
	}
	if err := os.Remove(tokens.OpenCodeDB(home)); err != nil {
		t.Fatal(err)
	}
	if figs := readPrograms(cache, targets); len(figs) != 1 {
		t.Errorf("a database that is gone still gave %+v", figs)
	}
}

func TestProgramRowsShowTheirFigure(t *testing.T) {
	m, _, _, _ := newState(t)
	oc := programs.ByID(programs.IDOpenCode)
	ag := programs.ByID(programs.IDAntigravity)
	m.agents.Tokens = map[string]tokens.Figure{
		oc.RowKey("oc"): {Tokens: 12360, Spent: tokens.Spent{In: 9100, Out: 410}},
		ag.RowKey("ag"): {Tokens: 64000, Window: 512000, Spent: tokens.Spent{In: 14000, Out: 400}},
	}
	m.agents.Models = map[string]string{oc.RowKey("oc"): "opencode/big-pickle", ag.RowKey("ag"): "Test Model (High)"}
	r := m.openCodeRow(CodexPane{Name: "oc", Path: "/work/a", Runtime: "opencode"})
	if r.Context != "12k" || r.ShownModel != "opencode/big-pickle" || r.Cold || r.Asked {
		t.Errorf("OpenCode row: context %q model %q", r.Context, r.ShownModel)
	}
	r = m.basicRow(CodexPane{Name: "ag", Path: "/work/d", Runtime: "agy", Model: "Shown On Screen"})
	if r.Context != "12%" || r.ShownModel != "Test Model (High)" {
		t.Errorf("Antigravity row: context %q model %q", r.Context, r.ShownModel)
	}
	if m.UsageOf(oc.RowKey("oc")) != "9k in · 410 out" || m.UsageOf("opencode:none") != "" {
		t.Errorf("usage %q", m.UsageOf(oc.RowKey("oc")))
	}
	r = m.basicRow(CodexPane{Name: "gr", Path: "/work/g", Runtime: "grok"})
	if r.Context != "" {
		t.Errorf("a Grok row shows %q", r.Context)
	}
}

func TestAgyConversationOfARecord(t *testing.T) {
	b := &roleBook{records: map[string]sessionRecord{
		askedKey("p1", "ag"):    {node: "n1", runtime: "agy", convs: []string{agyConvID, ""}},
		askedKey("p1", "two"):   {node: "n2", runtime: "agy", two: true, convs: []string{agyConvID, ""}},
		askedKey("p1", "cl"):    {node: "n3", runtime: "claude", convs: []string{agyConvID, ""}},
		askedKey("p1", "fresh"): {node: "n4", runtime: "agy", convs: []string{"", ""}},
		askedKey("p1", "both"):  {node: "n5", runtime: "agy", convs: []string{agyConvID, ""}},
		askedKey("p2", "both"):  {node: "n6", runtime: "agy", convs: []string{"9f8e7d6c-5b4a-4c3d-8e2f-1a0b9c8d7e6f", ""}},
		askedKey("p1", "same"):  {node: "n7", runtime: "agy", convs: []string{agyConvID, ""}},
		askedKey("p2", "same"):  {node: "n8", runtime: "agy", convs: []string{agyConvID, ""}},
	}}
	for session, want := range map[string]string{"ag": agyConvID, "two": "", "cl": "", "fresh": "", "both": "", "same": agyConvID, "none": ""} {
		if got := b.agyConversation(session); got != want {
			t.Errorf("%s: %q, want %q", session, got, want)
		}
	}
}
