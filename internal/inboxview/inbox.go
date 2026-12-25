// Package inboxview is the inbox, Arbor's second main view beside the agent
// list (Tab switches between them).
//
// The idea in plain words: the agent list shows every agent, and the owner had
// to walk it (and remember which pull requests are open) to find what waits on
// them. The inbox is only that: everything that waits on the owner, across
// every project, in one list, in three groups:
//
//	needs you       the local agents the list counts as needing you (the app
//	                hands them in; this package never decides who needs you)
//	requests        what a project's lead asked the owner for: a specialist,
//	                or a new identity (requests.go)
//	pull requests   the open pull requests of each project's GitHub repository
//	                (read with gh in the background, prs.go)
//	flags           an autopilot run that stopped or paused, Codex's questions
//	                about a lead's decisions (flags.go), and specialists idle
//	                for days (requests.go)
//
// The owner acts on an item in place; the app wires the keys (Enter, r, A, o,
// x) to the same code the list uses. This package holds the inbox's state,
// orders and draws its rows, and reads the pull requests and the flags. It
// writes nothing: the one file of the inbox, the dismissed keys, is written
// through internal/workspace.
package inboxview

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Kind is which group an item belongs to.
type Kind int

// The kinds, in the order the groups are drawn.
const (
	KindNeeds   Kind = iota // an agent that needs you
	KindRequest             // a lead's request: a specialist, or a new identity
	KindPR                  // an open pull request
	KindFlag                // a stopped autopilot, a Codex question
)

// Item is one line of the inbox.
type Item struct {
	Kind Kind
	// ID names the item while it lives, so the cursor stays on it when the
	// list changes under it ("agent:<row key>", "pr:<repo>#<n>",
	// "autopilot:<run>").
	ID string
	// Key is what x writes to the dismiss file: the ID plus what makes the
	// item new (the failure's time, the newest comment), so a new failure or a
	// new comment is a new key and shows again. "" for an agent that needs
	// you: those can't be dismissed, they leave when the agent stops needing
	// you.
	Key       string
	ProjectID string
	Project   string // the project's name, drawn at the right
	Title     string // the agent's name, "owner/repo#12 title", "autopilot · name"
	// Short is the name the main line starts with ("needy", "o/web#12",
	// "autopilot"); "" is Title. Detail is the short form the dim line says
	// (the pull request's title or the agent's name).
	Short, Detail string
	Machine       string
	Line          string    // the question, the newest comment's first line, the reason
	When          time.Time // newest first inside a group; zero sorts last
	// Letter is the agent's label on a needs-you item (the key that shows it).
	Letter string
	// RowKey is the Agents row key of a needs-you item's agent.
	RowKey string
	// Session is the tmux session of a flag's agent ("" for none): Enter shows
	// the agent that runs in it.
	Session string
	// URL, Repo and Number are a pull request's: the address gh gave (o opens
	// it), owner/name and the number.
	URL    string
	Repo   string
	Number int
	// RequestID is a request's id (KindRequest), and Retire marks a flag for
	// an idle specialist (RowKey is its row).
	RequestID string
	Retire    bool
	Program   string
	Waiting   bool
	Proven    bool
	// Hash is a request's snapshot hash (workspace.RequestSnapshot): what the
	// owner was shown, which y passes on.
	Hash string
	// Body is the longer text Enter shows for a flag that has one (Codex's
	// answer about a lead's decisions); "" for the others.
	Body string
	// RequestKind is a request's kind (workspace.RequestSpecialist or
	// workspace.RequestCraft).
	RequestKind string
}

// Dismissable reports whether x may put the item away.
func (it Item) Dismissable() bool { return it.Kind != KindNeeds && it.Key != "" }

// ---- the state ----

// The poll's limits. The pull requests are read at most every PollEvery in
// the background, and once on opening the inbox when the last read is older
// than OpenPollAfter. The flags are small local files, read at most every
// FlagsEvery (and on opening).
const (
	PollEvery     = 5 * time.Minute
	OpenPollAfter = time.Minute
	FlagsEvery    = 10 * time.Second
)

