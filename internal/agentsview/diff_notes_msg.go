package agentsview

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file writes the notes on a diff (diff_notes.go) as the one message the
// agent gets.
//
// The idea in plain words: the agent cannot see Arbor's screen, so each note
// says where it is (the file and the line numbers), shows the lines it is
// about, and then says what the person wrote. A Claude agent gets it as lines;
// a Codex agent gets one line, the way every reply to Codex goes.

// diffNote is one note on lines of a diff.
type diffNote struct {
	ID    int
	Path  string
	Mode  diffMode // the view it was written in
	Words string   // that view in words ("against the fork point (abc1234)")
	Lines []notedLine
	Text  string
	// Changed: a read of the diff since showed other code at these lines.
	// The note keeps the lines as they were when it was written.
	Changed bool
}

// notedLine is one line a note is about, as it was when the note was written.
type notedLine struct {
	Kind diffLineKind
	Old  int // its number in the old file (kept and removed lines)
	New  int // its number in the new file (kept and added lines)
	Text string
}

// How much of the lines a note shows: at most noteQuoteLines lines, each cut
// at noteQuoteRunes characters (codexQuoteRunes for Codex, whose message is
// one short line). A cut quote ends in "…"; the note itself is never cut.
const (
	noteQuoteLines  = 3
	noteQuoteRunes  = 200
	codexQuoteRunes = 80
)

// noteLimit is the most characters the message to an agent of program may
// have: what the reply box (and a held message) may send it.
func noteLimit(program string) int { return replyLimit(program, true) }

// first is where a note starts, for its place in the message: its first new
// number, else its first old one.
func (n *diffNote) first() int {
	for _, l := range n.Lines {
		if l.New > 0 {
			return l.New
		}
	}
	if len(n.Lines) > 0 {
		return n.Lines[0].Old
	}
	return 0
}

// sortedNotes is the notes in the order the message gives them: by file, then
// by line.
func sortedNotes(notes []*diffNote) []*diffNote {
	out := append([]*diffNote(nil), notes...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].first() < out[j].first()
	})
	return out
}

// noteWhere names the lines of a note: "line 41", "lines 50-55", "removed
// line 17 (old numbering)", or both kinds ("lines 50-55, and removed lines
// 48-49 (old numbering)"). New numbers are the file as it is now; a removed
// line has only the number it had in the old file.
func noteWhere(lines []notedLine) string {
	newLo, newHi, oldLo, oldHi := 0, 0, 0, 0
	for _, l := range lines {
		switch l.Kind {
		case lineCtx, lineAdd:
			if newLo == 0 || l.New < newLo {
				newLo = l.New
			}
			newHi = max(newHi, l.New)
		case lineDel:
			if oldLo == 0 || l.Old < oldLo {
				oldLo = l.Old
			}
			oldHi = max(oldHi, l.Old)
		case lineOther, lineHunk:
		}
	}
	span := func(word string, lo, hi int) string {
		if lo == hi {
			return word + " " + strconv.Itoa(lo)
		}
		return word + "s " + strconv.Itoa(lo) + "-" + strconv.Itoa(hi)
	}
	switch {
	case newLo > 0 && oldLo > 0:
		return span("line", newLo, newHi) + ", and removed " + span("line", oldLo, oldHi) + " (old numbering)"
	case oldLo > 0:
		return "removed " + span("line", oldLo, oldHi) + " (old numbering)"
	}
	return span("line", newLo, newHi)
}

// cutQuote cuts a quoted line at n characters, with "…" when it was longer.
func cutQuote(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// notesHeader is the message's first line, before its colon.
func notesHeader(notes []*diffNote) (head string, mixed bool) {
	count := "1 note"
	if len(notes) != 1 {
		count = strconv.Itoa(len(notes)) + " notes"
	}
	words := ""
	for i, n := range notes {
		if i == 0 {
			words = n.Words
		} else if n.Words != words {
			mixed = true
		}
	}
	if mixed || words == "" {
		return count + " on your changes, from Arbor's diff view", mixed
	}
	return count + " on your changes, from the diff " + words, false
}

// noteTextLines is a note's text as lines, spaces at their ends gone.
func noteTextLines(text string) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return lines
}

