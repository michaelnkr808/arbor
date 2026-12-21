package common

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/ui"
)

const BurstGap = 25 * time.Millisecond

const AnswerHold = 300 * time.Millisecond

// CleanLine makes text safe for one line of the log or a list row. The
// cleaning itself is ui.OneLine (the same one that cleans text drawn from the
// model); this only adds the cap of limit characters.
func CleanLine(text string, limit int) string {
	text = ui.OneLine(text)
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

// Quoted puts a cleaned title inside double quotes, for log lines. Double
// quotes inside the title become single quotes, so a title can't close the
// quotes early and pose as the rest of the line.
func Quoted(title string) string {
	title = strings.ReplaceAll(CleanLine(title, MaxTitleRunes), `"`, "'")
	return `"` + title + `"`
}

// MaxTitleRunes is the longest log or session title kept, in characters.
const MaxTitleRunes = 120

// Shorten cuts s to at most n characters, ending with "…" if it was cut.
func Shorten(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}

// DisplayPath shortens the user's home folder to "~".
func DisplayPath(path, userHome string) string {
	if path == "" || userHome == "" {
		return path
	}
	if path == userHome {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, userHome+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

// ExpandHome turns a leading ~ into the user's home folder.
func ExpandHome(path, home string) string {
	switch {
	case home == "":
		return path
	case path == "~":
		return home
	case strings.HasPrefix(path, "~/"):
		return filepath.Join(home, path[2:])
	}
	return path
}

// HumanAgo says how long ago something happened, in a few plain words.
func HumanAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return Plural(int(d.Minutes()), "minute") + " ago"
	case d < 48*time.Hour:
		return Plural(int(d.Hours()), "hour") + " ago"
	}
	return Plural(int(d.Hours()/24), "day") + " ago"
}

// Plural writes "1 minute" or "5 minutes".
func Plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// ShortAge is how long ago a session started, in as few characters as
// possible: "now", "5m", "3h", "2d". A session with no start time gives "".
func ShortAge(started time.Time) string {
	if started.IsZero() {
		return ""
	}
	d := time.Since(started)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return plainCount(int(d.Minutes()), "m")
	case d < 48*time.Hour:
		return plainCount(int(d.Hours()), "h")
	}
	return plainCount(int(d.Hours()/24), "d")
}

// Slugify turns text into lowercase letters, digits and single dashes, at
// most limit characters long: "Review my changes!" becomes "review-my-changes".
func Slugify(text string, limit int) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	slug := b.String()
	if len(slug) > limit {
		slug = strings.TrimRight(slug[:limit], "-")
	}
	return slug
}

// ClampTo returns i limited to the range 0..size-1.
func ClampTo(i, size int) int { return min(max(i, 0), max(size-1, 0)) }

// plainCount writes a number and its unit with no space: "5m".
func plainCount(n int, unit string) string { return strconv.Itoa(n) + unit }