// State is the inbox's memory. It is never saved (the dismissed keys are, by
// the app, through internal/workspace).
type State struct {
	// Open is true while the inbox fills the left side in place of the list.
	Open bool
	// cursor is the ID of the selected item ("" for the first).
	cursor string

	// PRs is the last pull request read; polling is true while one runs and
	// polledAt is when the last one started (successful or not: the limit
	// counts the attempt).
	PRs      PRResult
	polling  bool
	polledAt time.Time
	// goodAt is when the last read that reached GitHub ended (zero: none
	// yet), said beside NoteUnreachable.
	goodAt time.Time

	// Flags is the last flags read, FlagsNote what went wrong in it ("" for
	// nothing); flagsBusy while one runs, flagsAt when the last one started.
	Flags     []Item
	FlagsNote string
	flagsBusy bool
	flagsRead bool
	flagsAt   time.Time

	// Requests is the last requests read (it runs with the flags read).
	Requests []Item

	// Dismissed is the dismiss file's keys (nil until the app has read it).
	Dismissed map[string]bool

	// since is when each needs-you agent (by row key) was first seen needing
	// you, so the newest comes first; an agent that stops needing you is
	// forgotten.
	since map[string]time.Time
}

// PRDue reports whether a pull request read may start now: none is running,
// and the last one started at least PollEvery ago (OpenPollAfter when the
// inbox is being opened).
func (s *State) PRDue(now time.Time, opening bool) bool {
	if s.polling {
		return false
	}
	if s.polledAt.IsZero() {
		return true
	}
	wait := PollEvery
	if opening {
		wait = OpenPollAfter
	}
	return now.Sub(s.polledAt) >= wait
}

// StartPR marks a pull request read as started at now.
func (s *State) StartPR(now time.Time) { s.polling, s.polledAt = true, now }

// PRsPolling reports whether a pull request read is running.
func (s *State) PRsPolling() bool { return s.polling }

// TakePRs takes the answer of a pull request read.
// A read that could not reach GitHub keeps what the last good read found.
func (s *State) TakePRs(r PRResult) {
	s.polling = false
	if r.Failed {
		r.PRs = s.PRs.PRs
		if r.Repos == nil {
			r.Repos = s.PRs.Repos
		}
		r.Unsure, r.Full = s.PRs.Unsure, s.PRs.Full
		r.Flow, r.Merged, r.MergedFull, r.MergedUnknown = s.PRs.Flow, s.PRs.Merged, s.PRs.MergedFull, s.PRs.MergedUnknown
	} else if r.Note != NoteNoGH && r.Note != NoteNotLogged {
		s.goodAt = r.At
	}
	s.PRs = r
}

// PRGoodAt is when the last pull request read that reached GitHub ended
// (zero: none yet). The Pipeline page says how old the pull requests it
// shows are when a later read could not reach GitHub.
func (s *State) PRGoodAt() time.Time { return s.goodAt }

// FlagsDue reports whether a flags read may start now.
func (s *State) FlagsDue(now time.Time, opening bool) bool {
	if s.flagsBusy {
		return false
	}
	return opening || s.flagsAt.IsZero() || now.Sub(s.flagsAt) >= FlagsEvery
}

// StartFlags marks a flags read as started at now.
func (s *State) StartFlags(now time.Time) { s.flagsBusy, s.flagsAt = true, now }

// TakeFlags takes the answer of a flags read.
func (s *State) TakeFlags(items []Item, note string) {
	s.flagsBusy, s.flagsRead = false, true
	s.Flags, s.FlagsNote = items, note
}

func (s *State) FirstReadRunning() bool {
	return s.polling && s.PRs.At.IsZero() || s.flagsBusy && !s.flagsRead
}

// TakeRequests takes the requests read with the flags.
func (s *State) TakeRequests(items []Item) { s.Requests = items }

// Undismiss forgets a dismiss whose write failed: the item shows again.
func (s *State) Undismiss(key string) { delete(s.Dismissed, key) }

// Dismiss remembers a dismissed key in memory (the app writes the file).
func (s *State) Dismiss(key string) {
	if s.Dismissed == nil {
		s.Dismissed = map[string]bool{}
	}
	s.Dismissed[key] = true
}

// SeeNeeds records which agents need you now (by row key): a new one is
// stamped now, one that no longer needs you is forgotten.
func (s *State) SeeNeeds(keys []string, now time.Time) {
	next := map[string]time.Time{}
	for _, k := range keys {
		if at, ok := s.since[k]; ok {
			next[k] = at
		} else {
			next[k] = now
		}
	}
	s.since = next
}

// NeedsSince is when the agent with this row key was first seen needing you
// (zero when it was not seen yet).
func (s *State) NeedsSince(key string) time.Time { return s.since[key] }

// ---- the list ----

