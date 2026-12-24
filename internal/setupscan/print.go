package setupscan

import (
	"bytes"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/programs"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// WriteOptions say how the checklist is printed.
type WriteOptions struct {
	DryRun  bool // --dry-run: the opening and closing lines say so
	Verbose bool // --verbose: each session's process id and how it was found
	// Asking: setup's question follows the checklist (a real terminal), so
	// the folders are numbered for it and nothing is said to be done yet.
	// Neither DryRun nor Asking: the input is not a terminal, so setup only
	// looked, and the last line says how to run it.
	Asking        bool
	CodexReviewOn bool
	// NotTerminal names the end that is not a terminal ("its input", "its
	// output") when setup does not ask; "" reads as "its input".
	NotTerminal string
	// Width wraps the lines at spaces to this many columns; 0 reads the
	// terminal's width from w, and no width leaves the lines as they are.
	Width int
}

func terminalWidth(w io.Writer) int {
	f, ok := w.(*os.File)
	if !ok {
		return 0
	}
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0
	}
	return int(ws.Col)
}

// wrapLines breaks every line wider than width at spaces, so a comma or a
// full stop stays with the word before it and no line starts with one. The
// spaces inside a line are kept as they are, so columns stay lined up. A
// continuation line is indented two columns more than its first line. A word
// wider than a line is broken after a "/" (a folder path). A last line of one
// short word takes the word before it down with it.
func wrapLines(text string, width int) string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if utf8.RuneCountInString(line) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, wrapOne(line, width)...)
	}
	return strings.Join(out, "\n") + "\n"
}

type wrapWord struct{ gap, text string }

