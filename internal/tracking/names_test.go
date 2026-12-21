package tracking

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The --name the owner gave a hand-started agent (claude --name hd), kept
// once Arbor takes it over.
func TestOwnerName(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--model", "haiku", "--name", "hd"}, "hd"},
		{[]string{"-n", "hd152"}, "hd152"},
		{[]string{"--name=hd"}, "hd"},
		{[]string{"--name", "a", "--name", "b"}, "b"}, // the last one counts, as for claude
		{[]string{"--name", "two words"}, ""},         // no plain word: Arbor can't pass it on
		{[]string{"--name", "-x"}, ""},
		{[]string{"--name"}, ""},
		{nil, ""},
	} {
		if got := OwnerName(c.args); got != c.want {
			t.Errorf("OwnerName(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

// The name table (case "name kept by a restart row" in agent-tracking.md): a record that may come back keeps
// its tmux name, in any project; a new agent takes none of them, a start
// again only its own.
func TestTheNameTable(t *testing.T) {
	rec := func(id, name string, change func(*tree.Node)) *tree.Node {
		n := &tree.Node{ID: id, Type: tree.NodeAgent, Status: tree.StatusIdle, Process: tree.Process{TmuxSession: name}}
		if change != nil {
			change(n)
		}
		return n
	}
	b := NameBook{}
	b.Add("p", rec("1.1", "fa", nil))
	b.Add("p", rec("1.2", "paused", func(n *tree.Node) { n.Paused = true }))
	b.Add("q", rec("1.1", "restart", func(n *tree.Node) { n.StoppedByRestart = true }))
	b.Add("p", rec("1.3", "ended", func(n *tree.Node) { n.Status = tree.StatusKilled }))
	b.Add("p", rec("1.4", "folded", func(n *tree.Node) { n.Status = tree.StatusFolded }))
	b.Add("p", rec("1.5", "deleted", func(n *tree.Node) { n.EndedByYou = true }))
	b.Add("p", &tree.Node{ID: "1.6", Type: tree.NodeAgent})
	b.Add("p", &tree.Node{ID: "1.7", Type: tree.NodeCrewWorker, Process: tree.Process{TmuxSession: "worker"}})
	for name, held := range map[string]bool{"fa": true, "paused": true, "restart": true, "ended": false, "folded": false, "deleted": false, "worker": false, "": false} {
		if got := !b.Free(name, NameHolder{}); got != held {
			t.Errorf("%q held %v, want %v", name, got, held)
		}
	}
	if !b.Free("fa", NameHolder{"p", "1.1"}) || b.Free("fa", NameHolder{"q", "1.1"}) {
		t.Error("a start again may take its own name only")
	}
	if !b.FreeAgain("fa") || !b.FreeAgain("new") {
		t.Error("a start again may take a name one record holds")
	}
	b.Merge(NameBook{"fa": {{"p", "1.1"}}}) // the same record, read from its file too
	if !b.FreeAgain("fa") {
		t.Error("one record read twice counts twice")
	}
	b.Merge(NameBook{"fa": {{"r", "1.9"}}})
	if b.FreeAgain("fa") {
		t.Error("a start again took a name another record holds too")
	}
	free := func(n string) bool { return b.Free(n, NameHolder{}) }
	b.Add("p", rec("1.8", "fa-2", nil))
	for _, c := range [][3]string{
		{"fa", "", "fa-3"}, {"fa", "fa", "fa-3"},
		{"fa-2", "fa", "fa-3"},     // a start again of fa-2 asked as fa: fa-3, never fa-2-2
		{"fa-2", "", "fa-2-2"},     // nothing asked: the name itself, never a shape-cut fa
		{"fa-2", "fa-2", "fa-2-2"}, // the person named it fa-2
		{"new", "", "new"}, {"", "", ""},
	} {
		if got := FreeName(c[0], c[1], free); got != c[2] {
			t.Errorf("FreeName(%q, asked %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// The must-fix of PR #190's review: a record keeps "arb-97" (a paused agent
// of that name). A new start asked "arb-97", and a start again of it when a
// second record holds the name, take "arb-97-2": never "arb-2", which no
// later start could bring back to "arb-97".
func TestFreeNameKeepsDigitsARecordHolds(t *testing.T) {
	b := NameBook{}
	b.Add("p", &tree.Node{ID: "1.1", Type: tree.NodeAgent, Paused: true, Process: tree.Process{TmuxSession: "arb-97"}})
	free := func(n string) bool { return b.Free(n, NameHolder{}) }
	if got := FreeName("arb-97", "arb-97", free); got != "arb-97-2" {
		t.Errorf("a new start asked arb-97 got %q, want arb-97-2", got)
	}
	b.Add("q", &tree.Node{ID: "1.2", Type: tree.NodeAgent, Status: tree.StatusIdle, Process: tree.Process{TmuxSession: "arb-97"}})
	if got := FreeName("arb-97", "arb-97", b.FreeAgain); got != "arb-97-2" {
		t.Errorf("a start again of arb-97 held twice got %q, want arb-97-2", got)
	}
}

// Every project's saved records count (another window's), and a file that
// can't be read makes the table unsure.
func TestSavedNames(t *testing.T) {
	home := t.TempDir()
	write := func(project, text string) {
		t.Helper()
		path := filepath.Join(home, "projects", project, "session.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("p", `{"nodes":{"1.1":{"type":"agent_link","status":"idle","tmux_session":"fa","paused":true},"1.2":{"type":"agent_link","status":"killed","tmux_session":"gone"}}}`)
	write("q", `{"nodes":{"1.1":{"type":"agent_link","status":"idle","tmux_session":"fb","stopped_by_restart":true},"1.2":{"type":"agent_link","status":"idle","tmux_session":"fc","ended_by_you":true}}}`)
	book, sure := SavedNames(home)
	if !sure || len(book["fa"]) != 1 || book["fa"][0] != (NameHolder{"p", "1.1"}) || len(book["fb"]) != 1 || len(book["gone"]) != 0 || len(book["fc"]) != 0 {
		t.Errorf("saved names %v sure %v", book, sure)
	}
	write("r", "not json")
	if _, sure := SavedNames(home); sure {
		t.Error("a file that can't be read left the table sure")
	}
	if _, sure := SavedNames(""); sure {
		t.Error("no home left the table sure")
	}
}