// composeNotes is the message that sends notes to an agent of program: lines
// for Claude, one line for Codex (composeCodexNotes).
//
// For Claude, each note is its number, the file and the lines, up to three of
// the lines as quoted (with the diff's own "+", "-" or " " before each), how
// many more there were, the note, and, when the code changed since it was
// written, a line that says so:
//
//	2 notes on your changes, from the diff against the fork point (abc1234):
//
//	1. internal/auth/login.go, line 41
//	   +     if user == nil {
//	   Note: check the nil case returns 404, not 500.
//
//	2. ...
func composeNotes(notes []*diffNote, program string) string {
	if program == tmuxdesk.ProgramCodex {
		return composeCodexNotes(notes)
	}
	notes = sortedNotes(notes)
	head, mixed := notesHeader(notes)
	var b strings.Builder
	b.WriteString(head + ":")
	for i, n := range notes {
		b.WriteString("\n\n" + strconv.Itoa(i+1) + ". " + n.Path + ", " + noteWhere(n.Lines))
		if mixed {
			b.WriteString(" (the diff " + n.Words + ")")
		}
		for j, l := range n.Lines {
			if j == noteQuoteLines {
				b.WriteString("\n   (" + moreLines(len(n.Lines)-noteQuoteLines) + " not quoted)")
				break
			}
			b.WriteString("\n   " + l.Kind.marker() + " " + cutQuote(l.Text, noteQuoteRunes))
		}
		for j, l := range noteTextLines(n.Text) {
			if j == 0 {
				b.WriteString("\n   Note: " + l)
			} else if l == "" {
				b.WriteString("\n")
			} else {
				b.WriteString("\n   " + l)
			}
		}
		if n.Changed {
			b.WriteString("\n   (The code here changed after this note was written; the lines above are as they were.)")
		}
	}
	return b.String()
}

// composeCodexNotes is the one line a Codex agent gets:
//
//	2 notes on your changes, from the diff against the fork point (abc1234): [1] a.go line 41: "if user == nil {" -- check the nil case. [2] ...
//
// Each quoted line loses its indent and is cut at codexQuoteRunes, the quotes
// are joined with " / ", and the note's line breaks become spaces.
func composeCodexNotes(notes []*diffNote) string {
	notes = sortedNotes(notes)
	head, mixed := notesHeader(notes)
	var b strings.Builder
	b.WriteString(head + ":")
	for i, n := range notes {
		fmt.Fprintf(&b, " [%d] %s %s", i+1, n.Path, noteWhere(n.Lines))
		if mixed {
			b.WriteString(" (the diff " + n.Words + ")")
		}
		var quotes []string
		for j, l := range n.Lines {
			if j == noteQuoteLines {
				break
			}
			quotes = append(quotes, strconv.Quote(cutQuote(strings.TrimSpace(l.Text), codexQuoteRunes)))
		}
		b.WriteString(": " + strings.Join(quotes, " / "))
		if more := len(n.Lines) - noteQuoteLines; more > 0 {
			b.WriteString(" (+" + moreLines(more) + ")")
		}
		var words []string
		for _, l := range noteTextLines(n.Text) {
			if l = strings.TrimSpace(l); l != "" {
				words = append(words, l)
			}
		}
		b.WriteString(" -- " + strings.Join(words, " "))
		if n.Changed {
			b.WriteString(" (changed since written)")
		}
	}
	return b.String()
}

// notesSize is how many characters the message is once cleaned the way the
// send cleans it (tmuxdesk.CleanMessage, CleanReply for Codex), and whether
// it fits whole: the cleaning cuts what is past the limit, and notes are never
// cut, so a message that would be cut does not fit.
func notesSize(text, program string) (n int, fits bool) {
	clean, cut := tmuxdesk.CleanMessage, false
	var cleaned string
	if program == tmuxdesk.ProgramCodex {
		clean = tmuxdesk.CleanReply
	}
	cleaned, cut = clean(text)
	return utf8.RuneCountInString(cleaned), !cut
}