func wrapOne(line string, width int) []string {
	body := strings.TrimLeft(line, " ")
	indent := line[:len(line)-len(body)]
	var words []wrapWord
	for len(body) > 0 {
		sp := len(body) - len(strings.TrimLeft(body, " "))
		gap := body[:sp]
		body = body[sp:]
		end := strings.IndexByte(body, ' ')
		if end < 0 {
			end = len(body)
		}
		words = append(words, wrapWord{gap, body[:end]})
		body = body[end:]
	}
	var lines [][]wrapWord
	var cur []wrapWord
	curW := utf8.RuneCountInString(indent)
	lineIndent := indent
	flush := func() {
		lines = append(lines, cur)
		cur = nil
		lineIndent = indent + "  "
		curW = utf8.RuneCountInString(lineIndent)
	}
	for _, w := range words {
		for utf8.RuneCountInString(w.text) > width-utf8.RuneCountInString(lineIndent) && strings.Contains(w.text[:len(w.text)-1], "/") {
			room := width - curW
			if len(cur) > 0 {
				room -= utf8.RuneCountInString(w.gap)
				if room < 12 {
					flush()
					w.gap = ""
					room = width - curW
				}
			}
			cut := strings.LastIndex(string([]rune(w.text)[:min(room, utf8.RuneCountInString(w.text))]), "/")
			if cut < 0 {
				cut = strings.Index(w.text, "/")
			}
			cur = append(cur, wrapWord{w.gap, w.text[:cut+1]})
			flush()
			w = wrapWord{"", w.text[cut+1:]}
		}
		gapW := utf8.RuneCountInString(w.gap)
		if len(cur) > 0 && curW+gapW+utf8.RuneCountInString(w.text) > width {
			flush()
			w.gap = ""
			gapW = 0
		} else if len(cur) == 0 {
			w.gap = ""
			gapW = 0
		}
		cur = append(cur, w)
		curW += gapW + utf8.RuneCountInString(w.text)
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	if n := len(lines); n >= 2 && len(lines[n-1]) == 1 && utf8.RuneCountInString(lines[n-1][0].text) <= 10 && len(lines[n-2]) >= 3 {
		prev := lines[n-2]
		moved := prev[len(prev)-1]
		lastLine := lines[n-1]
		w := utf8.RuneCountInString(indent+"  ") + utf8.RuneCountInString(moved.text) + 1 + utf8.RuneCountInString(lastLine[0].text)
		if w <= width {
			lines[n-2] = prev[:len(prev)-1]
			lines[n-1] = []wrapWord{{"", moved.text}, {" ", lastLine[0].text}}
		}
	}
	var res []string
	for i, l := range lines {
		s := indent
		if i > 0 {
			s += "  "
		}
		for _, w := range l {
			s += w.gap + w.text
		}
		res = append(res, s)
	}
	return res
}

func ClaudeFolderLine(r Report, home string) string {
	if r.ClaudeDir == "" || home == "" || sameDir(r.ClaudeDir, filepath.Join(home, ".claude")) {
		return ""
	}
	return "Claude Code's files are read from " + Tilde(r.ClaudeDir, home) + " (CLAUDE_CONFIG_DIR)."
}

// Write prints the checklist as plain text for a terminal: no colours, no
// cursor moves, so it reads the same in a pipe or a log. It is written for
// someone who has never used Arbor: no process ids or Claude Code file
// names unless Verbose asks for them. now dates the folders ("today", "3
// days ago").
func Write(w io.Writer, r Report, home string, now time.Time, opt WriteOptions) {
	if opt.Width == 0 {
		opt.Width = terminalWidth(w)
	}
	if opt.Width <= 0 {
		writeLines(w, r, home, now, opt)
		return
	}
	var b bytes.Buffer
	writeLines(&b, r, home, now, opt)
	io.WriteString(w, wrapLines(b.String(), opt.Width))
}

func CodexReviewLine(on bool) string {
	if on {
		return "Codex auto review is on: Codex reviews the pull requests the autopilot opens and posts a comment. Turn it off in Settings (Autopilot, Review autopilot PRs, Space)."
	}
	return "Codex auto review is off: when you turn it on in Settings (Autopilot, Review autopilot PRs, Space), Codex reviews the pull requests the autopilot opens and posts a comment."
}

func writeLines(w io.Writer, r Report, home string, now time.Time, opt WriteOptions) {
	dryRun := opt.DryRun
	p := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	p("Arbor setup: what Arbor found on this computer")
	switch {
	case dryRun:
		p("Dry run: this only looks. Nothing is changed.")
	case opt.Asking:
		p("Nothing is changed until you say yes at the end.")
	default:
		p("This only looks: setup asks before it changes anything, and %s is not a terminal.", notTerminalWords(opt.NotTerminal))
	}

	if line := ClaudeFolderLine(r, home); line != "" {
		p("%s", line)
	}

	p("")
	p("What Arbor needs")
	for _, q := range r.Requirements {
		word := "ok"
		switch q.Status {
		case Ready:
		case Missing:
			word = "missing"
		case Broken:
			word = "broken"
		}
		name := q.Name
		if q.Optional {
			name += " (optional)"
		}
		p("  %-8s %s: %s", word, name, q.Detail)
		if q.Fix != "" && q.Status != Ready {
			p("           fix: %s", q.Fix)
		}
	}

	p("")
	p("%s", CodexReviewLine(opt.CodexReviewOn))

	p("")
	p("%s", FoldersHeading(r))
	if len(r.Folders) == 0 {
		p("  none new")
	}
	for i, f := range r.Folders {
		fnum := ""
		if opt.Asking {
			fnum = fmt.Sprintf("%2d ", i+1) // folders come first in Items
		}
		p("  %s%s %s", fnum, Box(f.Tick), Tilde(f.Path, home))
		p("      %s", folderWords(f, home, now))
		p("      %s", AddWords(f))
	}
	if r.AlreadyProjects > 0 {
		p("  %s already Arbor's (a project, or inside one), left alone.", plural(r.AlreadyProjects, "folder is", "folders are"))
	}
	if r.Gone > 0 {
		p("  %s.", plural(r.Gone, "folder no longer exists", "folders no longer exist"))
	}
	if r.LeftOut > 0 {
		p("  %s left out: your home folder, or folders that can't be a project (inside .git, or Claude Code's or Arbor's own).", plural(r.LeftOut, "folder", "folders"))
	}
	if r.Unread > 0 {
		p("  %s of %d recent conversations did not say which folder they were in.", plural(r.Unread, "conversation", "conversations"), r.Transcripts)
	}
	p("  %s", programs.Without(programs.SetupScan))
	p("  Old conversations are only used to find these folders; they are not brought in.")
	if len(r.Folders) > 0 {
		p("  Adding a project only writes to Arbor's own folder (%s): nothing in the folder itself,", Tilde(r.ArborHome, home))
		p("  no CLAUDE.md, skill, setting, worktree or conversation is changed, and no session is touched.")
	}

	p("")
	nums := map[string]int{} // a numbered line's number, by what it stands for
	if opt.Asking {
		for i, it := range Items(r) {
			nums[itemKey(it)] = i + 1
		}
	}
	num := func(key string) string {
		if n, ok := nums[key]; ok {
			return fmt.Sprintf("%2d ", n)
		}
		return ""
	}
	var act []Session
	managed, waiting := 0, 0
	for _, s := range r.Sessions {
		taken := s.Why == TakenAlready // shown on its own line: setup did that
		switch {
		case s.Action == NothingToDo && !taken:
			managed++
		case s.Waiting:
			waiting++
		}
		if (s.Action != NothingToDo && !s.Waiting) || taken || opt.Verbose {
			act = append(act, s)
		}
	}
	p("%s", SessionsHeading(r, opt.Verbose))
	if len(act) > 0 && managed < len(r.Sessions) {
		p("  Setup never stops a session or types into it. An unticked session stays as it runs (one on Arbor's own tmux,")
		p("  in a folder you add, still shows up in Arbor's list, read only).")
	}
	for _, s := range act {
		box := ""
		if Tickable(s) {
			box = Box(false) + " "
		}
		p("  %s%s%s", num(sessionKey(s)), box, sessionHead(s, home))
		if opt.Verbose {
			p("      process %d, found %s", s.PID, foundWords(s.Found))
		}
		p("      %s", actionWords(s, home))
		if s.Action == MoveWhenQuit {
			p("      %s", carryWords(s.Carry))
		}
	}
	if managed > 0 && managed < len(r.Sessions) && !opt.Verbose {
		p("  %s already managed by Arbor.", plural(managed, "more session is", "more sessions are"))
	}
	if waiting > 0 && !opt.Verbose {
		p("  %s to move in already (below).", plural(waiting, "more session waits", "more sessions wait"))
	}

	if len(r.Pending) > 0 {
		p("")
		p("Sessions waiting to move in: %d (untick one to cancel it)", len(r.Pending))
		for _, m := range r.Pending {
			p("  %s%s %s", num(pendingKey(m)), Box(true), MoveLabel(m, home))
			p("      moves in once you quit it; asked %s, it expires %s", ago(m.Asked, now), until(m.Asked.Add(MoveExpiry), now))
			p("      %s", carryWords(m.Carry))
		}
	}

	if len(r.Dropped) > 0 {
		dropped := r.Dropped[:min(len(r.Dropped), maxDropped)] // as many as the file keeps
		p("")
		p("Moves dropped lately: %d (listed for %s; continue one yourself once it runs nowhere else)", len(dropped), days(DroppedKept))
		for _, d := range dropped {
			p("  %s, dropped %s: %s", MoveLabel(d.Move(), home), ago(d.At, now), printable(d.Why))
			p("      %s", HandResume(d.Move()))
		}
		p("  In a pane of Arbor's tmux, Arbor takes it over; anywhere else, run \"arbor setup\" again and tick it.")
	}

	if len(r.Problems) > 0 {
		p("")
		p("Could not read everything")
		for _, prob := range r.Problems {
			p("  %s", prob)
		}
	}

	switch {
	case dryRun:
		p("")
		p("Dry run: nothing was changed.")
	case opt.Asking: // the question follows
	default:
		p("")
		p("Nothing was changed: setup only changes something after you say yes, and %s is not a terminal.", notTerminalWords(opt.NotTerminal))
		p("Run \"arbor setup\" in a terminal to choose what to bring in (\"arbor setup --dry-run\" only looks).")
	}
}

// FoldersHeading is the checklist's line over the folders used lately: how
// many of them would become projects (the ticked ones). The first-run offer
// (cmd/arbor) says the same line.
func FoldersHeading(r Report) string {
	ticked := 0
	for _, f := range r.Folders {
		if f.Tick {
			ticked++
		}
	}
	return fmt.Sprintf("Folders you worked in over the last %d days: %s", RecentDays, plural(ticked, "would become a project", "would become projects"))
}

// SessionsHeading is the checklist's line over the Claude sessions running
// now. The first-run offer (cmd/arbor) says the same line.
func SessionsHeading(r Report, verbose bool) string {
	managed := 0
	for _, s := range r.Sessions {
		if s.Action == NothingToDo && s.Why != TakenAlready {
			managed++
		}
	}
	switch {
	case len(r.Sessions) == 0:
		return "Claude sessions running now: none"
	case managed == len(r.Sessions) && !verbose:
		return fmt.Sprintf("Claude sessions running now: %d, all managed by Arbor already", managed)
	}
	return fmt.Sprintf("Claude sessions running now: %d", len(r.Sessions))
}

// Box is a folder's tick box.
func Box(tick bool) string {
	if tick {
		return "[x]"
	}
	return "[ ]"
}

// AddWords is everything adding a folder as a project does
// (workspace.AddProject): it lists the folder on Arbor's list under the
// folder's own name, and copies an old .arbor/session.json in when there is
// one. Nothing else is written, and nothing in the folder.
func AddWords(f Folder) string {
	s := "adding it puts it on Arbor's list as project \"" + filepath.Base(f.Path) + "\""
	if f.ImportsOldSession {
		s += ", and copies its old Arbor session (.arbor/session.json) into Arbor's folder; the original stays"
	}
	return s
}

func whereWords(w Where) string {
	switch w {
	case ArborsOwn:
		return "Arbor already manages this one"
	case ArborServer:
		return "running in the tmux Arbor uses"
	case OtherTmux:
		return "running in a separate tmux"
	case TerminalTab:
		return "running in a terminal tab"
	}
	return "somewhere unknown"
}

func foundWords(f Found) string {
	switch f {
	case ByCard:
		return "by its Claude Code session file"
	case ByProcess:
		return "in the process list (it has no Claude Code session file)"
	}
	return "somehow"
}

// actionWords says what would happen to a session.
func actionWords(s Session, home string) string {
	into := ""
	switch {
	case s.Project.ID != "":
		into = ", in project " + s.Project.Name
	case s.Folder != "":
		into = ", in a new project for " + Tilde(s.Folder, home)
		if s.LikeOthersIn != "" {
			into += " (like your other projects in " + Tilde(s.LikeOthersIn, home) + ")"
		}
	}
	switch s.Action {
	case NothingToDo:
		if s.Why != "" && s.Project.Name != "" {
			return s.Why + " (project " + s.Project.Name + ")"
		}
		if s.Why != "" {
			return s.Why
		}
		if s.Project.Name != "" {
			return "nothing to do (project " + s.Project.Name + ")"
		}
		return "nothing to do"
	case AdoptInPlace:
		return "ticked: Arbor takes it over where it runs, with no restart" + into + " (at once when an Arbor window is open, else when one opens)"
	case MoveWhenQuit:
		if s.Waiting {
			return "waits to move in (see below)"
		}
		return "ticked: moves in when you quit it. Nothing happens to it while it runs; once its process has ended, an open Arbor window continues the same conversation (" + short(s.SessionID) + ") in Arbor's tmux, in the same folder" + into + joins(into)
	case CannotMove:
		return "can't be moved: " + s.Why
	}
	return ""
}

// MoveLabel names a waiting move: its name, when the user gave it one,
// its folder and its conversation.
func MoveLabel(m Move, home string) string {
	who := ""
	if m.Carry.Name != "" {
		who = "\"" + m.Carry.Name + "\" in "
	}
	return who + Tilde(m.Cwd, home) + " (conversation " + short(m.SessionID) + ")"
}

// joins says that a moved session becomes an agent of its project.
func joins(into string) string {
	if into == "" {
		return ""
	}
	return ", and joins it like an agent Arbor started (with Arbor's team and brief lines)"
}

// sessionHead is a session's folder and where it runs.
//
// Two sessions in one folder look alike, so the line starts with what tells
// them apart: the name the user gave it, else its conversation's short id.
func sessionHead(s Session, home string) string {
	return SessionLabel(s, home) + ", " + whereWords(s.Where)
}

// SessionLabel names a session as the checklist does: the name the user
// gave it, else its conversation's short id, and its folder.
func SessionLabel(s Session, home string) string {
	folder := "folder unknown"
	if s.Cwd != "" {
		folder = Tilde(s.Cwd, home)
	}
	switch {
	case s.Carry.Name != "":
		return "\"" + s.Carry.Name + "\" in " + folder
	case s.SessionID != "":
		return "conversation " + short(s.SessionID) + " in " + folder
	}
	return folder
}

// carryWords says what a move carries over from the old command line, and
// marks what is unknown: the model and the permission mode, and the name the
// user gave it. Never the raw flags, a prompt file or settings: those can
// hold paths and secrets; only how many other flags stay behind.
func carryWords(c Carry) string {
	if !c.Read {
		return "carries over: nothing, since its command line could not be read (model unknown, permission mode unknown); it starts with your own Claude defaults"
	}
	var parts []string
	switch {
	case !c.ModelKnown:
		parts = append(parts, "model unknown (not carried over: Claude's default)")
	case c.Model == "":
		parts = append(parts, "Claude's default model")
	default:
		parts = append(parts, "model "+c.Model)
	}
	switch {
	case c.PermissionKnown && c.Permission == "bypassPermissions":
		parts = append(parts, "permission mode not carried over: it skips every permission check now; moved in, it starts in your own Claude default mode")
	case c.PermissionKnown:
		parts = append(parts, permissionWords(c.Permission))
	default:
		parts = append(parts, "permission mode unknown (not carried over: it starts in your own Claude default mode)")
	}
	if c.Name != "" {
		parts = append(parts, "its name \""+c.Name+"\"")
	}
	s := "carries over: " + strings.Join(parts, ", ")
	if n := len(c.Left); n > 0 {
		// The flags' names only: their values can hold paths and secrets.
		label := "the flag "
		if n > 1 {
			label = "the flags "
		}
		s += "; not carried over: " + label + strings.Join(c.Left, ", ")
	}
	return s
}

// until is a time ahead in words ("in 6 days", "today").
func until(t, now time.Time) string {
	// Rounded up: right after asking, a 7-day move expires "in 7 days".
	days := int(math.Ceil(t.Sub(now).Hours() / 24))
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "tomorrow"
	}
	return fmt.Sprintf("in %d days", days)
}

