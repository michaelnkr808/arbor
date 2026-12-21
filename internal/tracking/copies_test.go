package tracking

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func ghostCopy(t *testing.T, tm *tree.Manager, at int64) *tree.Node {
	t.Helper()
	n, err := tm.AddAgentNode(tree.RootID, "cwrap", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime, n.Kept = "term-conv-w", "cwrap", tree.RuntimeClaude, true
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-w", "/p", true
	WriteProcess(n, Written{Pane: Pane{"srv", "cwrap", "%1", Proc{900, "S900"}}})
	n.Process.ProcAt = at
	return n
}

func ghostTree(t *testing.T, ats ...int64) (*tree.Manager, []*tree.Node) {
	t.Helper()
	tm := tree.NewManager("Root")
	var ns []*tree.Node
	for _, at := range ats {
		ns = append(ns, ghostCopy(t, tm, at))
	}
	return tm, ns
}

func noClaim(string) bool { return false }

func ids(cs []StartCopy) (removed []string, kept map[string]bool) {
	kept = map[string]bool{}
	for _, c := range cs {
		removed = append(removed, c.Node.ID)
		kept[c.Kept.ID] = true
	}
	return removed, kept
}

func TestTheCopiesOfOneWrappedStartAreFoundAndTheNewestKept(t *testing.T) {
	tm, ns := ghostTree(t, 100, 300, 200)
	removed, kept := ids(StartCopies(tm.State(), noClaim))
	if len(removed) != 2 || len(kept) != 1 || !kept[ns[1].ID] {
		t.Fatalf("removed %v kept %v, want the two older copies removed and %s kept", removed, kept, ns[1].ID)
	}
	for _, id := range removed {
		if id == ns[1].ID {
			t.Errorf("the newest copy %s is removed", id)
		}
	}
}

func TestCopiesAsTheBugWroteThemWithNoStartTimesAreFound(t *testing.T) {
	tm, ns := ghostTree(t, 100, 300, 200)
	for _, n := range ns {
		n.Process.PaneStart, n.Process.AgentStart, n.Process.ClaudeStart, n.Process.ProcUnknown = "", "", "", true
	}
	removed, kept := ids(StartCopies(tm.State(), noClaim))
	if len(removed) != 2 || len(kept) != 1 || !kept[ns[1].ID] {
		t.Fatalf("removed %v kept %v, want the two older copies removed and %s kept", removed, kept, ns[1].ID)
	}
}

func TestCopiesWrittenAtTheSameMomentKeepTheFirstMade(t *testing.T) {
	tm, ns := ghostTree(t, 100, 100, 100)
	_, kept := ids(StartCopies(tm.State(), noClaim))
	if len(kept) != 1 || !kept[ns[0].ID] {
		t.Fatalf("kept %v, want the first made, %s", kept, ns[0].ID)
	}
}

func TestRecordsThatDifferAreNotCopies(t *testing.T) {
	cases := []struct {
		name   string
		change func(n *tree.Node)
	}{
		{"another conversation", func(n *tree.Node) { n.ResumeID = "conv-other" }},
		{"another worktree", func(n *tree.Node) { n.WorktreePath = "/p/.arbor/wt" }},
		{"another branch", func(n *tree.Node) { n.WorktreeBranch = "arbor/cwrap" }},
		{"a title the person set", func(n *tree.Node) { n.Title = "my title" }},
		{"another tmux session", func(n *tree.Node) { n.Process.TmuxSession = "cwrap-2" }},
		{"another pane", func(n *tree.Node) { n.Process.TmuxPane = "%2" }},
		{"another tmux server", func(n *tree.Node) { n.Process.ProcServer = "srv2" }},
		{"another model", func(n *tree.Node) { n.AgentModel = "opus" }},
		{"other flags", func(n *tree.Node) { n.AgentFlags = "--verbose" }},
		{"another asked name", func(n *tree.Node) { n.AskedName = "wrap" }},
		{"earlier conversations", func(n *tree.Node) { n.PrevResumeIDs = []string{"conv-0"} }},
		{"another runtime", func(n *tree.Node) { n.AgentRuntime = tree.RuntimeCodex }},
		{"paused", func(n *tree.Node) { n.Paused = true }},
		{"live", func(n *tree.Node) { n.StoppedByRestart = false }},
		{"no start times", func(n *tree.Node) { n.Process.PaneStart, n.Process.AgentStart, n.Process.ClaudeStart = "", "", "" }},
		{"identity unknown", func(n *tree.Node) { n.Process.ProcUnknown = true }},
		{"a claude start that is not the pane's", func(n *tree.Node) { n.Process.AgentStart = "S901" }},
	}
	for _, c := range cases {
		tm, ns := ghostTree(t, 100, 200)
		c.change(ns[0])
		if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
			t.Errorf("%s: %d copies found, want none", c.name, len(got))
		}
	}
}

