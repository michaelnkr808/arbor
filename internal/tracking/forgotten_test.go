package tracking

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func deletedByD(t *testing.T, tm *tree.Manager, name string) *tree.Node {
	t.Helper()
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime, n.Kept, n.ClaudeCwd = "term-conv-"+name, name, tree.RuntimeClaude, true, "/p"
	n.ResumeID, n.AgentModel = "conv-"+name, "opus"
	WriteProcess(n, Written{Pane: Pane{"srv", name, "%1", Proc{900, "S900"}}})
	n.EndedByYou = true
	n.Paused, n.StoppedByRestart, n.Outside, n.Kept = false, false, false, true
	Unadopt(n)
	ClearProcess(n)
	n.ResumeID = ""
	if err := tm.MarkClaudeRemoved(n.ID); err != nil {
		t.Fatal(err)
	}
	return n
}

func savedTree(t *testing.T, tm *tree.Manager) (*tree.Manager, []byte, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, tm.State()); err != nil {
		t.Fatal(err)
	}
	return loadSaved(t, path)
}

func loadSaved(t *testing.T, path string) (*tree.Manager, []byte, string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.NewManagerFromState(st)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, data, path
}

func withRawField(t *testing.T, saved []byte, id, key string, value any) []byte {
	t.Helper()
	var file map[string]any
	if err := json.Unmarshal(saved, &file); err != nil {
		t.Fatal(err)
	}
	node := file["nodes"].(map[string]any)[id].(map[string]any)
	if value == nil {
		delete(node, key)
	} else {
		node[key] = value
	}
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func foundIDs(ds []DeletedRecord) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Node.ID)
	}
	return out
}

func TestARecordDeletedWithDIsFound(t *testing.T) {
	tm := tree.NewManager("Root")
	gone := deletedByD(t, tm, "gone")
	loaded, saved, _ := savedTree(t, tm)
	got := foundIDs(DeletedRecords(loaded.State(), saved, noClaim))
	if len(got) != 1 || got[0] != gone.ID {
		t.Fatalf("found %v, want %s", got, gone.ID)
	}
}

func TestRecordsThatAreNotPlainlyDeletedWithDStay(t *testing.T) {
	cases := map[string]func(tm *tree.Manager, n *tree.Node){
		"simply ended, with its conversation and process": func(_ *tree.Manager, n *tree.Node) {
			n.EndedByYou, n.ResumeID = false, "conv-gone"
			WriteProcess(n, Written{Pane: Pane{"srv", "gone", "%1", Proc{900, "S900"}}})
		},
		"ended by an older build":          func(_ *tree.Manager, n *tree.Node) { n.EndedByYou, n.ClaudeID = false, "b1106c" },
		"folded":                           func(_ *tree.Manager, n *tree.Node) { n.Status = tree.StatusFolded },
		"paused":                           func(_ *tree.Manager, n *tree.Node) { n.Paused = true },
		"stopped by a restart":             func(_ *tree.Manager, n *tree.Node) { n.StoppedByRestart = true },
		"adopted":                          func(_ *tree.Manager, n *tree.Node) { n.Outside = true },
		"not kept":                         func(_ *tree.Manager, n *tree.Node) { n.Kept = false },
		"with a conversation":              func(_ *tree.Manager, n *tree.Node) { n.ResumeID = "conv-gone" },
		"with its tmux session":            func(_ *tree.Manager, n *tree.Node) { n.Process.TmuxSession = "gone" },
		"with its claude process":          func(_ *tree.Manager, n *tree.Node) { n.Process.AgentPID, n.Process.AgentStart = 900, "S900" },
		"with a worktree":                  func(_ *tree.Manager, n *tree.Node) { n.WorktreePath = "/wt/gone" },
		"with a branch":                    func(_ *tree.Manager, n *tree.Node) { n.WorktreeBranch = "arbor/gone" },
		"with a merge asked":               func(_ *tree.Manager, n *tree.Node) { n.MergeAsked = "abc123" },
		"with a merged note":               func(_ *tree.Manager, n *tree.Node) { n.MergedNote = "merged" },
		"with an old worktree name":        func(_ *tree.Manager, n *tree.Node) { n.ClaudeWorktree = "gone-wt" },
		"with a base branch":               func(_ *tree.Manager, n *tree.Node) { n.BaseBranch = "main" },
		"with a fork point":                func(_ *tree.Manager, n *tree.Node) { n.ForkPoint = "abc123" },
		"as an agent branch":               func(_ *tree.Manager, n *tree.Node) { n.BranchKind = tree.BranchAgent },
		"with a merge ask summary":         func(_ *tree.Manager, n *tree.Node) { n.MergeAskSummary = "did the work" },
		"of Codex":                         func(_ *tree.Manager, n *tree.Node) { n.AgentRuntime = tree.RuntimeCodex },
		"of OpenCode":                      func(_ *tree.Manager, n *tree.Node) { n.AgentRuntime = "opencode" },
		"of a program Arbor does not know": func(_ *tree.Manager, n *tree.Node) { n.AgentRuntime = "zzz" },
		"with an agent under it": func(tm *tree.Manager, n *tree.Node) {
			c, err := tm.AddAgentNode(n.ID, "child", tree.NodeAgent, "")
			if err != nil {
				panic(err)
			}
			c.ClaudeID, c.Kept = "term-conv-child", true
		},
		"named as a branch's parent": func(tm *tree.Manager, n *tree.Node) {
			o, err := tm.AddAgentNode(tree.RootID, "branch", tree.NodeAgent, "")
			if err != nil {
				panic(err)
			}
			o.ParentAgentID, o.Kept = n.ID, true
			o.ClaudeID = "term-conv-branch"
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			tm := tree.NewManager("Root")
			n := deletedByD(t, tm, "gone")
			change(tm, n)
			loaded, saved, _ := savedTree(t, tm)
			for _, d := range DeletedRecords(loaded.State(), saved, noClaim) {
				if d.Node.ID == n.ID {
					t.Errorf("the record %s would be removed", n.ID)
				}
			}
		})
	}
}