// itemKey, sessionKey and pendingKey name a numbered line by what it stands
// for, so Write numbers each line as Items orders it.
func itemKey(it Item) string {
	switch it.Kind {
	case ItemFolder:
		return "folder|" + it.Folder.Path
	case ItemSession:
		return sessionKey(it.Session)
	case ItemPending:
		return pendingKey(it.Pending)
	}
	return ""
}

func sessionKey(s Session) string { return "session|" + Move{PID: s.PID, Start: s.Start}.key() }
func pendingKey(m Move) string    { return "pending|" + m.key() }

// permissionWords is a permission mode in plain words.
func permissionWords(mode string) string {
	switch mode {
	case "", "default":
		// No flag: Claude starts in the person's own default mode (from
		// their settings, which setup does not read), not always "ask".
		return "starts in your own Claude default mode"
	case "acceptEdits":
		return "accepts edits without asking"
	case "plan":
		return "plan mode (proposes changes, makes none)"
	case "auto":
		return "auto mode (decides itself what to ask about)"
	case "dontAsk":
		return "never asks (does only what is allowed)"
	case "manual":
		return "manual approval mode"
	case "bypassPermissions":
		return "skips every permission check"
	}
	return "permission mode " + mode
}

// folderWords is one line about a listed folder.
func folderWords(f Folder, home string, now time.Time) string {
	var parts []string
	switch {
	case f.LikeOthersIn != "":
		parts = append(parts, "git, like your other projects in "+Tilde(f.LikeOthersIn, home))
	case f.Git:
		parts = append(parts, "git")
	}
	if !f.LastUsed.IsZero() {
		parts = append(parts, "last used "+ago(f.LastUsed, now))
	}
	if f.Conversations > 0 {
		c := plural(f.Conversations, "conversation", "conversations")
		if f.Worktrees > 0 {
			c += fmt.Sprintf(" (%d in worktrees)", f.Worktrees)
		}
		parts = append(parts, c)
	}
	if f.Running > 0 {
		parts = append(parts, plural(f.Running, "session running now", "sessions running now"))
	}
	if !f.Tick {
		parts = append(parts, f.Why+", so not ticked")
	}
	return strings.Join(parts, ", ")
}

