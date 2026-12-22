package inboxview

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file reads the Requests group and makes the retirement flags.
//
// The idea in plain words: a project's lead can ask the owner for a
// specialist, or propose a new identity (cmd/arbor/specialist.go writes one file
// per request, internal/workspace/requests.go). The waiting ones are listed
// right after "needs you", and the owner answers each with y or n. A
// specialist that has done nothing for days is a flag the owner can act on
// with p (pause it) or x (put the flag away until it works and goes idle
// again). This package only reads and words them; the app acts.

// ReadRequests reads the requests that wait on the owner, as items, each
// with the hash of what it shows (workspace.RequestSnapshot): y passes it
// on, so what is approved is what the owner saw. note is one line about what
// could not be read ("" when everything could).
func ReadRequests(ws *workspace.Workspace, now time.Time) (items []Item, note string) {
	reqs, damaged, err := ws.ListRequests()
	if err != nil {
		return nil, "the requests can't be read"
	}
	for _, r := range reqs {
		if !r.Open(now) && !r.LostStart(now) {
			continue
		}
		s, err := ws.SnapshotRequest(r.ID)
		if err != nil {
			damaged++
			continue
		}
		items = append(items, RequestItem(s, now))
	}
	if damaged > 0 {
		note = common.Plural(damaged, "request file") + " can't be read"
	}
	return items, note
}

// RequestTitle is a request's words: "Literature specialist lit, from boss's
// pane: why", "new identity Stats, from boss's pane", or "new specialist
// web-stats with a new identity Stats, from boss's pane: why". The lead is the one the
// request names, which only says from which pane it was asked: it is not
// proven, and the owner's y is the real gate.
func RequestTitle(r workspace.Request) string {
	from := ", from " + common.CleanLine(r.Lead, 30) + "'s pane"
	switch r.Kind {
	case workspace.RequestCraft:
		return "new identity " + common.CleanLine(r.Craft, 40) + from
	case workspace.RequestSpecialist:
		title := common.CleanLine(r.Craft, 40) + " specialist " + common.CleanLine(r.Name, 41) + from
		if r.Why != "" {
			title += ": " + common.CleanLine(r.Why, 200)
		}
		return title
	case workspace.RequestNewSpecialist:
		title := "new specialist " + common.CleanLine(r.Name, 41) + " with a new identity " + common.CleanLine(r.Craft, 40) + from
		if r.Why != "" {
			title += ": " + common.CleanLine(r.Why, 200)
		}
		return title
	case workspace.RequestWorker:
		if !r.Proven {
			from += " (unproven)"
		}
		return "worker " + common.CleanLine(r.Name, 41) + " on " + programs.ByID(r.Program).Name + from + ": " + common.CleanLine(r.Task, 200)
	}
	return "a request this Arbor does not know" + from
}

// RequestItem is one waiting request as an inbox line: its words, then what
// its identity starts with (model, permission, whether it skips permission
// prompts), so a change there shows.
func RequestItem(s workspace.RequestSnapshot, now time.Time) Item {
	r := s.Request
	title := RequestTitle(r)
	if r.LostStart(now) {
		title = "lost track of starting " + common.CleanLine(r.Name, 41) + " (new identity " + common.CleanLine(r.Craft, 40) + " installed), from " + common.CleanLine(r.Lead, 30) + "'s pane"
		return Item{
			Kind: KindRequest, ID: "request:" + r.ID, RequestID: r.ID, Hash: s.Hash, RequestKind: string(r.Kind),
			ProjectID: r.ProjectID, Project: r.Project,
			Title: title, Short: title, Line: "y records it if it runs, else closes it · n closes it", When: r.Created,
		}
	}
	facts := common.CleanLine(s.Facts, 160)
	switch {
	case r.StateAt(now) == workspace.RequestApproving:
		facts = "starting… · " + facts
	case r.Note != "":
		facts += " · last try: " + common.CleanLine(r.Note, 120)
	}
	// The main line is who asks for what (and why); the dim line under it
	// says what the identity starts with.
	short, line, detail := title, "", ""
	if i := strings.Index(title, ": "); i >= 0 && r.StartsAgent() {
		short, line, detail = title[:i], title[i+2:], facts
	} else {
		line = facts
	}
	return Item{
		Kind: KindRequest, ID: "request:" + r.ID, RequestID: r.ID, Hash: s.Hash, RequestKind: string(r.Kind),
		ProjectID: r.ProjectID, Project: r.Project, Program: r.Program, Waiting: r.StateAt(now) == workspace.RequestWaiting, Proven: r.Proven,
		Title: title, Short: short, Line: line, Detail: detail, When: r.Created,
	}
}

