package tmuxdesk

import "strings"

// CodexInputText reads Codex's input line from a styled capture
// (capture-pane -e): the text typed on it, "" when the line shows only
// Codex's placeholder, which Codex draws dim (codex-rs/tui
// bottom_pane/chat_composer.rs renders its placeholder text as a dim span).
// The input line is the last "›" line that is not a numbered menu choice,
// anywhere on the screen: Codex's box grows with the text in it, with no
// cap, so its first row can be far up, and the lines with "›" above it are
// earlier messages. found is false when there is none. Only the input line's
// own row is read: the rows under it are the rest of a long text or Codex's
// footer.
func CodexInputText(styled string) (typed string, found bool) {
	lines := strings.Split(strings.TrimRight(styled, "\n"), "\n")
	rows := make([][]styledCell, len(lines))
	var sgr sgrState
	plain := make([]string, len(lines))
	for i, l := range lines {
		rows[i] = sgr.cells(l)
		var b strings.Builder
		for _, c := range rows[i] {
			b.WriteRune(c.r)
		}
		plain[i] = strings.TrimSpace(b.String())
	}
	at := -1
	for i := range lines {
		if strings.HasPrefix(plain[i], composerMark) && !menuChoice.MatchString(plain[i]) {
			at = i
		}
	}
	if at < 0 {
		return "", false
	}
	row := rows[at]
	for j, c := range row {
		if string(c.r) == composerMark {
			row = row[j+1:]
			break
		}
	}
	var b strings.Builder
	for _, c := range row {
		if !c.dim {
			b.WriteRune(c.r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " "), true
}
