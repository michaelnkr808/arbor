package tracking

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// ownerNameWord is a --name Arbor can pass on as it is (tmuxdesk allows only a
// plain word there).
var ownerNameWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// OwnerName is the --name the owner gave on an agent's command line (args,
// the flags after the program), "" when there is none or it is no plain word.
// An agent Arbor did not start keeps it for good once Arbor takes it over: it
// is the name its row shows (NameOf row 1), so every later start passes it
// again rather than the tmux session's name.
func OwnerName(args []string) string {
	name := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "--name" || a == "-n") && i+1 < len(args):
			name = args[i+1]
			i++
		case len(a) > len("--name=") && a[:len("--name=")] == "--name=":
			name = a[len("--name="):]
		}
	}
	if !ownerNameWord.MatchString(name) {
		return ""
	}
	return name
}

// ProjectFacts is what ProjectOf reads about one listing.
type ProjectFacts struct {
	RecordProject string // the project whose tree holds the record it is bound to
	Origin        Origin
	OriginProject string // the project the journal entry or the marks name
	Filed         string // the owner's m choice for its home session
	FolderProject string // the project of its folder (a linked worktree counts as its repository)
}

// ProjectOf is the table "Which project?": the project whose list a
// listing's agent belongs to. The owner's m choice (Filed) decides only for
// an agent with no record and no origin of Arbor's; for an agent Arbor
// started it moves where the row is drawn (agentsview filing), never this.
//
//	1  bound to a record          the record's project
//	2  Arbor's by journal/marks   the project they name
//	3  not Arbor's                the m choice, else its folder's project
func ProjectOf(f ProjectFacts) string {
	switch {
	case f.RecordProject != "":
		return f.RecordProject
	case (f.Origin == ByJournal || f.Origin == ByMarks) && f.OriginProject != "":
		return f.OriginProject
	case f.Filed != "":
		return f.Filed
	}
	return f.FolderProject
}

// NameFacts is what NameOf reads about one listing.
type NameFacts struct {
	OwnerNamed  string // a name the owner gave the conversation (/rename, a --name the owner typed)
	RecordName  string // the bound record's own name: its arbor/ branch name, else its title
	StartedName string // the name Arbor started it under (the plain name of its home session)
	HomeSession string // its home session, never the session of an Arbor window it is shown beside
	AloneInHome bool   // the only listed process in its home session
	ClaudeName  string // Claude's own name for the conversation
}

// NameOf is the table "Which name does its row show?".
//
//	1  the owner named the conversation        that name
//	2  bound to a record                       the record's name
//	3  Arbor's, no record yet                  the name Arbor started it under
//	4  alone in its home session               the home session's name
//	5  otherwise                               Claude's own name
func NameOf(f NameFacts) string {
	for _, n := range []string{f.OwnerNamed, f.RecordName, f.StartedName} {
		if n != "" {
			return n
		}
	}
	if f.AloneInHome && f.HomeSession != "" {
		return f.HomeSession
	}
	return f.ClaudeName
}

// ---- the name table (agent-tracking.md, "Names a record keeps") ----

// NameHolder is a record that holds or keeps a tmux name: its project and
// node. The zero holder is a new agent, which holds nothing yet.
type NameHolder struct{ Project, Node string }

// HoldsName reports whether an agent record holds or keeps its tmux name: it
// runs, is paused, or was stopped by a restart and waits for R. An ended,
// folded or deleted record holds none. A record that may come back keeps its
// name: no new agent may start under it, in any project (case "name kept by a restart row" in agent-tracking.md).
//
// The rule itself is tree.RecordHoldsName, so asking for a specialist
// (arbor specialist request), the owner's y and this start read a record alike.
func HoldsName(n *tree.Node) bool { return tree.RecordHoldsName(n) }

// NameBook is which records hold which tmux names, by name.
type NameBook map[string][]NameHolder

