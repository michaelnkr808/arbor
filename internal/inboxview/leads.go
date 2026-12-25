package inboxview

import (
	"os"
	"strconv"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file reads what the inbox and the stale-brief nudge need to know about
// each project's lead, and makes the two lead flags.
//
// The idea in plain words: a lead that has worked for days carries a big
// conversation and a brief that no longer says where things stand. Two flags
// say so: "LEAD's brief is N days old" (its brief has not changed for the
// Settings row's days while it kept working; Arbor nudges it, at most once a
// day, internal/app/leadkeep.go) and "LEAD's context is nearly full" (its
// status line said 80% or more; :close starts it again as a new conversation).
// Everything here is only read, in the app's background read.

// ContextFull is the share of the context window from which a lead's context
// counts as nearly full.
const ContextFull = 0.8

const (
	NudgeWaits = "not nudged yet: "
	NudgeCant  = "Arbor can't type the nudge: "
)

// LeadSeen is a running lead as the list shows it, for the background read.
type LeadSeen struct {
	// Plain is its name without a -2 tmux added (the nudge record's key, so a
	// lead that came back as name-2 keeps its record); "" is Name.
	Key, Name, Plain, TmuxName, ProjectID, Project string
	Cwd, SessionID                                 string // its folder and conversation, for the transcript's time and the context figure
	Runtime                                        string
	Undriven                                       bool
	Asking                                         bool
	Held                                           string
	Seen                                           time.Time
	Used                                           float64
	HasUsed                                        bool
}

// LeadFact is what the background read found about one lead.
type LeadFact struct {
	LeadSeen
	BriefPath string
	BriefMod  time.Time // when the brief last changed; zero when there is no brief file
	Active    time.Time // when it was last active (the activity file, this window's stamps, its transcript)
	Nudge     workspace.LeadNudge
	// Context is the share of its context window its status line last said
	// (HasContext false when there is no figure for its conversation), seen
	// at ContextAt.
	Context    float64
	HasContext bool
	ContextAt  time.Time
}

// ReadLeads reads, off the UI thread, each lead's brief time, last activity
// (as ReadIdle reads it for a specialist), nudge record and context figure.
func ReadLeads(ws *workspace.Workspace, leads []LeadSeen, mem map[string]time.Time, userHome string) []LeadFact {
	if len(leads) == 0 {
		return nil
	}
	activity, _ := ws.ReadActivity()
	nudges, _ := ws.LeadNudges()
	figures, _ := ws.ContextFigures()
	var out []LeadFact
	for _, l := range leads {
		f := LeadFact{LeadSeen: l, BriefPath: ws.BriefPath(l.ProjectID)}
		if info, err := os.Stat(f.BriefPath); err == nil && info.Mode().IsRegular() {
			f.BriefMod = info.ModTime()
		}
		k := workspace.ActivityKey(l.ProjectID, l.Name)
		f.Active = activity[k]
		if at := mem[k]; at.After(f.Active) {
			f.Active = at
		}
		claude := programs.ByRuntime(l.Runtime).IsClaudeCode()
		if claude {
			if at := transcriptTime(userHome, l.Cwd, l.SessionID); at.After(f.Active) {
				f.Active = at
			}
		}
		if l.Seen.After(f.Active) {
			f.Active = l.Seen
		}
		f.Nudge = nudges[NudgeKey(l)]
		if c, ok := figures[l.SessionID]; ok && claude && l.SessionID != "" {
			f.Context, f.HasContext, f.ContextAt = c.Used, true, c.SeenAt
		} else if l.HasUsed {
			f.Context, f.HasContext, f.ContextAt = l.Used, true, l.Seen
		}
		out = append(out, f)
	}
	return out
}

// NudgeKey is the lead's key in the nudge record.
func NudgeKey(l LeadSeen) string {
	if l.Plain != "" {
		return workspace.LeadNudgeKey(l.ProjectID, l.Plain)
	}
	return workspace.LeadNudgeKey(l.ProjectID, l.Name)
}

// BriefStale reports whether the lead's brief has not changed for at least
// days (0: never) while the lead was active after its last change. A lead
// with no brief file is not judged.
func BriefStale(f LeadFact, days int, now time.Time) bool {
	return days > 0 && !f.BriefMod.IsZero() && now.Sub(f.BriefMod) >= time.Duration(days)*24*time.Hour &&
		f.Active.After(f.BriefMod)
}

// BriefDays is how many whole days old the brief is.
func BriefDays(f LeadFact, now time.Time) int {
	if f.BriefMod.IsZero() {
		return 0
	}
	return max(0, int(now.Sub(f.BriefMod)/(24*time.Hour)))
}

// NudgedNow reports whether the record says the nudge was typed about the
// brief as it is now (it has not changed since).
func NudgedNow(f LeadFact) bool {
	return !f.Nudge.At.IsZero() && !f.BriefMod.IsZero() && f.Nudge.BriefMod.Equal(f.BriefMod)
}

// NudgeText is the line typed into a stale lead's input box.
func NudgeText(briefPath string, days int) string {
	return "Arbor: your brief (" + briefPath + ") has not changed in " + common.Plural(days, "day") +
		" while you have been working. Please update it now: goal, decided, in flight, open questions, under 40 lines; replace stale lines."
}

// LeadFlags are the leads' flags: a stale brief (days 0 turns those off),
// shown from the moment it is stale and until the brief changes, and a
// context nearly full. The stale flag's dismiss key carries the brief's time,
// so x holds until the brief changes and goes stale again; the context flag's
// carries the conversation, so x holds for that conversation.
func LeadFlags(facts []LeadFact, days int, now time.Time) []Item {
	var out []Item
	for _, f := range facts {
		name := common.CleanLine(f.Name, 30)
		if days > 0 && (BriefStale(f, days, now) || NudgedNow(f)) {
			id := "brief:" + f.ProjectID + ":" + f.Name
			n := BriefDays(f, now)
			title := name + "'s brief is " + common.Plural(n, "day") + " old"
			line := "not nudged yet (Arbor types the nudge once it is idle with an empty box)"
			when := f.BriefMod
			switch {
			case NudgedNow(f):
				line, when = "nudged at "+clock(f.Nudge.At, now), f.Nudge.At
			case f.Undriven:
				line = NudgeCant + "it did not start this agent"
			case f.Asking:
				line = NudgeWaits + "it waits for your answer, the nudge comes after it"
			case f.Held != "":
				line = f.Held
			}
			out = append(out, Item{
				Kind: KindFlag, ID: id, Key: id + ":" + stamp(f.BriefMod),
				ProjectID: f.ProjectID, Project: f.Project, RowKey: f.Key, Session: f.TmuxName,
				Title: title, Short: title, Line: line, When: when,
			})
		}
		if f.HasContext && f.Context >= ContextFull {
			id := "context:" + f.ProjectID + ":" + f.Name
			title := name + "'s context is nearly full"
			out = append(out, Item{
				Kind: KindFlag, ID: id, Key: id + ":" + f.SessionID,
				ProjectID: f.ProjectID, Project: f.Project, RowKey: f.Key, Session: f.TmuxName,
				Title: title, Short: title, Line: ":close", Detail: strconv.Itoa(int(f.Context*100+0.5)) + "% used",
				When: f.ContextAt,
			})
		}
	}
	return out
}

// clock is a time as the flag says it: 15:04 today, Mon 15:04 before.
func clock(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return at.Format("15:04")
	}
	return at.Format("Mon 15:04")
}