func TestRecordsInAStateNoCopyIsInStayEvenWhenAllAlike(t *testing.T) {
	cases := []struct {
		name   string
		change func(n *tree.Node)
	}{
		{"paused", func(n *tree.Node) { n.Paused = true }},
		{"live", func(n *tree.Node) { n.StoppedByRestart = false }},
		{"ended by you", func(n *tree.Node) { n.EndedByYou = true }},
		{"ended", func(n *tree.Node) { n.Status = tree.StatusKilled }},
		{"folded", func(n *tree.Node) { n.Status = tree.StatusFolded }},
		{"outside", func(n *tree.Node) { n.Outside = true }},
		{"a Codex agent", func(n *tree.Node) { n.AgentRuntime = tree.RuntimeCodex }},
		{"not an agent", func(n *tree.Node) { n.Type = tree.NodeCrewWorker }},
		{"a process a start is replacing", func(n *tree.Node) { n.Process.ReplacedPID, n.Process.ReplacedStart = 700, "S700" }},
	}
	for _, c := range cases {
		tm, ns := ghostTree(t, 100, 200)
		for _, n := range ns {
			c.change(n)
		}
		if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
			t.Errorf("%s: %d copies found, want none", c.name, len(got))
		}
	}
}

func TestRecordsWithAnAgentUnderThemStayEvenWhenAllAlike(t *testing.T) {
	tm, ns := ghostTree(t, 100, 200)
	st := tm.State()
	st.Nodes["1.9"] = &tree.Node{ID: "1.9", ParentID: ns[0].ID, Type: tree.NodeAgent, ClaudeID: "term-kid", ChildrenIDs: []string{}}
	for _, n := range ns {
		n.ChildrenIDs = []string{"1.9"}
	}
	if got := StartCopies(st, noClaim); len(got) != 0 {
		t.Errorf("%d copies found, want none", len(got))
	}
}

func TestRecordsNotShapedLikeTheBugsAreNotCopies(t *testing.T) {
	cases := []struct {
		name   string
		change func(n *tree.Node)
	}{
		{"a learned claude", func(n *tree.Node) { Learn(n, Proc{901, "S901"}, "srv") }},
		{"a claude pid that is not the pane's", func(n *tree.Node) { n.Process.AgentPID = 901 }},
		{"no tmux session", func(n *tree.Node) { n.Process.TmuxSession = "" }},
		{"the pane's process is pid 1", func(n *tree.Node) { n.Process.TmuxPID, n.Process.AgentPID = 1, 1 }},
		{"no tmux server", func(n *tree.Node) { n.Process.ProcServer = "" }},
		{"no pane", func(n *tree.Node) { n.Process.TmuxPane = "" }},
		{"no write time", func(n *tree.Node) { n.Process.ProcAt = 0 }},
		{"no conversation", func(n *tree.Node) { n.ResumeID = "" }},
		{"no list id", func(n *tree.Node) { n.ClaudeID = "" }},
		{"a legacy record", func(n *tree.Node) { n.Process.AgentPID, n.Process.AgentStart, n.Process.PaneStart = 0, "", "" }},
	}
	for _, c := range cases {
		tm, ns := ghostTree(t, 100, 200)
		for _, n := range ns {
			c.change(n)
		}
		if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
			t.Errorf("%s: %d copies found, want none", c.name, len(got))
		}
	}
}

