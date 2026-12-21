package agentsview

import (
	"strconv"
	"strings"
)

// This file reads the diff the right pane shows (agents_diff.go) line by
// line, so a note can name the lines it is about (diff_notes.go).
//
// The idea in plain words: a unified diff is a list of files, each with
// "hunks" that start with "@@ -12,5 +12,7 @@". Inside a hunk every line is
// one of three kinds: kept (" "), added ("+") or removed ("-"), and the
// numbers in the hunk's header say where it starts in the old and the new
// file. Counting from there gives every line its number. The counts in the
// header also say where the hunk ends, so a removed line that itself starts
// with "--" is never taken for a file's header.

// diffLineKind is what one line of the diff is.
type diffLineKind int

const (
	lineOther diffLineKind = iota // a file's header, "\ No newline at end of file", a binary note
	lineHunk                      // "@@ -a,b +c,d @@"
	lineCtx                       // a line kept as it was (in both files)
	lineAdd                       // an added line (the new file only)
	lineDel                       // a removed line (the old file only)
)

// content reports whether a note can be about this kind of line.
func (k diffLineKind) content() bool { return k == lineCtx || k == lineAdd || k == lineDel }

// marker is the character the diff puts before a line of this kind.
func (k diffLineKind) marker() string {
	switch k {
	case lineAdd:
		return "+"
	case lineDel:
		return "-"
	case lineCtx:
		return " "
	case lineOther, lineHunk:
	}
	return ""
}

// diffLine is one line of the diff.
type diffLine struct {
	Kind diffLineKind
	Path string // the file it belongs to: its new path, or its old one for a removed file
	Old  int    // its number in the old file (kept and removed lines), else 0
	New  int    // its number in the new file (kept and added lines), else 0
	Hunk int    // which hunk of the whole diff it is in (from 1), 0 outside one
	Text string // the line without its marker
}

// diffLinesOf splits a diff the way the pane draws it (ui.DrawDiffPane: the
// last line breaks trimmed, then one entry per line) and reads every line.
func diffLinesOf(text string) []diffLine {
	raw := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := make([]diffLine, len(raw))
	var (
		path, oldPath    string
		oldN, newN       int // the next numbers in the hunk
		oldLeft, newLeft int // what the hunk's header says is left of it
		hunk, hunks      int
	)
	for i, l := range raw {
		in := hunk > 0 && (oldLeft > 0 || newLeft > 0)
		switch {
		case in && strings.HasPrefix(l, " "), in && l == "":
			// git writes a kept empty line as " "; a diff whose trailing
			// spaces were lost has "" there
			out[i] = diffLine{Kind: lineCtx, Path: path, Old: oldN, New: newN, Hunk: hunk, Text: strings.TrimPrefix(l, " ")}
			oldN, newN, oldLeft, newLeft = oldN+1, newN+1, oldLeft-1, newLeft-1
		case in && strings.HasPrefix(l, "+"):
			out[i] = diffLine{Kind: lineAdd, Path: path, New: newN, Hunk: hunk, Text: l[1:]}
			newN, newLeft = newN+1, newLeft-1
		case in && strings.HasPrefix(l, "-"):
			out[i] = diffLine{Kind: lineDel, Path: path, Old: oldN, Hunk: hunk, Text: l[1:]}
			oldN, oldLeft = oldN+1, oldLeft-1
		case strings.HasPrefix(l, "\\"): // "\ No newline at end of file" belongs to the hunk
			out[i] = diffLine{Kind: lineOther, Path: path, Hunk: hunk}
		case strings.HasPrefix(l, "@@"):
			o, ol, n, nl, ok := hunkHeader(l)
			if !ok {
				hunk = 0
				out[i] = diffLine{Kind: lineOther, Path: path}
				continue
			}
			hunks++
			hunk = hunks
			oldN, oldLeft, newN, newLeft = o, ol, n, nl
			out[i] = diffLine{Kind: lineHunk, Path: path, Hunk: hunk}
		case strings.HasPrefix(l, "diff --git "):
			hunk, oldPath = 0, ""
			path = gitHeaderPath(l)
			out[i] = diffLine{Kind: lineOther, Path: path}
		case strings.HasPrefix(l, "--- "):
			hunk = 0
			if p := diffSidePath(l[4:], "a/"); p != "" {
				oldPath, path = p, p
			}
			out[i] = diffLine{Kind: lineOther, Path: path}
		case strings.HasPrefix(l, "+++ "):
			hunk = 0
			if p := diffSidePath(l[4:], "b/"); p != "" {
				path = p
			} else if oldPath != "" {
				path = oldPath // a removed file: its old path
			}
			out[i] = diffLine{Kind: lineOther, Path: path}
		default:
			hunk = 0
			out[i] = diffLine{Kind: lineOther, Path: path}
		}
	}
	return out
}

// hunkHeader reads "@@ -o[,ol] +n[,nl] @@": where the hunk starts in the old
// and the new file and how many lines of each it has.
func hunkHeader(l string) (o, ol, n, nl int, ok bool) {
	rest, found := strings.CutPrefix(l, "@@ -")
	if !found {
		return 0, 0, 0, 0, false
	}
	oldPart, rest, found := strings.Cut(rest, " +")
	if !found {
		return 0, 0, 0, 0, false
	}
	newPart, _, found := strings.Cut(rest, " @@")
	if !found {
		return 0, 0, 0, 0, false
	}
	o, ol, ok1 := hunkRange(oldPart)
	n, nl, ok2 := hunkRange(newPart)
	return o, ol, n, nl, ok1 && ok2
}

// hunkRange reads "start[,count]" (count 1 when left out).
func hunkRange(s string) (start, count int, ok bool) {
	a, b, comma := strings.Cut(s, ",")
	start, err := strconv.Atoi(a)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	count = 1
	if comma {
		if count, err = strconv.Atoi(b); err != nil || count < 0 {
			return 0, 0, false
		}
	}
	return start, count, true
}

// diffSidePath is the path on a "--- " or "+++ " line, without git's "a/" or
// "b/" and the tab git adds after a path with a space; "" for /dev/null. A
// path git quoted (it has unusual characters) is read back from its quotes.
func diffSidePath(s, prefix string) string {
	s = strings.TrimSuffix(s, "\t")
	if s == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(s, "\"") {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	}
	return strings.TrimPrefix(s, prefix)
}

// gitHeaderPath is the new path of "diff --git a/x b/x" (the "--- " and "+++ "
// lines that follow say it better, when there are any).
func gitHeaderPath(l string) string {
	rest := strings.TrimPrefix(l, "diff --git ")
	if i := strings.LastIndex(rest, " b/"); i >= 0 {
		return rest[i+3:]
	}
	return rest
}
