package workspace

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	RulesFileName = "rules.md"
	MaxRules      = 64 * 1024
	RulesHeading  = "Rules for every agent (from Arbor's rules.md):"
)

type Rules struct {
	Text string
	Left string
}

func (r Rules) FirstLine() string {
	first, _, _ := strings.Cut(r.Text, "\n")
	return strings.TrimSpace(first)
}

func (r Rules) Lines() int {
	if r.Text == "" {
		return 0
	}
	return strings.Count(r.Text, "\n") + 1
}

func (w *Workspace) RulesPath() string { return RulesPathIn(w.home) }

func (w *Workspace) ReadRules() Rules { return ReadRulesIn(w.home) }

func RulesPathIn(home string) string { return filepath.Join(home, RulesFileName) }

func ReadRulesIn(home string) Rules {
	if home == "" {
		return Rules{}
	}
	path := RulesPathIn(home)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return Rules{}
	} else if err != nil {
		return leftOut("can't be read")
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return leftOut("can't be read")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return leftOut("can't be read")
	}
	if !inside(realHome, real) {
		return Rules{Left: "rules.md links outside Arbor's home, so it was left out"}
	}
	before, err := os.Lstat(real)
	if err != nil {
		return leftOut("can't be read")
	}
	if why := notPlain(before.Mode()); why != "" {
		return leftOut(why)
	}
	f, opened, err := OpenRegular(real)
	if err != nil {
		return leftOut("can't be read")
	}
	defer f.Close()
	if !os.SameFile(before, opened) {
		return leftOut("changed while Arbor read it")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxRules+1))
	switch {
	case err != nil:
		return leftOut("can't be read")
	case len(data) > MaxRules:
		return leftOut("is larger than 64 KiB")
	case !utf8.Valid(data):
		return leftOut("is not UTF-8 text")
	}
	return Rules{Text: cleanRules(string(data))}
}

func leftOut(why string) Rules {
	return Rules{Left: "rules.md " + why + ", so it was left out"}
}

func notPlain(mode fs.FileMode) string {
	switch {
	case mode.IsRegular():
		return ""
	case mode.IsDir():
		return "is a folder, not a file"
	case mode&fs.ModeNamedPipe != 0:
		return "is a named pipe, not a file"
	case mode&fs.ModeSocket != 0:
		return "is a socket, not a file"
	case mode&fs.ModeDevice != 0:
		return "is a device, not a file"
	}
	return "is not a plain file"
}

const byteOrderMark = "\xef\xbb\xbf"

func cleanRules(text string) string {
	text = strings.TrimPrefix(text, byteOrderMark)
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.TrimSpace(text)
	if first, rest, _ := strings.Cut(text, "\n"); strings.TrimSpace(first) == RulesHeading {
		text = strings.TrimSpace(rest)
	}
	return text
}

func inside(realHome, real string) bool {
	rel, err := filepath.Rel(realHome, real)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func withRules(rules, composed string) string {
	if rules == "" {
		return composed
	}
	text := RulesHeading + "\n" + rules + "\n"
	if strings.TrimSpace(composed) == "" {
		return text
	}
	return text + "\n" + composed
}

func WithRulesLeft(notice, name, left string) string {
	if left == "" {
		return notice
	}
	said := name + " started without your rules: " + left
	if now := strings.TrimRight(strings.TrimSpace(notice), "."); now != "" {
		return now + ". " + said
	}
	return said
}
