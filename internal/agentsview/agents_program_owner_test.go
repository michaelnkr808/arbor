package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestOpenCodeOutsideArborKeepsTheFolderDark(t *testing.T) {
	start := time.UnixMilli(1800000000000)
	panes := []CodexPane{
		{Name: "mine", Path: "/work/a", Created: start, Runtime: "opencode", PaneID: "%1"},
		{Name: "shared", Path: "/work/b", Created: start, Runtime: "opencode", PaneID: "%2"},
		{Name: "shell", Path: "/work/c", Created: start, Runtime: "opencode", PaneID: "%3"},
		{Name: "unknown", Path: "/work/e", Created: start, Runtime: "opencode", PaneID: "%9"},
	}
	seen := &openCodeSeen{
		panes:   map[string]int{"%1": 100, "%2": 200, "%3": 300},
		parents: map[int]int{100: 50, 101: 100, 200: 50, 201: 200, 250: 40, 251: 250, 300: 50, 301: 300, 302: 301, 400: 40},
		procs: []runningProc{
			{PID: 100, PPID: 50, Cwd: "/work/a"},
			{PID: 101, PPID: 100, Cwd: "/work/a"},
			{PID: 201, PPID: 200, Cwd: "/work/b"},
			{PID: 251, PPID: 250, Cwd: "/work/b"},
			{PID: 302, PPID: 301, Cwd: "/work/c"},
			{PID: 400, PPID: 40, Cwd: "/work/e"},
		},
	}
	got := programTargets(t.TempDir(), panes, nil, nil, seen)
	keys := map[string]bool{}
	for _, g := range got {
		keys[g.Key] = true
	}
	oc := programs.ByID(programs.IDOpenCode)
	if len(got) != 2 || !keys[oc.RowKey("mine")] || !keys[oc.RowKey("shell")] {
		t.Errorf("targets %+v, want only the folders no outside OpenCode works in", got)
	}
	if got := programTargets(t.TempDir(), panes, nil, nil, nil); len(got) != 0 {
		t.Errorf("without the process list: %+v", got)
	}
}

func TestParseOpenCodeLsof(t *testing.T) {
	out := "p10\nR1\ncopencode\nfcwd\n/work/a\np11\nR10\ncopencode\nfcwd\nn/work/a\np12\nR1\ncopencode-x\nfcwd\nn/work/b\n"
	got := parseOpenCodeLsof([]byte(out))
	if len(got) != 2 || got[1].PID != 11 || got[1].PPID != 10 || got[1].Cwd != "/work/a" {
		t.Errorf("parsed %+v", got)
	}
}

func TestAntigravityFigureOnlyWhileItsConversationIsTheFolders(t *testing.T) {
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/antigravity.db", filepath.Join(agycli.Home(home), "conversations", agyConvID+".db"))
	other := "9f8e7d6c-5b4a-4c3d-8e2f-1a0b9c8d7e6f"
	if err := os.WriteFile(filepath.Join(agycli.Home(home), "conversations", other+".db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	basic := []CodexPane{{Name: "ag", Path: "/work/d", Runtime: "agy"}}
	learned := func(string) string { return agyConvID }
	agyLast(t, home, map[string]string{"/work/d": agyConvID})
	cache := &tokens.Cache{}
	key := programs.ByID(programs.IDAntigravity).RowKey("ag")
	if figs := readPrograms(cache, programTargets(home, nil, basic, learned, nil)); figs[key].Text() != "12%" {
		t.Fatalf("while the folder's conversation is the learned one: %+v", figs)
	}
	agyLast(t, home, map[string]string{"/work/d": other})
	if figs := readPrograms(cache, programTargets(home, nil, basic, learned, nil)); len(figs) != 0 {
		t.Errorf("a newer conversation in the pane still shows the old figure: %+v", figs)
	}
	agyLast(t, home, map[string]string{})
	if figs := readPrograms(cache, programTargets(home, nil, basic, learned, nil)); len(figs) != 0 {
		t.Errorf("no conversation named for the folder, yet %+v", figs)
	}
}

func TestOneOpenCodeReadServesEveryRow(t *testing.T) {
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/opencode.db", tokens.OpenCodeDB(home))
	start := time.UnixMilli(1800000000000)
	targets := programTargets(home, []CodexPane{
		{Name: "a", Path: "/work/a", Created: start, Runtime: "opencode"},
		{Name: "b", Path: "/work/b", Created: start, Runtime: "opencode"},
	}, nil, nil, &openCodeSeen{})
	cache := &tokens.Cache{}
	figs := readPrograms(cache, targets)
	oc := programs.ByID(programs.IDOpenCode)
	if figs[oc.RowKey("a")].Text() != "12k" || figs[oc.RowKey("b")].Tokens != 880 {
		t.Fatalf("figures %+v", figs)
	}
	before, _ := os.Stat(tokens.OpenCodeDB(home))
	if err := os.WriteFile(tokens.OpenCodeDB(home), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tokens.OpenCodeDB(home), before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if figs := readPrograms(cache, targets); len(figs) != 0 {
		t.Errorf("a changed file kept its old figures: %+v", figs)
	}
}