func TestARecordDeletedWithDWhoseConversationIsBeingRestoredStays(t *testing.T) {
	for name, change := range map[string]func(n *tree.Node){
		"the id Arbor gave it":          func(n *tree.Node) { n.GivenID = "conv-r" },
		"a conversation it left behind": func(n *tree.Node) { n.PrevResumeIDs = []string{"conv-old", "conv-r"} },
	} {
		t.Run(name, func(t *testing.T) {
			tm := tree.NewManager("Root")
			n := deletedByD(t, tm, "gone")
			change(n)
			loaded, saved, _ := savedTree(t, tm)
			if got := DeletedRecords(loaded.State(), saved, func(conv string) bool { return conv == "conv-r" }); len(got) != 0 {
				t.Errorf("found %v while its conversation is being restored", foundIDs(got))
			}
			if got := DeletedRecords(loaded.State(), saved, noClaim); len(got) != 1 {
				t.Errorf("found %v once nothing restores it, want it", foundIDs(got))
			}
		})
	}
}

func TestARecordThisBuildDoesNotFullyUnderstandStays(t *testing.T) {
	cases := map[string]struct {
		key   string
		value any
	}{
		"a field a newer build wrote":     {"left_by_a_newer_arbor", true},
		"a kind of node it never wrote":   {"type", "agent_link_v2"},
		"a state it never wrote":          {"status", "archived"},
		"a program word it never wrote":   {"agent_runtime", "zzz"},
		"a process field of a newer kind": {"proc_unknown", "maybe"},
		"saved as not kept":               {"kept", false},
		"saved under another id":          {"id", "9.9"},
		"saved with a summary":            {"summary", "did the work"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tm := tree.NewManager("Root")
			n := deletedByD(t, tm, "gone")
			loaded, saved, _ := savedTree(t, tm)
			saved = withRawField(t, saved, n.ID, c.key, c.value)
			if got := DeletedRecords(loaded.State(), saved, noClaim); len(got) != 0 {
				t.Errorf("found %v", foundIDs(got))
			}
		})
	}
	t.Run("not in the file", func(t *testing.T) {
		tm := tree.NewManager("Root")
		n := deletedByD(t, tm, "gone")
		loaded, saved, _ := savedTree(t, tm)
		var file map[string]any
		if err := json.Unmarshal(saved, &file); err != nil {
			t.Fatal(err)
		}
		delete(file["nodes"].(map[string]any), n.ID)
		saved, _ = json.Marshal(file)
		if got := DeletedRecords(loaded.State(), saved, noClaim); len(got) != 0 {
			t.Errorf("found %v", foundIDs(got))
		}
	})
	t.Run("a file it can't read", func(t *testing.T) {
		tm := tree.NewManager("Root")
		deletedByD(t, tm, "gone")
		loaded, saved, _ := savedTree(t, tm)
		if got := DeletedRecords(loaded.State(), saved[:len(saved)/2], noClaim); len(got) != 0 {
			t.Errorf("found %v", foundIDs(got))
		}
	})
}

