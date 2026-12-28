package ui

import (
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws the reply box (r on an agent).
//
// The idea in plain words: the box is a small editor of several lines, like
// the input box of Claude Code itself. Enter sends; Ctrl+J or Alt+Enter starts
// a new line. It grows with the text up to ReplyBoxRows lines and then
// scrolls, keeping the line with the cursor in sight. Bubbles' textarea does
// the editing (the keys, the cursor); the drawing is done here, so the box is
// only as tall as its text and wears the theme like every panel.

// ReplyBoxRows is the most lines of text the reply box shows; past that it
// scrolls.
const ReplyBoxRows = 8

// ReplyBoxLines is the most lines of text the editor keeps (bubbles'
// textarea has this limit of its own, and drops the lines past it).
const ReplyBoxLines = 10000

// replyPrompt is drawn before the box's first row; the rows after it are
// indented by as much.
const replyPrompt = "> "

const replyWrapsSize = 128 << 10

var replyNewLine = key.NewBinding(key.WithKeys("ctrl+j", "alt+enter"))

func EditsLine(k tea.KeyMsg) bool {
	return slices.Contains([]tea.KeyType{
		tea.KeyRunes, tea.KeySpace, tea.KeyBackspace, tea.KeyDelete, tea.KeyLeft, tea.KeyRight, tea.KeyUp, tea.KeyDown, tea.KeyHome, tea.KeyEnd,
		tea.KeyCtrlA, tea.KeyCtrlE, tea.KeyCtrlH, tea.KeyCtrlK, tea.KeyCtrlU, tea.KeyCtrlW,
	}, k.Type)
}

func EditsReply(k tea.KeyMsg) bool { return EditsLine(k) || key.Matches(k, replyNewLine) }

// NewReplyArea is the editor of the reply box: no prompt or line numbers of
// its own (RenderReplyBox draws those), no limits of its own (the caller caps
// the text in characters), a cursor that does not blink, and Ctrl+J and
// Alt+Enter as the keys for a new line (Enter is the caller's: it sends).
func NewReplyArea() textarea.Model {
	in := textarea.New()
	in.Prompt = ""
	in.ShowLineNumbers = false
	in.CharLimit = 0
	in.MaxHeight = 0
	in.MaxWidth = 0
	in.KeyMap.InsertNewline = replyNewLine
	in.Cursor.SetMode(cursor.CursorStatic)
	return in
}

func UpdateReplyArea(in *textarea.Model, msg tea.Msg) tea.Cmd {
	text := in.Value()
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyRunes {
		text += string(k.Runes)
	}
	in.MaxHeight = replyWraps(text, in.MaxHeight)
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	return cmd
}

func replyWraps(text string, kept int) int {
	lines, longest, size := 1, 0, 0
	for _, r := range text {
		if r == '\n' || r == '\r' {
			lines, size = lines+1, 0
			continue
		}
		size++
		longest = max(longest, size)
	}
	spare := min(max(replyWrapsSize/(longest+1), 16), 512)
	if kept >= lines+8 && kept <= lines+2*spare {
		return kept
	}
	return lines + spare
}

// ReplyAreaWidth is the width of the editor's text for a box drawn width
// columns wide: the prompt's room is left out.
func ReplyAreaWidth(width int) int { return max(1, width-len(replyPrompt)) }

// ReplyBox is the reply box's text and cursor, for RenderReplyBox.
type ReplyBox struct {
	Text string // the text; "\n" ends a line
	Row  int    // the cursor's line
	Col  int    // the cursor's character in that line (not its column)
	Top  int    // the first row shown last time (the box keeps its scroll)
}

// RenderReplyBox draws the box at width columns: its rows, at most
// ReplyBoxRows of them, scrolled so the cursor's row shows, the scroll to
// keep for the next draw (pass it back as Top), and how many rows the text
// has in all (the rows above top and below the last shown are out of sight). Lines wrap at spaces where
// they can, the way the editor wraps them, so Up and Down move by the rows
// drawn.
func RenderReplyBox(b ReplyBox, width int) (rows []string, top, total int) {
	w := ReplyAreaWidth(width)
	type row struct {
		text   []rune
		cursor int // the cursor's place in text, -1 when it is not on this row
	}
	var all []row
	at := 0
	for i, line := range strings.Split(b.Text, "\n") {
		wrapped := wrapReplyLine([]rune(line), w)
		ci, cc := -1, 0
		if i == b.Row {
			ci, cc = cursorIn(wrapped, b.Col)
		}
		for j, part := range wrapped {
			r := row{text: part, cursor: -1}
			if j == ci {
				r.cursor = cc
				at = len(all)
			}
			all = append(all, r)
		}
	}
	top = min(max(b.Top, 0), max(0, len(all)-ReplyBoxRows)) // never more empty rows than needed
	if at < top {
		top = at
	}
	if at >= top+ReplyBoxRows {
		top = at - ReplyBoxRows + 1
	}
	text, accent := panelText, panelAccent
	cur := lipgloss.NewStyle().Foreground(ThemeAccent).Background(ThemeBG).Reverse(true)
	for i := top; i < min(len(all), top+ReplyBoxRows); i++ {
		r := all[i]
		lead := strings.Repeat(" ", len(replyPrompt))
		if i == 0 {
			lead = replyPrompt
		}
		var s strings.Builder
		s.WriteString(accent.Render(lead))
		if r.cursor < 0 {
			s.WriteString(text.Render(strings.TrimRight(string(r.text), " ")))
		} else {
			before, under, after := string(r.text[:r.cursor]), " ", ""
			if r.cursor < len(r.text) {
				under, after = string(r.text[r.cursor]), strings.TrimRight(string(r.text[r.cursor+1:]), " ")
			}
			s.WriteString(text.Render(before))
			s.WriteString(cur.Render(under))
			s.WriteString(text.Render(after))
		}
		rows = append(rows, ansi.Truncate(s.String(), width, ""))
	}
	return rows, top, len(all)
}

// cursorIn finds the cursor (its character col in the line) among a line's
// wrapped rows: the row and the place in it. At the very end of a full row
// it is at the start of the next one, as the editor puts it.
func cursorIn(rows [][]rune, col int) (int, int) {
	n := 0
	for i, r := range rows {
		if n+len(r) == col && i+1 < len(rows) {
			return i + 1, 0
		}
		if n+len(r) >= col {
			return i, max(0, col-n)
		}
		n += len(r)
	}
	last := len(rows) - 1
	return last, len(rows[last])
}

// wrapReplyLine cuts one line into rows of at most width columns, at spaces
// where it can. It is the wrap of bubbles' textarea (MIT licence), so the
// rows are the ones its Up and Down move between: every row keeps the spaces
// that ended it, and the last row gets one more space, where the cursor sits
// after the last character.
func wrapReplyLine(runes []rune, width int) [][]rune {
	var (
		lines  = [][]rune{{}}
		word   []rune
		row    int
		spaces int
	)
	strWidth := func(r []rune) int { return ansi.StringWidth(string(r)) }
	for _, r := range runes {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word = append(word, r)
		}
		if spaces > 0 {
			if strWidth(lines[row])+strWidth(word)+spaces > width {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			lines[row] = append(lines[row], []rune(strings.Repeat(" ", spaces))...)
			spaces, word = 0, nil
		} else if len(word) > 0 {
			last := ansi.StringWidth(string(word[len(word)-1]))
			if strWidth(word)+last > width {
				if len(lines[row]) > 0 {
					row++
					lines = append(lines, []rune{})
				}
				lines[row] = append(lines[row], word...)
				word = nil
			}
		}
	}
	if strWidth(lines[row])+strWidth(word)+spaces >= width {
		lines = append(lines, []rune{})
		lines[row+1] = append(lines[row+1], word...)
		lines[row+1] = append(lines[row+1], []rune(strings.Repeat(" ", spaces+1))...)
	} else {
		lines[row] = append(lines[row], word...)
		lines[row] = append(lines[row], []rune(strings.Repeat(" ", spaces+1))...)
	}
	return lines
}
