package ui

import (
	"os"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// WrapText splits text into screen lines no wider than width.
func WrapText(text string, width int) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimRight((text), "\n"), "\n") {
		lines = append(lines, strings.Split(ansi.Wrap(l, max(1, width), ""), "\n")...)
	}
	return lines
}

// fitLines wraps each line to the width and keeps the first height lines.
func fitLines(lines []string, width, height int) string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(ansi.Wrap(l, max(1, width), ""), "\n")...)
	}
	if len(out) > height {
		out = out[:max(1, height)]
	}
	return strings.Join(out, "\n")
}

// RenderEmptyDetail is the right pane's text when nothing is selected.
func RenderEmptyDetail(text string, width, height int) string {
	return panelFit([]panelLine{{text, panelDim}}, width, height)
}

// clampView cuts text down to at most height lines of at most width columns.
// lipgloss.Place only pads, it never crops.
func clampView(s string, width, height int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "")
	}
	return strings.Join(lines, "\n")
}

// WordCut shortens text to at most width columns by cutting at a word break and
// ending in "…", so a sentence never stops in the middle of a word. A text
// with no space in it is cut where it must be.
func WordCut(text string, width int) string {
	text = OneLine(text)
	if ansi.StringWidth(text) <= width {
		return text
	}
	if width <= 1 {
		return ansi.Truncate(text, max(width, 0), "")
	}
	kept := ansi.Truncate(text, width-1, "")
	if !strings.HasPrefix(text[len(kept):], " ") { // the cut is inside a word: back up to the space before it
		if i := strings.LastIndex(kept, " "); i > 0 {
			kept = kept[:i]
		}
	}
	return strings.TrimRight(kept, " ,;:") + "…"
}

// SegmentCut shortens a name (a branch or an agent: "add-a-file-child-txt") to
// at most width columns by dropping whole segments from the middle, keeping the
// start and the end: "encoder-with…-sweep". A segment starts at a -, _, /, . or space
// (the mark stays with the segment after it), so no word is ever cut through. A
// name with no segment to drop is cut in the middle (MiddleCut).
func SegmentCut(name string, width int) string {
	name = OneLine(name)
	if ansi.StringWidth(name) <= width {
		return name
	}
	var parts []string
	start := 0
	for i, r := range name {
		if i > start && strings.ContainsRune("-_/. ", r) {
			parts = append(parts, name[start:i])
			start = i
		}
	}
	parts = append(parts, name[start:])
	budget := width - 1
	head, tail := 0, len(parts) // parts[:head] and parts[tail:] are kept
	hw, tw := 0, 0
	for grew := true; grew; {
		grew = false
		if head < tail-1 && hw+tw+ansi.StringWidth(parts[head]) <= budget {
			hw += ansi.StringWidth(parts[head])
			head++
			grew = true
		}
		if head < tail-1 && hw+tw+ansi.StringWidth(parts[tail-1]) <= budget {
			tw += ansi.StringWidth(parts[tail-1])
			tail--
			grew = true
		}
	}
	if head == 0 || tail == len(parts) || hw < 4 { // too little of the start left: a plain middle cut reads better
		return MiddleCut(name, width)
	}
	return strings.Join(parts[:head], "") + "…" + strings.Join(parts[tail:], "")
}

// PathCut shortens a folder path to at most width columns by dropping folders
// from the start, so the last folder name (the part that tells two projects
// apart) always stays: "…/s/t38-webapp". A last folder name that is itself too
// wide loses its own start.
func PathCut(path string, width int) string {
	path = OneLine(path)
	if ansi.StringWidth(path) <= width {
		return path
	}
	if width <= 1 {
		return ansi.Truncate(path, max(width, 0), "")
	}
	parts := strings.Split(path, "/")
	tail := ""
	for i := len(parts) - 1; i >= 0; i-- {
		next := parts[i]
		if tail != "" {
			next = parts[i] + "/" + tail
		}
		if ansi.StringWidth("…/"+next) > width {
			break
		}
		tail = next
	}
	if tail != "" {
		return "…/" + tail
	}
	last := parts[len(parts)-1]
	return "…" + ansi.TruncateLeft(last, ansi.StringWidth(last)-(width-1), "")
}