// ago is a date in words.
func ago(t, now time.Time) string {
	y1, m1, d1 := t.Local().Date()
	y2, m2, d2 := now.Local().Date()
	days := int(time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC).Sub(time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", days)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// short is the first part of a conversation id, enough to tell it apart.
func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// WriteApplied says what Apply did, and how to take it back.
func WriteApplied(w io.Writer, res Result, home, arborHome string) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	p("")
	for _, pr := range res.Added {
		p("  added    %s, as project %s", Tilde(pr.Path, home), pr.Name)
	}
	for _, pr := range res.Already {
		p("  left     %s: it is project %s already, so setup does not count it as its own", Tilde(pr.Path, home), pr.Name)
	}
	for _, f := range res.Failed {
		p("  failed   %s: %v", Tilde(f.Path, home), f.Err)
	}
	for _, warn := range res.Warnings {
		p("  note     %s", warn)
	}
	for _, d := range res.Adopted {
		p("  taken    %s: Arbor takes it over where it runs, with no restart, in project %s (at once when an Arbor window is open, else when one opens)", sessionHead(d.Session, home), d.Project.Name)
	}
	for _, d := range res.Moving {
		p("  waiting  %s: moves in when you quit it, into project %s", sessionHead(d.Session, home), d.Project.Name)
		p("           %s", carryWords(d.Session.Carry))
	}
	for _, f := range res.SessionFailed {
		p("  failed   %s: %v; nothing happens to it", sessionHead(f.Session, home), f.Err)
	}
	for _, m := range res.Cancelled {
		p("  cancelled %s: it will not move in", MoveLabel(m, home))
	}
	for _, m := range res.StillStarting {
		p("  moving   %s: an Arbor window is moving it in right now, so it could not be cancelled", MoveLabel(m, home))
	}
	sessions := len(res.Adopted)+len(res.Moving)+len(res.Cancelled) > 0
	if len(res.Added) == 0 && !sessions {
		p("No project was added.")
		return
	}
	if len(res.Added) > 0 {
		p("%s added. Only Arbor's own folder (%s) changed; setup noted what it added in %s.", plural(len(res.Added), "project", "projects"), Tilde(arborHome, home), RecordFile)
		p("\"arbor setup --undo\" takes the projects setup added off Arbor's list again.")
	} else {
		p("Only Arbor's own folder (%s) changed.", Tilde(arborHome, home))
	}
	if !sessions {
		return
	}
	if len(res.Moving) > 0 {
		p("Nothing happens to a waiting session while it runs. Once you quit it, an open Arbor window continues its")
		p("conversation in Arbor's tmux, in the same folder (the moves wait in %s, for up to %s).", MovesFile, days(MoveExpiry))
		p("If no Arbor window is open when you quit it, the move happens when one opens, from where you left it.")
		p("A conversation that runs somewhere else, or was continued somewhere else under a new id, is never moved:")
		p("Arbor drops the move and says why.")
	}
	p("\"arbor setup\" again lists what waits and lets you cancel it; \"arbor setup --undo\" cancels every waiting move.")
	p("Setup never stops a session or types into it.")
}

// WriteUndone says what Undo removed and what it kept.
func WriteUndone(w io.Writer, res UndoResult, home, arborHome string) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	if res.Nothing {
		p("Nothing to undo: arbor setup has not added any project, and no session waits to move in.")
		return
	}
	p("Arbor setup --undo: taking back the projects arbor setup added, and cancelling every waiting move")
	for _, m := range res.Cancelled {
		p("  cancelled %s: it will not move in", MoveLabel(m, home))
	}
	for _, m := range res.StillStarting {
		p("  moving   %s: an Arbor window is moving it in right now, so it could not be cancelled", MoveLabel(m, home))
	}
	for _, a := range res.Removed {
		p("  removed  %s (project %s) from Arbor's list", Tilde(a.Path, home), a.Name)
		p("           an Arbor window open now stops listing it; its saved data stays, and adding the folder again brings it back")
	}
	for _, a := range res.Kept {
		p("  kept     %s (project %s): you said no; \"arbor setup --undo\" asks again", Tilde(a.Path, home), a.Name)
	}
	for _, f := range res.Failed {
		p("  failed   %s (project %s): %v; it stays", Tilde(f.Project.Path, home), f.Project.Name, f.Err)
	}
	for _, a := range res.Gone {
		p("  gone     %s: off Arbor's list already", Tilde(a.Path, home))
	}
	for _, a := range res.NotSetups {
		p("  left     %s: it was removed and added again since, not by setup, so it stays", Tilde(a.Path, home))
	}
	if len(res.Removed) > 0 {
		p("Kept: each removed project's saved data (its agents' records and notes) stays in %s, under projects/<id>;", Tilde(arborHome, home))
		p("adding the folder again brings it back. The folders themselves and every running session were not touched.")
		p("An Arbor window that was started in one of these folders keeps working there; restart it to see the lists agree.")
	}
	p("Sessions that already moved in or were taken over stay as they are: undo never stops a session or takes it back out.")
	p("To stop one by hand, quit it in its own pane (/exit), or select it in Arbor and press w: it asks first, then stops")
	p("it and keeps its conversation.")
	if res.Left == 0 {
		p("Setup's record (%s) is gone: nothing is left to undo.", RecordFile)
	} else {
		p("Setup's record keeps %s for a later \"arbor setup --undo\".", plural(res.Left, "project", "projects"))
	}
}

