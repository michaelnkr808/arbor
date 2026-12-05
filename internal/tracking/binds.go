package tracking

import (
	"slices"
	"strings"
	"time"
)

// Answer is a three-valued answer: Unknown neither binds nor counts as
// missing.
type Answer int

const (
	No Answer = iota
	Yes
	Unknown
)

func (a Answer) String() string {
	switch a {
	case Yes:
		return "yes"
	case Unknown:
		return "unknown"
	case No:
	}
	return "no"
}

// Verdict is an answer with the row of the table that gave it.
type Verdict struct {
	Answer Answer
	Row    string
}

// Binds is the one rule: whether listing s is the process of record r
// (docs/reference/agent-tracking.md, "Is this listing that record's process?").
// The first row that applies decides.
//
//	1   the record has no live claim                                   No
//	2   the listing is the process Arbor is replacing                  No (hidden; keys go to the record)
//	3   the record's claude pid, the same start time                   Yes, in any session or window
//	4   the record's claude pid, another start time                    No (the pid was reused)
//	5   the claude Arbor launched, not learned yet: the record's pane on
//	    the same server, and either the pane's recorded first process
//	    with its start (a plain start), or, for a start into a shell, a
//	    claude below it that started within the launch window          Yes (the record learns it)
//	5b  relaunched in place: the record's claude is gone (ps), and a
//	    claude with a known start in its pane on the same server
//	    continues its conversation                                     Yes (the record learns it)
//	6a  a record of an earlier build: its pid, pane, session and
//	    conversation, no tmux server change seen since it was loaded   Yes
//	6b  a record written without its identity: its pane's first
//	    process, pane, session, server and conversation, no wrapper    Yes
//	7   ps can't say what is needed                                    Unknown
//	8   anything else                                                  No
//
// Nothing else binds: not the conversation, the list id or the tmux session's
// name. ps answers the start time of a pid whose card is missing.
func Binds(r RecordFacts, s Sighting, ps PS) Verdict {
	if s.Source != Local || s.Proc.PID <= 1 {
		return Verdict{No, "8"}
	}
	if !r.Live {
		return Verdict{No, "1"}
	}
	start, known := s.Proc.Start, true
	if start == "" {
		start, known = lookup(ps, s.Proc.PID)
	}
	proc := Proc{s.Proc.PID, start}
	if r.Replacing.PID > 1 && r.Replacing.PID == proc.PID && (!known || proc.Start == "" || r.Replacing.Start == "" || r.Replacing.Start == proc.Start) {
		return Verdict{No, "2"}
	}
	if r.Claude.PID > 1 && r.Claude.PID == proc.PID && r.Claude.Start != "" {
		switch {
		case !known || proc.Start == "":
			return Verdict{Unknown, "7"}
		case proc.Start == r.Claude.Start:
			return Verdict{Yes, "3"}
		case !r.Pane.SamePlace(s.Pane) || !r.inConversation(s.Conv):
			return Verdict{No, "4"}
		}
		// The same pid again, but a new process in its pane and its
		// conversation: row 5b decides (a script started it again there).
	}
	if r.Claude.Start == "" {
		if v, ok := launched(r, s, proc, known); ok {
			return v
		}
	}
	if r.Claude.Known() && r.Pane.SamePlace(s.Pane) && r.inConversation(s.Conv) {
		return relaunched(r, proc, known, ps)
	}
	if r.Legacy || r.IdentityUnknown {
		v := legacy(r, s)
		if r.IdentityUnknown {
			v = unknownIdentity(r, s)
		}
		if v.Answer == Yes && (!known || proc.Start == "") {
			return Verdict{Unknown, "7"} // the record would learn a process with no start
		}
		return v
	}
	return Verdict{No, "8"}
}

