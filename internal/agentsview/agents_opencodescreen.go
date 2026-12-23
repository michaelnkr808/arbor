package agentsview

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const openCodeNoticeIndent = 2

var openCodeLimitNotices = []string{"usage limit reached", "Usage limit reached", "is out of credits"}

func screenFailed(program string, state CodexState, screen string) bool {
	return programs.ByProgram(program).IsOpenCode() && state == CodexIdle && openCodeFailureShown(nonBlankTail(screen, codexTailLines), screen)
}

func openCodeFailureShown(lines []string, screen string) bool {
	if idle, _ := openCodeIdleStatus(lines); !idle {
		return false
	}
	raw := strings.Split(screen, "\n")
	rows := make([]string, len(raw))
	for i := range raw {
		rows[i] = strings.TrimSpace(raw[i])
	}
	corner := len(rows) - 1
	for corner >= 0 && !strings.HasPrefix(rows[corner], openCodeRuleCorner) {
		corner--
	}
	if corner < 0 {
		return false
	}
	above := corner - 1
	for above >= 0 && strings.HasPrefix(rows[above], openCodeBoxBorder) {
		above--
	}
	start, end := openCodeBlock(rows, above)
	if end < 0 {
		return false
	}
	if strings.HasPrefix(rows[start], openCodeErrorStarts) && !slices.ContainsFunc(rows[start:end+1], openCodeTurnFooter) {
		_, asked := openCodeBlock(rows, start-1)
		return asked >= 0 && strings.HasPrefix(rows[asked], openCodeBoxBorder)
	}
	footer := corner
	for footer >= 0 && (strings.HasPrefix(rows[footer], openCodeBoxBorder) || !openCodeTurnFooter(rows[footer])) {
		footer--
	}
	start, end = openCodeBlock(rows, footer-1)
	if end < 0 {
		return false
	}
	if strings.HasPrefix(rows[start], openCodeErrorStarts) || strings.HasPrefix(rows[start], openCodeFreeUsedStarts) {
		return openCodeFailedIdle(lines)
	}
	indent := openCodeIndent(raw[corner]) + openCodeNoticeIndent
	var words []string
	for i := start; i <= end; i++ {
		if openCodeIndent(raw[i]) != indent || !strings.HasPrefix(rows[i], openCodeBoxBorder) {
			return false
		}
		words = append(words, strings.Fields(strings.TrimPrefix(rows[i], openCodeBoxBorder))...)
	}
	notice := strings.Join(words, " ")
	return slices.ContainsFunc(openCodeLimitNotices, func(n string) bool { return strings.Contains(notice, n) })
}

func openCodeBlock(rows []string, at int) (start, end int) {
	for at >= 0 && rows[at] == "" {
		at--
	}
	start = at
	for start > 0 && rows[start-1] != "" {
		start--
	}
	return start, at
}

func openCodeIndent(row string) int {
	return len(row) - len(strings.TrimLeft(row, " "))
}