type deletedLineRead struct {
	RemovedAt string          `json:"removed_at"`
	Project   string          `json:"project"`
	Why       string          `json:"why"`
	Record    json.RawMessage `json:"record"`
}

func readDeletedLines(t *testing.T, path string) []deletedLineRead {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []deletedLineRead
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l deletedLineRead
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, l)
	}
	return out
}

func savedNodeBytes(t *testing.T, saved []byte, id string) string {
	t.Helper()
	var file struct {
		Nodes map[string]json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(saved, &file); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, file.Nodes[id]); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTheCopyHoldsTheSavedBytesAndTheReasonBeforeTheRecordGoes(t *testing.T) {
	tm := tree.NewManager("Root")
	a := deletedByD(t, tm, "gone")
	b := deletedByD(t, tm, "also-gone")
	loaded, saved, _ := savedTree(t, tm)
	saved = withRawField(t, saved, a.ID, "agent_runtime", nil)
	home := t.TempDir()
	file := filepath.Join(home, RemovedRecordsFile)
	var logged []string
	n, err := DropDeleted(loaded, saved, "proj", home, noClaim, func(text string) error {
		lines := readDeletedLines(t, file)
		if len(lines) != 2 || loaded.Get(a.ID) == nil || loaded.Get(b.ID) == nil {
			t.Errorf("at the log: %d lines kept, records still there %v %v; want both copied first", len(lines), loaded.Get(a.ID) != nil, loaded.Get(b.ID) != nil)
		}
		logged = append(logged, text)
		return nil
	})
	if err != nil || n != 2 {
		t.Fatalf("removed %d, %v; want 2", n, err)
	}
	if loaded.Get(a.ID) != nil || loaded.Get(b.ID) != nil {
		t.Error("a deleted record is still in the tree")
	}
	if len(logged) != 1 || !strings.Contains(logged[0], `"gone" (record `+a.ID+")") || !strings.Contains(logged[0], `"also-gone" (record `+b.ID+")") || !strings.Contains(logged[0], RemovedRecordsFile) {
		t.Errorf("log %q, want one line naming both and the file", logged)
	}
	lines := readDeletedLines(t, file)
	want := map[string]bool{savedNodeBytes(t, saved, a.ID): true, savedNodeBytes(t, saved, b.ID): true}
	for _, l := range lines {
		if l.Project != "proj" || l.Why != DeletedWhy || l.RemovedAt == "" || !want[string(l.Record)] {
			t.Errorf("line %+v (record %s) is not one of the saved records with its reason", l, l.Record)
		}
		delete(want, string(l.Record))
	}
	if len(want) != 0 {
		t.Errorf("records not kept: %v", want)
	}
	if strings.Contains(savedNodeBytes(t, saved, a.ID), "agent_runtime") {
		t.Fatal("the test meant the first record's bytes to lack its program word")
	}
}

func TestNothingIsRemovedWhenTheCopyOrTheLogCantBeWritten(t *testing.T) {
	tm := tree.NewManager("Root")
	gone := deletedByD(t, tm, "gone")
	loaded, saved, _ := savedTree(t, tm)
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	if n, err := DropDeleted(loaded, saved, "proj", missing, noClaim, func(string) error { t.Error("logged without a copy"); return nil }); err == nil || n != 0 || loaded.Get(gone.ID) == nil {
		t.Errorf("without a copy: removed %d, %v, record there %v", n, err, loaded.Get(gone.ID) != nil)
	}
	home := t.TempDir()
	if n, err := DropDeleted(loaded, saved, "proj", home, noClaim, func(string) error { return errors.New("disk full") }); err == nil || n != 0 || loaded.Get(gone.ID) == nil {
		t.Errorf("without a log line: removed %d, %v, record there %v", n, err, loaded.Get(gone.ID) != nil)
	}
	if lines := readDeletedLines(t, filepath.Join(home, RemovedRecordsFile)); len(lines) != 1 {
		t.Errorf("%d copies, want the one written before the log failed", len(lines))
	}
}

func TestTwoWindowsWithTheSameRecordKeepOneCopy(t *testing.T) {
	tm := tree.NewManager("Root")
	gone := deletedByD(t, tm, "gone")
	first, saved, path := savedTree(t, tm)
	second, _, _ := loadSaved(t, path)
	home := t.TempDir()
	ok := func(string) error { return nil }
	if n, err := DropDeleted(first, saved, "proj", home, noClaim, ok); err != nil || n != 1 {
		t.Fatalf("first window removed %d, %v", n, err)
	}
	if n, err := DropDeleted(second, saved, "proj", home, noClaim, ok); err != nil || n != 1 || second.Get(gone.ID) != nil {
		t.Fatalf("second window removed %d, %v", n, err)
	}
	if lines := readDeletedLines(t, filepath.Join(home, RemovedRecordsFile)); len(lines) != 1 {
		t.Errorf("%d copies of one record, want 1", len(lines))
	}
	if n, err := DropDeleted(first, saved, "proj", home, noClaim, ok); err != nil || n != 0 {
		t.Errorf("a second run removed %d, %v", n, err)
	}
}

const killEnv = "ARBOR_TEST_FORGOTTEN_KILL"

func TestAKillBetweenTheCopyAndTheSaveNeverLosesARecord(t *testing.T) {
	if dir := os.Getenv(killEnv); dir != "" {
		killedDuringDrop(dir, os.Getenv(killEnv+"_AT"))
		return
	}
	for _, at := range []string{"log", "before save", "after save"} {
		t.Run(at, func(t *testing.T) {
			tm := tree.NewManager("Root")
			gone := deletedByD(t, tm, "gone")
			dir := t.TempDir()
			path := filepath.Join(dir, "session.json")
			if err := tree.Save(path, tm.State()); err != nil {
				t.Fatal(err)
			}
			_, saved, _ := loadSaved(t, path)
			want := savedNodeBytes(t, saved, gone.ID)
			cmd := exec.Command(os.Args[0], "-test.run=^TestAKillBetweenTheCopyAndTheSaveNeverLosesARecord$")
			cmd.Env = append(os.Environ(), killEnv+"="+dir, killEnv+"_AT="+at)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 7 {
				t.Fatalf("the child was not killed where it should be: %v\n%s", err, out)
			}
			after, _, _ := loadSaved(t, path)
			copied := false
			for _, l := range readDeletedLines(t, filepath.Join(dir, RemovedRecordsFile)) {
				copied = copied || string(l.Record) == want
			}
			if !copied {
				t.Errorf("killed at %q: no copy of the record", at)
			}
			if (after.Get(gone.ID) == nil) != (at == "after save") {
				t.Errorf("killed at %q: record in the session file %v", at, after.Get(gone.ID) != nil)
			}
		})
	}
}

func killedDuringDrop(dir, at string) {
	path := filepath.Join(dir, "session.json")
	saved, err := os.ReadFile(path)
	if err != nil {
		os.Exit(2)
	}
	st, err := tree.Load(path)
	if err != nil {
		os.Exit(2)
	}
	tm, err := tree.NewManagerFromState(st)
	if err != nil {
		os.Exit(2)
	}
	n, err := DropDeleted(tm, saved, "proj", dir, noClaim, func(string) error {
		if at == "log" {
			os.Exit(7)
		}
		return nil
	})
	if err != nil || n != 1 {
		os.Exit(3)
	}
	if at == "before save" {
		os.Exit(7)
	}
	if tree.Save(path, tm.State()) != nil {
		os.Exit(4)
	}
	os.Exit(7)
}

func TestTheLogLineForOneRecordSaysOneRecord(t *testing.T) {
	tm := tree.NewManager("Root")
	gone := deletedByD(t, tm, "gone")
	loaded, saved, _ := savedTree(t, tm)
	var logged []string
	if n, err := DropDeleted(loaded, saved, "proj", t.TempDir(), noClaim, func(text string) error { logged = append(logged, text); return nil }); err != nil || n != 1 {
		t.Fatalf("removed %d, %v; want 1", n, err)
	}
	want := "Removed the saved record of 1 agent deleted with d: \"gone\" (record " + gone.ID + "); a copy is in " + RemovedRecordsFile
	if len(logged) != 1 || logged[0] != want {
		t.Errorf("log %q, want %q", logged, want)
	}
}