// launched is row 5: the first claude in the pane Arbor just started.
func launched(r RecordFacts, s Sighting, proc Proc, known bool) (Verdict, bool) {
	if r.FirstClaudeSeen || !r.Pane.SamePlace(s.Pane) || !r.Pane.First.Known() {
		return Verdict{}, false
	}
	switch {
	case proc.PID == r.Pane.First.PID:
		if !known || proc.Start == "" {
			return Verdict{Unknown, "7"}, true
		}
		if proc.Start != r.Pane.First.Start {
			return Verdict{No, "4"}, true // the pane's first process was replaced: the pid is another's
		}
		return Verdict{Yes, "5"}, true // a direct start: claude is the pane's first process
	case !r.Direct && s.Pane.First.Same(r.Pane.First): // a claude below the shell (it is not the shell: the case above)
		at := startedAt(s, proc.Start)
		if r.Written.IsZero() || at.IsZero() {
			return Verdict{Unknown, "7"}, true
		}
		if at.Before(r.Written.Add(-time.Second)) || at.After(r.Written.Add(LaunchWindow)) {
			return Verdict{No, "5"}, true // not the claude this start launched
		}
		return Verdict{Yes, "5"}, true
	}
	return Verdict{}, false
}

// relaunched is row 5b: a script or the owner started the agent again in its
// own pane (a wrapper shell left there), in its own conversation, after its
// claude ended. The owner's own claude from a leftover shell in another
// conversation is not the agent.
func relaunched(r RecordFacts, proc Proc, known bool, ps PS) Verdict {
	if !known || proc.Start == "" {
		return Verdict{Unknown, "7"} // a process is its pid and its start: a new one is never taken without both
	}
	running, known := lookup(ps, r.Claude.PID)
	switch {
	case !known:
		return Verdict{Unknown, "7"}
	case running == r.Claude.Start:
		return Verdict{No, "5b"} // the agent's own claude still runs: this is another process
	}
	return Verdict{Yes, "5b"}
}

// startedAt is when the listed process started: StartedAt when the poll set
// it, else its start time as ps prints it; zero when neither is known.
func startedAt(s Sighting, start string) time.Time {
	if !s.StartedAt.IsZero() {
		return s.StartedAt
	}
	if t, err := time.ParseInLocation(PSTimeLayout, strings.Join(strings.Fields(start), " "), time.UTC); err == nil {
		return t
	}
	return time.Time{}
}

// ParseStart is a start time as ps prints it (lstart, UTC), zero when it
// can't be read.
func ParseStart(start string) time.Time {
	t, err := time.ParseInLocation(PSTimeLayout, strings.Join(strings.Fields(start), " "), time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// PSTimeLayout is how ps prints a start time (lstart, in UTC as cards and
// claudecode.PSStart write it), with runs of spaces made one.
const PSTimeLayout = "Mon Jan 2 15:04:05 2006"

// legacy is row 6a.
func legacy(r RecordFacts, s Sighting) Verdict {
	same := r.Pane.First.PID > 1 && s.Proc.PID == r.Pane.First.PID &&
		r.Pane.ID != "" && s.Pane.ID == r.Pane.ID && r.Pane.Session != "" && s.Pane.Session == r.Pane.Session
	// A record saved before its agent was listed has no conversation yet:
	// then its pane, session and pid must do (as row 6b).
	if !same || r.ServerChanged || r.Conv != "" && !r.inConversation(s.Conv) {
		return Verdict{No, "6a"}
	}
	return Verdict{Yes, "6a"}
}

// unknownIdentity is row 6b.
func unknownIdentity(r RecordFacts, s Sighting) Verdict {
	same := r.Pane.First.PID > 1 && s.Proc.PID == r.Pane.First.PID &&
		r.Pane.SamePlace(s.Pane) && r.Pane.Session == s.Pane.Session
	if !same || r.Conv != "" && !r.inConversation(s.Conv) {
		return Verdict{No, "6b"}
	}
	return Verdict{Yes, "6b"}
}

// inConversation reports whether conv is the record's conversation or one
// this run saw it go on to.
func (r RecordFacts) inConversation(conv string) bool {
	return conv != "" && (conv == r.Conv || slices.Contains(r.Convs, conv))
}

func lookup(ps PS, pid int) (string, bool) {
	if ps == nil {
		return "", false
	}
	return ps(pid)
}
