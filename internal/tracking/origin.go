package tracking

import "time"

// Origin says whether Arbor started a listed process, and how that is known.
type Origin int

const (
	NotAnAgent Origin = iota // Arbor's own child, a helper under another claude, the process in Arbor's own pane
	ByRecord                 // bound to a record of an agent Arbor started
	ByJournal                // this window's start journal names its pane: Arbor just started it
	ByMarks                  // the marks only Arbor's starts leave prove it
	Adopted                  // bound to the record of an agent Arbor did not start
	Adoptable                // in a pane of Arbor's tmux server, not Arbor's
	Terminal                 // not in tmux: a terminal row, no actions
	numOrigins               // not an origin: how many there are (originWords must have one entry each)
)

// StartedByArbor reports whether the origin says Arbor started it.
func (o Origin) StartedByArbor() bool { return o == ByRecord || o == ByJournal || o == ByMarks }

func (o Origin) String() string { return originWords[o].tracking }

// Public is the word `arbor list --json` publishes for the origin
// (docs/reference/list-json.md), "" for NotAnAgent, which is never listed.
// It is the one place the internal words are mapped to the published ones: a
// new origin fails TestEveryOriginHasAPublicWord until it is added to
// originWords.
func (o Origin) Public() string { return originWords[o].public }

// originWords are the tracking word and the published word of each origin, in
// the order of the constants above.
var originWords = [numOrigins]struct{ tracking, public string }{
	NotAnAgent: {"not an agent", ""},
	ByRecord:   {"record", "arbor"},
	ByJournal:  {"journal", "arbor"},
	ByMarks:    {"marks", "arbor"},
	Adopted:    {"adopted", "adopted"},
	Adoptable:  {"adoptable", "outside"},
	Terminal:   {"terminal", "terminal"},
}

// JournalEntry is one start this window made, kept by where it runs: the
// pane on its server, with the pane's first process as the start read it.
type JournalEntry struct {
	Pane    Pane
	Written time.Time
	Project string
	Used    bool // a record was written from it already: it stands for one start only
}

// Marks are what a start leaves on a process that only Arbor's starts leave
// together, as the poll checked them (agentsview recognition).
type Marks struct {
	Project          string // the project its session mark or its prompt file names, "" for none
	KnownProject     bool   // that project is one of Arbor's
	OnlyArborFlags   bool   // its command line has only flags Arbor passes (and its session's @arbor-flags)
	PromptFiles      int    // how many prompt files its command line names
	PromptForSession bool   // the prompt file is the one composed for its home session's name
	AloneInConv      bool   // the only live interactive process in its conversation
}

// proves reports whether the marks prove Arbor started it. Busy or idle is
// never part of it: identity does not depend on what the agent is doing.
func (m Marks) proves() bool {
	return m.Project != "" && m.KnownProject && m.OnlyArborFlags && m.PromptFiles == 1 && m.PromptForSession && m.AloneInConv
}

// OriginFacts is what OriginOf reads about one listing beside the listing
// itself.
type OriginFacts struct {
	NotAgent bool         // a throwaway child of Arbor, a helper under another claude, or in Arbor's own pane
	Bound    *RecordFacts // the record Index bound it to, nil for none
	Outside  bool         // that record is of an agent Arbor did not start
	Journal  []JournalEntry
	Marks    Marks
	OnServer bool // in a pane of Arbor's own tmux server
}

// OriginOf is the table "Did Arbor start it?". It returns the project the
// origin names ("" when it names none) and, for ByJournal, which entry.
//
//	1  not an agent                                               NotAnAgent
//	2  bound to a record Arbor started                            ByRecord
//	3  an unused journal entry for its pane on its server, and it
//	   is the pane's first process with its start (a plain start),
//	   or a claude below that process that started within the
//	   launch window after the entry (a start into a shell)       ByJournal
//	4  its marks prove it                                         ByMarks
//	5  bound to an outside record                                 Adopted
//	6  in a pane of Arbor's tmux server                           Adoptable
//	7  otherwise                                                  Terminal
func OriginOf(s Sighting, f OriginFacts) (o Origin, project string, entry int) {
	entry = -1
	switch {
	case f.NotAgent || s.Source != Local:
		return NotAnAgent, "", entry
	case f.Bound != nil && !f.Outside:
		return ByRecord, f.Bound.Project, entry
	}
	for i, j := range f.Journal {
		if j.Used || !j.Pane.SamePlace(s.Pane) || !j.Pane.First.Known() {
			continue
		}
		// A plain start: claude is the pane's own process, and its start
		// time proves it. A start into a shell: the claude below it that
		// started within the launch window, as Binds row 5 takes it (and so
		// a plain start's own process whose card is missing).
		if s.Proc.PID == j.Pane.First.PID && s.Proc.Start != "" && s.Proc.Start == j.Pane.First.Start {
			return ByJournal, j.Project, i
		}
		at := startedAt(s, s.Proc.Start)
		if s.Pane.First.Same(j.Pane.First) && !at.IsZero() &&
			!at.Before(j.Written.Add(-time.Second)) && !at.After(j.Written.Add(LaunchWindow)) {
			return ByJournal, j.Project, i
		}
	}
	switch {
	case f.Marks.proves():
		return ByMarks, f.Marks.Project, entry
	case f.Bound != nil:
		return Adopted, f.Bound.Project, entry
	case f.OnServer && s.Pane.ID != "":
		return Adoptable, "", entry
	}
	return Terminal, "", entry
}