func TestCopiesAnotherWindowRestoresOrThatOthersPointAtStay(t *testing.T) {
	tm, _ := ghostTree(t, 100, 200)
	if got := StartCopies(tm.State(), func(conv string) bool { return conv == "conv-w" }); len(got) != 0 {
		t.Errorf("a conversation another window is starting: %d copies found, want none", len(got))
	}
	tm, ns := ghostTree(t, 100, 200)
	child, err := tm.AddAgentNode(ns[0].ID, "kid", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	child.ClaudeID = "term-kid"
	if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
		t.Errorf("a copy with an agent under it: %d copies found, want none", len(got))
	}
	tm, ns = ghostTree(t, 100, 200)
	branch, err := tm.AddAgentNode(tree.RootID, "b", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	branch.ParentAgentID = ns[1].ID
	if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
		t.Errorf("a copy a branch names as its parent: %d copies found, want none", len(got))
	}
}

func TestOneRecordAloneIsNoCopy(t *testing.T) {
	tm, _ := ghostTree(t, 100)
	if got := StartCopies(tm.State(), noClaim); len(got) != 0 {
		t.Errorf("%d copies found, want none", len(got))
	}
}

func TestDroppingCopiesKeepsThemAndLogsThemFirstAndASecondRunFindsNothing(t *testing.T) {
	tm, ns := ghostTree(t, 100, 200, 300)
	plain, err := tm.AddAgentNode(tree.RootID, "cplain", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	plain.ClaudeID, plain.AgentRuntime, plain.Kept, plain.ResumeID, plain.StoppedByRestart = "term-conv-p", tree.RuntimeClaude, true, "conv-p", true
	WriteProcess(plain, Written{Pane: Pane{"srv", "cplain", "%2", Proc{800, "S800"}}})
	plain.Process.ProcAt = 100
	home := t.TempDir()
	var lines []string
	logged := func(text string) error { lines = append(lines, text); return nil }
	n, err := DropStartCopies(tm, "proj", home, noClaim, logged)
	if err != nil || n != 2 {
		t.Fatalf("removed %d, %v; want 2", n, err)
	}
	if tm.Get(ns[2].ID) == nil || tm.Get(plain.ID) == nil || tm.Get(ns[0].ID) != nil || tm.Get(ns[1].ID) != nil {
		t.Errorf("after the drop: newest %v plain %v older %v %v, want only the older copies gone", tm.Get(ns[2].ID) != nil, tm.Get(plain.ID) != nil, tm.Get(ns[0].ID) != nil, tm.Get(ns[1].ID) != nil)
	}
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "Removed record "+ns[0].ID+",") || !strings.HasPrefix(lines[1], "Removed record "+ns[1].ID+",") {
		t.Fatalf("log lines %q, want one per removed record, each naming it", lines)
	}
	for _, l := range lines {
		if !strings.Contains(l, `"cwrap"`) || !strings.Contains(l, "conv-w") || !strings.Contains(l, RemovedRecordsFile) || !strings.Contains(l, "record "+ns[2].ID+" stays") {
			t.Errorf("log line %q does not name the agent, its conversation, the kept record and the file", l)
		}
	}
	saved := readRemoved(t, filepath.Join(home, RemovedRecordsFile))
	if len(saved) != 2 {
		t.Fatalf("%d records kept in the file, want 2", len(saved))
	}
	for _, r := range saved {
		if r.Project != "proj" || r.Kept != ns[2].ID || r.Record == nil || r.Record.ResumeID != "conv-w" || r.Record.Process.AgentPID != 900 || r.Record.Process.ProcAt == 0 {
			t.Errorf("kept line %+v does not hold the whole record", r)
		}
	}
	n, err = DropStartCopies(tm, "proj", home, noClaim, logged)
	if err != nil || n != 0 || len(lines) != 2 || len(readRemoved(t, filepath.Join(home, RemovedRecordsFile))) != 2 {
		t.Errorf("a second run removed %d (%v), logged %d lines; want nothing", n, err, len(lines))
	}
}

