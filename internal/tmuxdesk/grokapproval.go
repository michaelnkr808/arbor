package tmuxdesk

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	grokCardBar      = "┃"
	grokCardUnder    = 6
	grokFocusMark    = "›"
	grokRejectHint   = grokRejectRow + " ("
	grokRejectWhole  = grokRejectHint + "type to add feedback)"
	grokRejectRow    = "No, reject"
	grokTypedReject  = grokPrompt + " "
	grokAlwaysMode   = "Yes, and don't ask again for anything"
	grokAlwaysAllow  = "Always allow: "
	grokNeverAllow   = "Never allow: "
	grokExpandHint   = "to expand"
	grokCutMark      = "…"
	grokExpandMark   = "..."
	grokApprovalRows = 2
)

var (
	grokOption     = regexp.MustCompile(`^(?:([1-9]) )?\([○●•]\) (\S.*)$`)
	grokFooterHint = regexp.MustCompile(`^(?:[1-9]/[1-9]|\?|[A-Za-z←→↑↓][^\s:]*):[a-z]`)
	grokAllowRows  = []string{"Yes", "Allow", grokAlwaysAllow}
	grokRejectRows = []string{grokRejectRow, "Reject once"}
	grokOwnRows    = []string{grokAlwaysMode, grokAlwaysAllow, grokNeverAllow}
	grokKeyRow     = regexp.MustCompile(`^(?:(?:← →|←/→|←|→) .*(?:scope|edit pattern)|e edit pattern)$`)
)

type grokApproval struct{ about, labels, choices, head []string }

func grokLines(screen string) []string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		if kept := cleanLines(l); len(kept) > 0 {
			out = append(out, kept[0])
		} else {
			out = append(out, "")
		}
	}
	return out
}

func grokFooterRow(row string) bool {
	return slices.ContainsFunc(strings.Split(row, grokBoxSide), func(part string) bool {
		return grokFooterHint.MatchString(strings.TrimSpace(part))
	})
}

func grokCardRow(line string, margin int) (string, bool) {
	if indentOf(line) != margin {
		return "", false
	}
	return strings.CutPrefix(strings.TrimSpace(line), grokCardBar)
}

func grokAbout(rows []string) []string {
	var about []string
	marked := false
	for _, row := range rows {
		row = strings.TrimSpace(row)
		if !marked && row != "" {
			row, marked = strings.TrimSpace(strings.TrimPrefix(row, grokFocusMark)), true
		}
		about = append(about, strings.TrimSpace(strings.TrimPrefix(row, grokBoxSide)))
	}
	for len(about) > 0 && (about[len(about)-1] == "" || grokKeyRow.MatchString(about[len(about)-1])) {
		about = about[:len(about)-1]
	}
	return about
}

func grokLabelColumn(rows []string) int {
	for _, row := range slices.Backward(rows) {
		if m := grokOption.FindStringSubmatch(strings.TrimSpace(row)); m != nil {
			return utf8.RuneCountInString(row) - utf8.RuneCountInString(m[2])
		}
	}
	return -1
}

func grokOptionRows(rows []string) (first int, options []string) {
	first = len(rows)
	column := grokLabelColumn(rows)
	for i := len(rows) - 1; i >= 0; i-- {
		if grokOption.MatchString(strings.TrimSpace(rows[i])) {
			first = i
			continue
		}
		if indentOf(rows[i]) != column || strings.TrimSpace(rows[i]) == "" {
			break
		}
	}
	for _, row := range rows[first:] {
		text := strings.TrimSpace(row)
		if grokOption.MatchString(text) {
			options = append(options, text)
			continue
		}
		options[len(options)-1] += " " + text
	}
	return first, options
}

func grokCardRows(lines []string) []string {
	end, under, margin := len(lines), 0, 0
	for ; end > 0; end-- {
		t := strings.TrimSpace(lines[end-1])
		if t == "" {
			continue
		}
		if under == 0 {
			if !grokFooterRow(t) {
				return nil
			}
			margin = indentOf(lines[end-1])
		} else if _, ok := grokCardRow(lines[end-1], margin); ok {
			break
		}
		if under++; under > grokCardUnder || startsWithAny(t, []string{grokBoxTop, grokBoxSide, grokBoxBottom}) {
			return nil
		}
	}
	var rows []string
	for i := end - 1; i >= 0; i-- {
		row, ok := grokCardRow(lines[i], margin)
		if !ok {
			break
		}
		rows = append(rows, row)
	}
	slices.Reverse(rows)
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func startsWithAny(text string, starts []string) bool {
	return slices.ContainsFunc(starts, func(s string) bool { return strings.HasPrefix(text, s) })
}

func anyStartsWith(texts, starts []string) bool {
	return slices.ContainsFunc(texts, func(t string) bool { return startsWithAny(t, starts) })
}

func readGrokApproval(lines []string) (grokApproval, bool) {
	rows := grokCardRows(lines)
	first, options := grokOptionRows(rows)
	a := grokApproval{about: grokAbout(rows[:first]), head: rows[:first]}
	var last byte
	for i, row := range options {
		m := grokOption.FindStringSubmatch(row)
		number, label := m[1], m[2]
		switch {
		case number == "" && (i == 0 || i != len(options)-1):
			return grokApproval{}, false
		case number != "" && i > 0 && number[0] <= last:
			return grokApproval{}, false
		case number != "":
			last = number[0]
			a.choices = append(a.choices, number+". "+label)
		default:
			a.choices = append(a.choices, label)
		}
		a.labels = append(a.labels, label)
	}
	rejects := anyStartsWith(a.labels, grokRejectRows) ||
		anyStartsWith(a.labels, []string{grokTypedReject}) && anyStartsWith(a.labels, grokOwnRows)
	if len(a.labels) < grokApprovalRows || !rejects || !anyStartsWith(a.labels, grokAllowRows) {
		return grokApproval{}, false
	}
	return a, true
}

func (a grokApproval) whole() bool {
	return !slices.ContainsFunc(a.about, grokOption.MatchString) && !slices.ContainsFunc(slices.Concat(a.about, a.choices), func(l string) bool {
		return strings.Contains(l, grokCutMark) || strings.HasPrefix(l, grokExpandMark) && strings.HasSuffix(l, grokExpandHint)
	}) && !slices.ContainsFunc(a.labels, func(l string) bool {
		return strings.HasPrefix(l, grokRejectHint) && l != grokRejectWhole
	})
}

func GrokAsking(screen string) string {
	if a, ok := readGrokApproval(grokLines(screen)); ok {
		var words []string
		for _, l := range a.about {
			if l != "" {
				words = append(words, l)
			}
		}
		switch said := strings.Join(words, " "); {
		case said == "":
			return GrokApprovalAsk
		case !slices.ContainsFunc(words, func(w string) bool { return strings.HasSuffix(w, "?") }):
			return GrokApprovalAsk + ": " + said
		default:
			return said
		}
	}
	return GrokQuestion
}
