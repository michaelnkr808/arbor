package tmuxdesk

import (
	"regexp"
	"slices"
	"strings"
)

const (
	grokCardBar      = "┃"
	grokCardUnder    = 2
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
	grokAllowRows  = []string{"Yes", "Allow", grokAlwaysAllow}
	grokRejectRows = []string{grokRejectRow, "Reject once"}
	grokOwnRows    = []string{grokAlwaysMode, grokAlwaysAllow, grokNeverAllow}
	grokKeyRow     = regexp.MustCompile(`^(?:(?:← →|←/→|←|→) .*(?:scope|edit pattern)|e edit pattern)$`)
)

type grokApproval struct{ about, labels, choices []string }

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

func grokCardRow(line string) (string, bool) {
	row, ok := strings.CutPrefix(strings.TrimSpace(line), grokCardBar)
	return strings.TrimSpace(row), ok
}

func grokCardRows(lines []string) []string {
	end, under := len(lines), 0
	for ; end > 0; end-- {
		if _, ok := grokCardRow(lines[end-1]); ok {
			break
		}
		t := strings.TrimSpace(lines[end-1])
		if t == "" {
			continue
		}
		if under++; under > grokCardUnder || startsWithAny(t, []string{grokBoxTop, grokBoxSide, grokBoxBottom}) {
			return nil
		}
	}
	var rows []string
	for i := end - 1; i >= 0; i-- {
		row, ok := grokCardRow(lines[i])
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
	first := len(rows)
	for first > 0 && grokOption.MatchString(rows[first-1]) {
		first--
	}
	a := grokApproval{about: rows[:first]}
	var last byte
	for i, row := range rows[first:] {
		m := grokOption.FindStringSubmatch(row)
		number, label := m[1], m[2]
		switch {
		case number == "" && (i == 0 || i != len(rows)-first-1):
			return grokApproval{}, false
		case number != "" && i > 0 && number[0] != last+1:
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
	for len(a.about) > 0 && (a.about[len(a.about)-1] == "" || grokKeyRow.MatchString(a.about[len(a.about)-1])) {
		a.about = a.about[:len(a.about)-1]
	}
	return a, true
}

func (a grokApproval) whole() bool {
	return !slices.ContainsFunc(slices.Concat(a.about, a.choices), func(l string) bool {
		return strings.HasSuffix(l, grokCutMark) || strings.HasPrefix(l, grokExpandMark) && strings.HasSuffix(l, grokExpandHint)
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