// WrapNote splits a notice that is too wide for the bottom line into at most
// maxLines lines, wrapped at spaces. A notice that fits is one line. Only when
// even that many lines are not enough is the last one cut, at a word with "…".
func WrapNote(msg string, width, maxLines int) []string {
	msg = ShortPaths(OneLine(msg))
	if width < 4 || ansi.StringWidth(" "+msg) <= width {
		return []string{msg}
	}
	if maxLines < 2 {
		return []string{WordCut(msg, width-2)}
	}
	lines := WrapText(wholeFlags(msg), width-2)
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, heldDash, "-")
	}
	if len(lines) > maxLines {
		rest := strings.Join(lines[maxLines-1:], " ")
		lines = append(lines[:maxLines-1], WordCut(rest+"…", width-2))
		if last := lines[maxLines-1]; !strings.HasSuffix(last, "…") {
			lines[maxLines-1] = last + "…"
		}
	}
	return lines
}

const heldDash = string(rune(0xE0FF))

var flagWord = regexp.MustCompile(`(^|[\s(])--?[A-Za-z][A-Za-z0-9-]*`)

func wholeFlags(msg string) string {
	return flagWord.ReplaceAllStringFunc(msg, func(w string) string { return strings.ReplaceAll(w, "-", heldDash) })
}

// WrapPrompt splits a y/n question into at most maxLines rows, wrapped at
// spaces, with folder paths written short. The question's own words and its y/n
// always show: when the question is too long for the rows, what follows the y/n
// is cut (at a word, with "…"), never the y/n itself.
func WrapPrompt(prompt string, width, maxLines int) []string {
	text := ShortPaths(OneLine(prompt))
	if width < 4 || ansi.StringWidth(" "+text) <= width {
		return []string{text}
	}
	if maxLines < 2 {
		return []string{WordCut(text, width-2)}
	}
	lines := WrapText(text, width-2)
	if len(lines) <= maxLines {
		return lines
	}
	if i := strings.Index(text, "y/n"); i >= 0 {
		if head := WrapText(text[:i+3], width-2); len(head) < maxLines {
			// Keep everything up to the y/n whole; the words after it get the rows that are left.
			prefix := head[:len(head)-1]
			all := WrapText(head[len(head)-1]+text[i+3:], width-2)
			room := maxLines - len(prefix)
			if len(all) <= room {
				return append(prefix, all...)
			}
			out := append(prefix, all[:room-1]...)
			return append(out, WordCut(strings.Join(all[room-1:], " ")+"…", width-2))
		}
	}
	rest := strings.Join(lines[maxLines-1:], " ")
	return append(lines[:maxLines-1], WordCut(rest+"…", width-2))
}

// longPathRe finds an absolute folder path inside a sentence: three or more
// segments, started by a space, a bracket or the start of the text (a web
// address has its slashes after a colon and is left alone).
var longPathRe = regexp.MustCompile(`(^|[\s(])(/[\w.@+~-]+(?:/[\w.@+~-]+){2,})`)

// ShortPaths writes a long folder path in a notice in its short form: the home
// folder as "~", and a path that is still long as "…/" and its last two parts
// (for a worktree, the project and the agent's folder name). A notice is one
// line for people to read, never a place for a 150-character temp path.
func ShortPaths(text string) string {
	if !strings.Contains(text, "/") {
		return text
	}
	home, _ := os.UserHomeDir()
	return longPathRe.ReplaceAllStringFunc(text, func(m string) string {
		p := strings.TrimLeft(m, " \t\n(")
		lead := m[:len(m)-len(p)]
		if home != "" && home != "/" && strings.HasPrefix(p, home+"/") {
			p = "~" + p[len(home):]
		}
		if len(p) > 40 {
			parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
			p = "…/" + strings.Join(parts[len(parts)-2:], "/")
		}
		return lead + p
	})
}