// SpecialistSeen is a running, quiet specialist as the list shows it, for
// the background read that decides its retirement flag.
type SpecialistSeen struct {
	Key, Name, TmuxName, ProjectID, Project string
	Cwd, SessionID                          string // its folder and conversation, for the transcript's time
}

// ReadIdle works out, off the UI thread, when each quiet specialist was last
// active: the newest of the activity file (read again now, so another Arbor
// window's stamps count), this window's own stamps (mem), and the time its
// Claude Code transcript last changed (read only). userHome is where
// ~/.claude is.
func ReadIdle(ws *workspace.Workspace, specs []SpecialistSeen, mem map[string]time.Time, userHome string) []IdleSpecialist {
	file, _ := ws.ReadActivity()
	var out []IdleSpecialist
	for _, s := range specs {
		k := workspace.ActivityKey(s.ProjectID, s.Name)
		since := file[k]
		if at := mem[k]; at.After(since) {
			since = at
		}
		if at := transcriptTime(userHome, s.Cwd, s.SessionID); at.After(since) {
			since = at
		}
		if since.IsZero() {
			continue // never stamped: not counted yet
		}
		out = append(out, IdleSpecialist{Key: s.Key, Name: s.Name, TmuxName: s.TmuxName, ProjectID: s.ProjectID, Project: s.Project, Since: since})
	}
	return out
}

// transcriptTime is when Claude Code last wrote the conversation's
// transcript (~/.claude/projects/<folder slug>/<id>.jsonl), zero when it
// can't be found.
func transcriptTime(userHome, cwd, id string) time.Time {
	if userHome == "" || cwd == "" || id == "" || strings.ContainsAny(id, "/\\") || strings.Contains(id, "..") {
		return time.Time{}
	}
	dir := filepath.Clean(cwd)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	info, err := os.Stat(claudecode.TranscriptPath(userHome, crew.Slug(dir), id))
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}
	}
	return info.ModTime()
}

// IdleSpecialist is a running specialist and when it was last active.
type IdleSpecialist struct {
	Key, Name, TmuxName, ProjectID, Project string
	Since                                   time.Time
}

// RetireFlags are the specialists idle for at least days (0: none), as
// flags. The dismiss key carries when each was last active, so a flag put
// away with x comes back only after the specialist works and goes idle again.
func RetireFlags(idle []IdleSpecialist, days int, now time.Time) []Item {
	if days <= 0 {
		return nil
	}
	var out []Item
	for _, s := range idle {
		if s.Since.IsZero() || now.Sub(s.Since) < time.Duration(days)*24*time.Hour {
			continue
		}
		n := int(now.Sub(s.Since) / (24 * time.Hour))
		id := "retire:" + s.ProjectID + ":" + s.Name
		name := common.CleanLine(s.Name, 30)
		out = append(out, Item{
			Kind: KindFlag, ID: id, Key: id + ":" + stamp(s.Since), Retire: true,
			ProjectID: s.ProjectID, Project: s.Project, RowKey: s.Key, Session: s.TmuxName,
			Title: name + " idle " + common.Plural(n, "day"),
			Short: name + " idle " + strconv.Itoa(n) + " days",
			Line:  "p pauses it, conversation kept",
			When:  s.Since,
		})
		if n == 1 {
			out[len(out)-1].Short = name + " idle 1 day"
		}
	}
	return out
}