func TestACopyAlreadyKeptIsNotKeptTwice(t *testing.T) {
	home := t.TempDir()
	logged := 0
	count := func(string) error { logged++; return nil }
	first, _ := ghostTree(t, 100, 200, 300)
	if n, err := DropStartCopies(first, "proj", home, noClaim, count); err != nil || n != 2 {
		t.Fatalf("removed %d, %v; want 2", n, err)
	}
	unsaved, _ := ghostTree(t, 100, 200, 300)
	if n, err := DropStartCopies(unsaved, "proj", home, noClaim, count); err != nil || n != 2 {
		t.Fatalf("the same copies again (their removal was never saved): removed %d, %v; want 2", n, err)
	}
	if got := readRemoved(t, filepath.Join(home, RemovedRecordsFile)); len(got) != 2 {
		t.Errorf("%d records kept, want each copy once", len(got))
	}
	if logged != 4 {
		t.Errorf("%d log lines, want one per removal", logged)
	}
	other, _ := ghostTree(t, 100, 200, 300)
	if n, err := DropStartCopies(other, "proj2", home, noClaim, count); err != nil || n != 2 || len(readRemoved(t, filepath.Join(home, RemovedRecordsFile))) != 4 {
		t.Errorf("the same records in another project: removed %d, %v; want them kept too", n, err)
	}
}

func TestAHalfWrittenLastLineDoesNotSwallowTheNextRecord(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, RemovedRecordsFile)
	torn := `{"removed_at":"2026-12-01T00:00:00Z","project":"old","kept":"1.1","record":{"id":"1.1","par`
	if err := os.WriteFile(path, []byte(torn), 0o600); err != nil {
		t.Fatal(err)
	}
	tm, _ := ghostTree(t, 100, 200, 300)
	if n, err := DropStartCopies(tm, "proj", home, noClaim, func(string) error { return nil }); err != nil || n != 2 {
		t.Fatalf("removed %d, %v; want 2", n, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 3 || lines[0] != torn {
		t.Fatalf("file lines %q, want the torn line alone and then two whole ones", lines)
	}
	for _, l := range lines[1:] {
		var r removedRecord
		if err := json.Unmarshal([]byte(l), &r); err != nil || r.Record == nil || r.Project != "proj" {
			t.Errorf("line %q can't be read back: %v", l, err)
		}
	}
}

func TestNothingIsRemovedWhenTheCopiesCantBeKeptOrLogged(t *testing.T) {
	tm, _ := ghostTree(t, 100, 200)
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	if n, err := DropStartCopies(tm, "proj", missing, noClaim, func(string) error { return nil }); err == nil || n != 0 || len(tm.State().Nodes) != 3 {
		t.Errorf("an unwritable file: removed %d, %v, %d nodes left; want nothing removed and an error", n, err, len(tm.State().Nodes))
	}
	if n, err := DropStartCopies(tm, "proj", t.TempDir(), noClaim, func(string) error { return errors.New("disk full") }); err == nil || n != 0 || len(tm.State().Nodes) != 3 {
		t.Errorf("a log that fails: removed %d, %v, %d nodes left; want nothing removed and an error", n, err, len(tm.State().Nodes))
	}
}

func readRemoved(t *testing.T, path string) []removedRecord {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []removedRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r removedRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, r)
	}
	return out
}
