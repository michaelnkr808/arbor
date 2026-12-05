package inboxview

import (
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file reads the flags: what ended badly while the owner was away.
//
// The idea in plain words: an autopilot run that stopped or paused, and a
// Codex answer that questions a lead's decisions, each want the owner to look.
// They are small files under the Arbor home (the one autopilot.json, the
// Codex answers), read in the background (the app runs ReadFlags in a
// command) and only read.

// ReadFlags reads the Codex answers and the autopilot's run. note is one
// line about what could not be read ("" when everything could).
func ReadFlags(ws *workspace.Workspace) (items []Item, note string) {
	projects, err := ws.ListProjects()
	if err != nil {
		return nil, "the project list can't be read"
	}
	items = append(items, CodexFlags(ws, projects)...)
	var notes []string
	st, err := autopilot.Store{Home: ws.Home()}.Load()
	if err != nil {
		notes = append(notes, "the autopilot's file can't be read")
	} else if it, ok := AutopilotFlag(st); ok {
		items = append(items, it)
	}
	return items, strings.Join(notes, "; ")
}

// CodexFlags are Codex's answers about the leads' decisions: one flag per
// project whose newest read named decisions it questions. A read that said
// NONE has no flag. The dismiss key carries the read's time, so x holds until
// the next read that questions something.
func CodexFlags(ws *workspace.Workspace, projects []workspace.Project) []Item {
	reads, err := ws.CodexReads()
	if err != nil {
		return nil
	}
	var out []Item
	for _, p := range projects {
		r, ok := reads[p.ID]
		if !ok || r.Count <= 0 || strings.TrimSpace(r.Answer) == "" {
			continue
		}
		lead := common.CleanLine(r.Lead, 30)
		title := "Codex questions " + strconv.Itoa(r.Count) + " of " + lead + "'s decisions"
		id := "codex:" + p.ID
		out = append(out, Item{
			Kind: KindFlag, ID: id, Key: id + ":" + stamp(r.At),
			ProjectID: p.ID, Project: p.Name,
			Title: title, Short: title, Line: FirstLine(r.Answer, 200), When: r.At,
			Body: r.Answer,
		})
	}
	return out
}

// AutopilotFlag is the autopilot run as a flag when it has stopped (it ended,
// paused or not); ok is false while it runs or when there is none.
func AutopilotFlag(st autopilot.State) (Item, bool) {
	switch st.Phase {
	case autopilot.PhaseEnded:
	case autopilot.PhaseNone, autopilot.PhaseBriefing, autopilot.PhaseOn, autopilot.PhaseStopping:
		return Item{}, false
	default:
		return Item{}, false
	}
	if st.Run == "" {
		return Item{}, false
	}
	why := st.EndWhy
	if why == "" {
		why = st.StopWhy
	}
	word := "stopped"
	if st.Pause {
		word = "paused"
	}
	if why != "" {
		word += ": " + why
	}
	id := "autopilot:" + st.Run
	name := st.Target.Name
	if name == "" {
		name = "an agent"
	}
	return Item{
		Kind: KindFlag, ID: id, Key: id + ":" + stamp(st.Ended),
		ProjectID: st.ProjectID, Project: st.Project,
		Title:   "autopilot · " + common.CleanLine(name, 60),
		Short:   "autopilot",
		Detail:  common.CleanLine(name, 60),
		Line:    common.CleanLine(word, 200),
		When:    st.Ended,
		Session: st.Target.Session,
	}, true
}

// stamp is a time in the dismiss key: exact, so a new failure is a new key.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339Nano)
}