// WriteUndoPlan lists what --undo would take back, for an input that is not
// a terminal (it changes nothing then).
func WriteUndoPlan(w io.Writer, rec Record, home, notTerminal string) {
	WriteUndoPlanAll(w, rec, nil, home, notTerminal)
}

// WriteUndoPlanAll is WriteUndoPlan with the pending moves --undo would
// cancel.
func WriteUndoPlanAll(w io.Writer, rec Record, moves []Move, home, notTerminal string) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	if len(rec.Added) == 0 && len(moves) == 0 {
		p("Nothing to undo: arbor setup has not added any project, and no session waits to move in.")
		return
	}
	if len(rec.Added) > 0 {
		p("arbor setup --undo would take these projects, which setup added, off Arbor's list:")
		for _, a := range rec.Added {
			p("  %s (project %s)", Tilde(a.Path, home), a.Name)
		}
	}
	if len(moves) > 0 {
		p("arbor setup --undo would cancel these waiting moves:")
		for _, m := range moves {
			p("  %s", MoveLabel(m, home))
		}
	}
	p("Nothing was changed: --undo asks before it removes a project that is in use, and %s is not a terminal.", notTerminalWords(notTerminal))
	p("Run \"arbor setup --undo\" in a terminal.")
}

// notTerminalWords is the end of setup that is not a terminal, in words.
func notTerminalWords(which string) string {
	if which == "" {
		return "its input"
	}
	return which
}