// Items is the whole inbox in display order: the groups in Kind order, each
// newest first, without what was dismissed. needs are the agents that need
// you, as the app found them; retire are the idle specialists' flags, which
// the app works out from the list (RetireFlags).
func (s *State) Items(needs []Item, retire ...Item) []Item {
	var out []Item
	add := func(items []Item) {
		group := make([]Item, 0, len(items))
		for _, it := range items {
			if it.Dismissable() && s.Dismissed[it.Key] {
				continue
			}
			group = append(group, it)
		}
		sort.SliceStable(group, func(i, j int) bool {
			a, b := group[i].When, group[j].When
			if a.IsZero() != b.IsZero() {
				return !a.IsZero()
			}
			return a.After(b)
		})
		out = append(out, group...)
	}
	add(needs)
	add(s.Requests)
	add(s.PRs.Items())
	add(append(append([]Item{}, s.Flags...), retire...))
	return out
}

// Selected is the item under the cursor: the one with the cursor's ID, or the
// first when that one is gone.
func (s *State) Selected(items []Item) (Item, bool) {
	if i := s.index(items); i >= 0 {
		return items[i], true
	}
	return Item{}, false
}

// index is the cursor's position in items, -1 for an empty inbox.
func (s *State) index(items []Item) int {
	if len(items) == 0 {
		return -1
	}
	for i, it := range items {
		if it.ID == s.cursor {
			return i
		}
	}
	return 0
}

// Cursor is the cursor's position in items (-1 for an empty inbox), for the
// vim motions.
func (s *State) Cursor(items []Item) int { return s.index(items) }

// Move moves the cursor by delta items, stopping at the ends.
func (s *State) Move(items []Item, delta int) {
	i := s.index(items)
	if i < 0 {
		return
	}
	s.cursor = items[min(max(i+delta, 0), len(items)-1)].ID
}

// Jump puts the cursor on the n-th item.
func (s *State) Jump(items []Item, n int) {
	if n >= 0 && n < len(items) {
		s.cursor = items[n].ID
	}
}

// Point puts the cursor on the item with this ID (whether it is listed or
// not: it may be listed by the next read).
func (s *State) Point(id string) { s.cursor = id }

// ---- drawing ----

// groupTitles are the groups' headings.
var groupTitles = map[Kind]string{KindNeeds: "needs you", KindRequest: "requests", KindPR: "pull requests", KindFlag: "flags"}

