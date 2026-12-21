package tracking

import (
	"testing"
	"time"
)

// The other tables, row by row.

func exactly(p proc, printed, exact time.Duration) Sighting {
	s := p.sighting(true)
	s.Proc.Start, s.StartedAt = at(printed), t0.Add(exact)
	return s
}

func TestOriginOfEveryRow(t *testing.T) {
	s := direct.sighting(true)
	rec := base(direct)
	entry := JournalEntry{Pane: direct.pane, Written: t0, Project: "api"}
	marks := Marks{Project: "web", KnownProject: true, OnlyArborFlags: true, PromptFiles: 1, PromptForSession: true, AloneInConv: true}
	cases := []struct {
		name    string
		f       OriginFacts
		s       Sighting
		want    Origin
		project string
	}{
		{"Arbor's own child", OriginFacts{NotAgent: true, Bound: &rec}, s, NotAnAgent, ""},
		{"bound to Arbor's record", OriginFacts{Bound: &rec, Journal: []JournalEntry{entry}}, s, ByRecord, "p"},
		{"the journal names its pane", OriginFacts{Journal: []JournalEntry{entry}, OnServer: true}, s, ByJournal, "api"},
		{"a used journal entry", OriginFacts{Journal: []JournalEntry{{Pane: direct.pane, Written: t0, Project: "api", Used: true}}, OnServer: true}, s, Adoptable, ""},
		{"a journal entry of another server", OriginFacts{Journal: []JournalEntry{{Pane: Pane{"srv2", "par", "%3", direct.pane.First}, Written: t0}}, OnServer: true}, s, Adoptable, ""},
		{"a plain start: its pane's process, start equal (the entry is written after it starts)", OriginFacts{Journal: []JournalEntry{{Pane: direct.pane, Written: t0.Add(time.Second), Project: "api"}}, OnServer: true}, s, ByJournal, "api"},
		{"its pane's pid, another start", OriginFacts{Journal: []JournalEntry{{Pane: Pane{"srv1", "par", "%3", Proc{300, at(-time.Hour)}}, Written: t0}}, OnServer: true}, s, Adoptable, ""},
		{"a start into a shell: the claude below it in the window", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0, Project: "api"}}, OnServer: true}, wrapped.sighting(true), ByJournal, "api"},
		{"a start into a shell: ps reads the claude two seconds early, its exact start is after the entry", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0, Project: "api"}}, OnServer: true}, exactly(wrapped, -2*time.Second, 300*time.Millisecond), ByJournal, "api"},
		{"a start into a shell: an exact start under a second before the entry", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0, Project: "api"}}, OnServer: true}, exactly(wrapped, -2*time.Second, -900*time.Millisecond), ByJournal, "api"},
		{"a start into a shell: an exact start more than a second before the entry", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0, Project: "api"}}, OnServer: true}, exactly(wrapped, 0, -1100*time.Millisecond), Adoptable, ""},
		{"a start into a shell, its claude's card missing (start from ps)", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0, Project: "api"}}, OnServer: true}, func() Sighting { w := wrapped.sighting(true); w.StartedAt = time.Time{}; return w }(), ByJournal, "api"},
		{"a claude below the shell that started before the entry", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0.Add(time.Minute)}}, OnServer: true}, wrapped.sighting(true), Adoptable, ""},
		{"the owner's claude typed into the shell minutes later", OriginFacts{Journal: []JournalEntry{{Pane: wrapped.pane, Written: t0}}, OnServer: true}, others(wrapped)[6].sighting(true), Adoptable, ""},
		{"its marks", OriginFacts{Marks: marks, OnServer: true}, s, ByMarks, "web"},
		{"its marks, a second process in its conversation", OriginFacts{Marks: func() Marks { m := marks; m.AloneInConv = false; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, no project", OriginFacts{Marks: func() Marks { m := marks; m.Project = ""; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, a project Arbor does not know", OriginFacts{Marks: func() Marks { m := marks; m.KnownProject = false; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, two prompt files", OriginFacts{Marks: func() Marks { m := marks; m.PromptFiles = 2; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, no prompt file", OriginFacts{Marks: func() Marks { m := marks; m.PromptFiles = 0; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, a flag Arbor never passes", OriginFacts{Marks: func() Marks { m := marks; m.OnlyArborFlags = false; return m }(), OnServer: true}, s, Adoptable, ""},
		{"its marks, the prompt of another name", OriginFacts{Marks: func() Marks { m := marks; m.PromptForSession = false; return m }(), OnServer: true}, s, Adoptable, ""},
		{"bound to an outside record", OriginFacts{Bound: &rec, Outside: true, OnServer: true}, s, Adopted, "p"},
		{"a claude in a pane of Arbor's server", OriginFacts{OnServer: true}, s, Adoptable, ""},
		{"a claude in a pane of another tmux server", OriginFacts{}, s, Terminal, ""},
		{"a claude in a plain terminal", OriginFacts{}, Sighting{ListID: "t", Proc: Proc{9, "x"}}, Terminal, ""},
		{"another computer's row", OriginFacts{Bound: &rec}, func() Sighting { r := s; r.Source = "laptop"; return r }(), NotAnAgent, ""},
	}
	for _, c := range cases {
		got, project, _ := OriginOf(c.s, c.f)
		if got != c.want || project != c.project {
			t.Errorf("%s: %v %q, want %v %q", c.name, got, project, c.want, c.project)
		}
	}
}

func TestFateOfEveryRow(t *testing.T) {
	gone := FateFacts{Live: true, ProcKnown: true, Misses: 2, MissesToEnd: 3, SeenAlive: true, ServerSame: true, CanResume: true}
	with := func(change func(*FateFacts)) FateFacts { f := gone; change(&f); return f }
	cases := []struct {
		name string
		f    FateFacts
		want Fate
	}{
		{"bound", with(func(f *FateFacts) { f.Bound = true }), Running},
		{"bound, also when paused", with(func(f *FateFacts) { f.Bound, f.Live = true, false }), Running},
		{"no live claim", with(func(f *FateFacts) { f.Live = false }), Unchanged},
		{"Arbor is moving it", with(func(f *FateFacts) { f.Moving = true }), Unchanged},
		{"a binding was unknown", with(func(f *FateFacts) { f.Unknown = true }), Wait},
		{"ps can't tell", with(func(f *FateFacts) { f.ProcKnown = false }), Wait},
		{"its process still runs", with(func(f *FateFacts) { f.ProcAlive = true }), Wait},
		{"not enough misses yet", with(func(f *FateFacts) { f.Misses = 0 }), Missing},
		{"gone while watched", gone, Ended},
		{"gone with its tmux server", with(func(f *FateFacts) { f.ServerSame = false }), StoppedByRestart},
		{"never seen alive this run", with(func(f *FateFacts) { f.SeenAlive = false }), StoppedByRestart},
		{"gone with its server, nothing to resume", with(func(f *FateFacts) { f.ServerSame, f.CanResume = false, false }), Ended},
	}
	for _, c := range cases {
		if got := FateOf(c.f); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProjectAndNameOfEveryRow(t *testing.T) {
	projects := []struct {
		name string
		f    ProjectFacts
		want string
	}{
		{"its record's", ProjectFacts{RecordProject: "a", Origin: ByMarks, OriginProject: "b", Filed: "c", FolderProject: "d"}, "a"},
		{"the journal's", ProjectFacts{Origin: ByJournal, OriginProject: "b", Filed: "c", FolderProject: "d"}, "b"},
		{"the marks'", ProjectFacts{Origin: ByMarks, OriginProject: "b", FolderProject: "d"}, "b"},
		{"the owner's m", ProjectFacts{Origin: Adoptable, Filed: "c", FolderProject: "d"}, "c"},
		{"its folder's", ProjectFacts{Origin: Adoptable, FolderProject: "d"}, "d"},
	}
	for _, c := range projects {
		if got := ProjectOf(c.f); got != c.want {
			t.Errorf("project %s: %q, want %q", c.name, got, c.want)
		}
	}
	names := []struct {
		name string
		f    NameFacts
		want string
	}{
		{"the owner's", NameFacts{OwnerNamed: "o", RecordName: "r", StartedName: "s", HomeSession: "h", AloneInHome: true, ClaudeName: "c"}, "o"},
		{"the record's, never its session's (fa-2)", NameFacts{RecordName: "fa", HomeSession: "fa-2", AloneInHome: true, ClaudeName: "c"}, "fa"},
		{"the start's", NameFacts{StartedName: "s", HomeSession: "h", AloneInHome: true}, "s"},
		{"its home session's, not the window's it is shown beside", NameFacts{HomeSession: "fa", AloneInHome: true, ClaudeName: "c"}, "fa"},
		{"Claude's, when its session hosts several", NameFacts{HomeSession: "h", ClaudeName: "c"}, "c"},
	}
	for _, c := range names {
		if got := NameOf(c.f); got != c.want {
			t.Errorf("name %s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Two records claim one process (a copy an older build misfiled, or two
// windows' writes): the Index binds neither, and the fixed order decides.
func TestTwoRecordsOfOneProcessAreAConflict(t *testing.T) {
	a := base(direct)
	a.Claude, a.FirstClaudeSeen = Proc{direct.pid, direct.start}, true
	b := a
	b.Project, b.Written = "q", t0.Add(time.Minute)
	ix := Build([]RecordFacts{a, b}, []Sighting{direct.sighting(true)}, psOf(false, direct))
	if _, _, ok := ix.Record(Local, "term-c1"); ok {
		t.Fatal("a listing two records claim was bound")
	}
	if got := ix.Conflict("term-c1"); len(got) != 2 {
		t.Fatalf("conflict = %+v", got)
	}
	if !ix.Unknown("p", "1.1") || !ix.Unknown("q", "1.1") {
		t.Error("the records of a conflict must count no miss")
	}
	keep, drop, ok := ResolveConflict(ix.Conflict("term-c1"), "p")
	if !ok || keep.Project != "p" || len(drop) != 1 || drop[0].Project != "q" {
		t.Errorf("by origin: keep %+v drop %+v ok %v", keep, drop, ok)
	}
	keep, _, ok = ResolveConflict(ix.Conflict("term-c1"), "")
	if !ok || keep.Project != "q" {
		t.Errorf("by write time: keep %+v ok %v", keep, ok)
	}
	b.Written = t0
	if _, _, ok := ResolveConflict([]RecordFacts{a, b}, ""); ok {
		t.Error("a tie was broken")
	}
}

// One record that two listings both match (two claudes in a wrapped pane
// within the launch window): neither is bound.
func TestOneRecordOfTwoListingsIsAConflict(t *testing.T) {
	r := base(wrapped)
	second := others(wrapped)[7]
	ix := Build([]RecordFacts{r}, []Sighting{wrapped.sighting(true), withID(second.sighting(true), "term-second")}, psOf(false, wrapped, second))
	if _, _, ok := ix.Record(Local, "term-c1"); ok {
		t.Error("the first claude was bound while a second one matched too")
	}
	if _, _, ok := ix.Record(Local, "term-second"); ok {
		t.Error("the second claude was bound")
	}
	if !ix.Unknown("p", "1.1") {
		t.Error("the record of a conflict must count no miss")
	}
}

// A remote row whose list id is a local listing's: it resolves to nothing,
// and the local one to its record.
func TestARemoteRowNeverResolvesToALocalRecord(t *testing.T) {
	r := base(direct)
	r.Claude, r.FirstClaudeSeen = Proc{direct.pid, direct.start}, true
	remote := direct.sighting(true)
	remote.Source = "laptop"
	ix := Build([]RecordFacts{r}, []Sighting{remote, direct.sighting(true)}, psOf(false, direct))
	if _, _, ok := ix.Record("laptop", "term-c1"); ok {
		t.Error("a remote row resolved to a local record")
	}
	if p, n, ok := ix.Record(Local, "term-c1"); !ok || p != "p" || n != "1.1" {
		t.Errorf("the local listing: %q %q %v", p, n, ok)
	}
}

// A node that records no process (a mirror of a listed session) is matched
// by its list key, but never takes a listing a record with a process binds,
// and two such nodes of one key bind neither.
func TestANodeWithNoProcessIsMatchedByItsListKey(t *testing.T) {
	mirror := RecordFacts{Project: "p", Node: "1.9", Live: true, Keyed: true, ListID: "term-c1"}
	ix := Build([]RecordFacts{mirror}, []Sighting{direct.sighting(true)}, psOf(false, direct))
	if p, n, ok := ix.Record(Local, "term-c1"); !ok || p != "p" || n != "1.9" {
		t.Errorf("the mirror: %q %q %v", p, n, ok)
	}
	rec := base(direct)
	rec.Claude, rec.FirstClaudeSeen = Proc{direct.pid, direct.start}, true
	ix = Build([]RecordFacts{mirror, rec}, []Sighting{direct.sighting(true)}, psOf(false, direct))
	if _, n, ok := ix.Record(Local, "term-c1"); !ok || n != "1.1" {
		t.Errorf("a record with the process lost its listing to a mirror: %q %v", n, ok)
	}
	other := mirror
	other.Node = "1.10"
	ix = Build([]RecordFacts{mirror, other}, []Sighting{direct.sighting(true)}, psOf(false, direct))
	if _, _, ok := ix.Record(Local, "term-c1"); ok || len(ix.Conflict("term-c1")) != 2 {
		t.Errorf("two mirrors of one key: bound %v, conflict %v", ok, ix.Conflict("term-c1"))
	}
	ended := mirror
	ended.Live = false
	ix = Build([]RecordFacts{ended}, []Sighting{direct.sighting(true)}, psOf(false, direct))
	if _, _, ok := ix.Record(Local, "term-c1"); ok {
		t.Error("an ended mirror was matched")
	}
}

// A listing with no process (no pid) has nothing the rule can compare: it is
// matched by its list key, to a record too (as before the rule).
func TestAListingWithNoProcessIsMatchedByItsListKey(t *testing.T) {
	rec := base(direct)
	rec.Claude, rec.FirstClaudeSeen, rec.ListID = Proc{direct.pid, direct.start}, true, "term-c1"
	s := direct.sighting(true)
	s.Proc = Proc{}
	if _, n, ok := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false)).Record(Local, "term-c1"); !ok || n != "1.1" {
		t.Errorf("a pid-less listing of the record's key: %q %v", n, ok)
	}
	rec.ListID = "term-other"
	if _, _, ok := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false)).Record(Local, "term-c1"); ok {
		t.Error("a pid-less listing took a record of another key")
	}
}

// The listing of the process a start replaced (still listed until the next
// poll) is the record's, so its row and keys go to the agent Arbor started in
// its place; only when it provably is that process (the "replaced process" cases in agent-tracking.md).
func TestAReplacedListingGoesToItsRecord(t *testing.T) {
	r := RecordFacts{Project: "p", Node: "1.1", Live: true, Direct: true, Claude: Proc{400, "S400"},
		Pane: Pane{"srv", "fa", "%4", Proc{400, "S400"}}, Replacing: Proc{300, "S300"}}
	old := Sighting{ListID: "term-old", Conv: "c1", Proc: Proc{300, "S300"}, Pane: Pane{"srv", "fa", "%3", Proc{300, "S300"}}, Interactive: true}
	ix := Build([]RecordFacts{r}, []Sighting{old}, nil)
	if p, n, ok := ix.Record(Local, "term-old"); !ok || p != "p" || n != "1.1" || !ix.Replaced("term-old") {
		t.Errorf("the replaced listing: %q %q %v", p, n, ok)
	}
	if _, ok := ix.Sighting("p", "1.1"); ok {
		t.Error("the replaced listing is bound as the record's process")
	}
	reused := old
	reused.Proc.Start = "S999" // its pid, another process
	if _, _, ok := Build([]RecordFacts{r}, []Sighting{reused}, nil).Record(Local, "term-old"); ok {
		t.Error("a reused pid goes to the record")
	}
	two := r
	two.Node = "1.2" // two records whose starts both replaced that process: neither takes its row
	if _, _, ok := Build([]RecordFacts{r, two}, []Sighting{old}, nil).Record(Local, "term-old"); ok {
		t.Error("a listing two records replaced goes to one of them")
	}
	unknown := old
	unknown.Proc.Start = "" // no card, no ps answer
	if _, _, ok := Build([]RecordFacts{r}, []Sighting{unknown}, nil).Record(Local, "term-old"); ok {
		t.Error("a process whose start can't be read goes to the record")
	}
}