// Add notes the name an agent record of project holds, if any.
func (b NameBook) Add(project string, n *tree.Node) {
	if HoldsName(n) {
		b[n.Process.TmuxSession] = append(b[n.Process.TmuxSession], NameHolder{project, n.ID})
	}
}

// Merge adds every holder of o that b does not have yet.
func (b NameBook) Merge(o NameBook) {
	for name, hs := range o {
		for _, h := range hs {
			if !containsHolder(b[name], h) {
				b[name] = append(b[name], h)
			}
		}
	}
}

func containsHolder(hs []NameHolder, h NameHolder) bool {
	for _, x := range hs {
		if x == h {
			return true
		}
	}
	return false
}

// Free reports whether a new agent, or a start again of the record self,
// may take name: no record but self holds it.
func (b NameBook) Free(name string, self NameHolder) bool {
	for _, h := range b[name] {
		if h != self {
			return false
		}
	}
	return true
}

// FreeAgain is Free for a start again whose project the start does not know:
// the name is free while at most one record holds it, the agent's own.
func (b NameBook) FreeAgain(name string) bool { return len(b[name]) <= 1 }

// FreeName is the name a start takes: name itself when free says so, else
// the first base-N that is. base is the name the agent was asked to start
// under (asked, tree.Node.AskedName) when name is that name with Arbor's own
// clash suffixes (tmuxdesk.ClashPlainName), else name itself: a name is never
// cut by its shape, so "arb-97" held by a record gives "arb-97-2", never
// "arb-2", and a start again of "web-2" asked as "web" gives "web-3", never
// "web-2-2". Names stay as asked when none of the first thousand is free.
func FreeName(name, asked string, free func(string) bool) string {
	if name == "" || free(name) {
		return name
	}
	base := name
	if p := tmuxdesk.ClashPlainName(name, asked); p != "" {
		base = p
	}
	for i := 2; i < 1000; i++ {
		if cand := base + "-" + strconv.Itoa(i); free(cand) {
			return cand
		}
	}
	return name
}

// Names is the name table of this window: the records of every listed
// project Arbor holds, read on the screen thread (Set) and asked from a
// start's goroutine (Book), so it is guarded.
type Names struct {
	mu   sync.Mutex
	book NameBook
}

// Set replaces the table.
func (t *Names) Set(b NameBook) {
	t.mu.Lock()
	t.book = b
	t.mu.Unlock()
}

// Book is a copy of the table.
func (t *Names) Book() NameBook {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := NameBook{}
	out.Merge(t.book)
	return out
}

// maxSessionFile is the largest session file SavedNames reads.
const maxSessionFile = 16 << 20

// savedNode is the part of a saved agent record the name table reads.
type savedNode struct {
	Type        tree.NodeType   `json:"type"`
	Status      tree.NodeStatus `json:"status"`
	TmuxSession string          `json:"tmux_session"`
	EndedByYou  bool            `json:"ended_by_you"`
}

// SavedNames is every tmux name a saved agent record of any project in the
// Arbor home holds or keeps (HoldsName), read once from each project's
// session file: what other windows saved since this one read the files. It
// only reads. sure is false when a file can't be read (then any name may be
// kept, and a doubt never takes a name).
func SavedNames(home string) (book NameBook, sure bool) {
	if home == "" {
		return nil, false
	}
	files, err := filepath.Glob(filepath.Join(home, "projects", "*", "session.json"))
	if err != nil {
		return nil, false
	}
	sort.Strings(files)
	book = NameBook{}
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || info.Size() > maxSessionFile {
			return book, false
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return book, false
		}
		var file struct {
			Nodes map[string]savedNode `json:"nodes"`
		}
		if json.Unmarshal(data, &file) != nil {
			return book, false
		}
		project := filepath.Base(filepath.Dir(path))
		for id, n := range file.Nodes {
			book.Add(project, &tree.Node{ID: id, Type: n.Type, Status: n.Status, EndedByYou: n.EndedByYou, Process: tree.Process{TmuxSession: n.TmuxSession}})
		}
	}
	return book, true
}