// Rows turns the items into the list's rows: each group's heading with its
// count, its items, and a dim note for an empty group or a pull request read
// that could not be made. now ages the items; width is the list's inner
// width.
//
// An item is one main line, its short name (the agent, the project and
// number) and then its text (the question, the reason, a pull request's
// title), cut at its end only; then a dim line with the item's short form
// (the task's title) and its project when that fits (shortened otherwise),
// and how long ago. A pull request's dim line is its newest comment's first
// line and how long ago, with no project (the main line leads with it).
func (s *State) Rows(items []Item, now time.Time, width int) []ui.OneRow {
	sel, haveSel := s.Selected(items)
	lw := 1
	for _, it := range items {
		lw = max(lw, ansi.StringWidth(ui.OneLine(it.Letter)))
	}
	var rows []ui.OneRow
	for _, kind := range []Kind{KindNeeds, KindRequest, KindPR, KindFlag} {
		var group []Item
		for _, it := range items {
			if it.Kind == kind {
				group = append(group, it)
			}
		}
		if kind == KindRequest && len(group) == 0 {
			continue // the group shows only while a lead's request waits
		}
		if len(rows) > 0 {
			rows = append(rows, ui.OneRow{Kind: ui.OneBlank})
		}
		head := ui.OneRow{Kind: ui.OneProject, Name: groupTitles[kind] + " · " + strconv.Itoa(len(group))}
		if kind == KindNeeds && len(group) > 0 {
			head.Kind = ui.OneNeedsHead
		}
		rows = append(rows, head)
		for _, note := range s.groupNotes(kind, len(group), now) {
			rows = append(rows, ui.OneRow{Kind: ui.OneNote, Name: note, Depth: 1})
		}
		for _, it := range group {
			age := Age(now, it.When)
			row := ui.OneRow{
				Kind: ui.OneAgent, Letter: it.Letter,
				Name:     mainLine(it, width-lw-6),
				Catch:    dimLine(it, width-4-lw-1-ageWidth(age)),
				CatchAge: age,
				Selected: haveSel && it.ID == sel.ID,
			}
			if it.Kind == KindPR && row.Catch == "" {
				// no comment: the dim line is just the age (the list draws a
				// dim line only when it has text)
				row.Catch, row.CatchAge = age, ""
			}
			switch it.Kind { // the dot's colour; the group's heading says what it is
			case KindNeeds, KindFlag, KindRequest:
				row.Class = ui.OneNeedsYou
			case KindPR:
				row.Class = ui.OneWorking
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// ageWidth is what " · 5m" takes on the dim line.
func ageWidth(age string) int {
	if age == "" {
		return 0
	}
	return ansi.StringWidth(" · " + age)
}

// short is an item's short name ("needy", "o/web#9", "autopilot"), its Title
// when it has none.
func (it Item) short() string {
	if it.Machine != "" {
		return it.Title + " on " + it.Machine
	}
	if it.Short != "" {
		return it.Short
	}
	return it.Title
}

// text is what an item's main line says after its short name: its line, or
// its short form when it has no line. A pull request's is its title.
func (it Item) text() string {
	if it.Kind == KindPR {
		return it.Detail // the title; the comment is on the dim line
	}
	if it.Line != "" {
		return it.Line
	}
	return it.Detail
}

// mainLine is the short name and the text in room columns, cut at the end
// (so the list never cuts it from the middle).
func mainLine(it Item, room int) string {
	line := ui.OneLine(it.short())
	if t := ui.OneLine(it.text()); t != "" {
		line += " · " + t
	}
	return ansi.Truncate(line, max(1, room), "…")
}

// dimLine is the short form (when the main line did not already say it) and
// the project, in room columns: the project only after the short form, and
// shortened before the short form is. A pull request's is its comment.
func dimLine(it Item, room int) string {
	if it.Kind == KindPR { // the newest comment's first line; the project leads the main line
		return ansi.Truncate(ui.OneLine(it.Line), max(0, room), "…")
	}
	detail := ui.OneLine(it.Detail)
	if it.Line == "" {
		detail = "" // the main line says it
	}
	project := ui.OneLine(it.Project)
	switch {
	case detail == "":
		return ansi.Truncate(project, max(0, room), "…")
	case project == "":
		return detail
	}
	left := room - ansi.StringWidth(detail) - 3
	if left >= min(4, ansi.StringWidth(project)) {
		return detail + " · " + ansi.Truncate(project, left, "…")
	}
	return detail
}

// groupNotes are the dim lines under a group's heading: why the pull requests
// are not shown, what went wrong reading the flags, or that the group is
// empty.
func (s *State) groupNotes(kind Kind, n int, now time.Time) []string {
	var notes []string
	switch kind {
	case KindPR:
		switch {
		case s.PRs.Failed && !s.goodAt.IsZero():
			age := Age(now, s.goodAt)
			if age != "now" {
				age += " ago"
			}
			notes = append(notes, s.PRs.Note+"; last good read "+age)
		case s.PRs.Failed:
			notes = append(notes, s.PRs.Note+"; no good read yet")
		case s.PRs.Note != "":
			notes = append(notes, s.PRs.Note)
		case s.PRs.At.IsZero() && s.polling:
			notes = append(notes, "looking…")
		case s.PRs.At.IsZero():
			notes = append(notes, "not read yet")
		}
	case KindFlag:
		if s.FlagsNote != "" {
			notes = append(notes, s.FlagsNote)
		}
	case KindNeeds, KindRequest:
		// nothing to explain: the agents are in memory, the requests are small local files
	}
	if n == 0 && len(notes) == 0 {
		notes = append(notes, "nothing waiting")
	}
	return notes
}

// Count is how many items the inbox holds (the number the border shows).
func Count(items []Item) int { return len(items) }

// CountText is the border's word for the count: "inbox 3".
func CountText(n int) string { return "inbox " + strconv.Itoa(n) }

// Age is how long ago at was, short ("now", "5m", "3h", "2d"); "" for a zero
// time.
func Age(now, at time.Time) string {
	if at.IsZero() {
		return ""
	}
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

// LastLine is the last line of a text that says something, cleaned to one
// line of at most limit characters: where an agent's question usually is.
func LastLine(text string, limit int) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := common.CleanLine(lines[i], limit); strings.TrimSpace(l) != "" {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// FirstLine is the first line of a text that says something, cleaned the same
// way: the start of a pull request comment.
func FirstLine(text string, limit int) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(common.CleanLine(l, limit)); l != "" {
			return l
		}
	}
	return ""
}
