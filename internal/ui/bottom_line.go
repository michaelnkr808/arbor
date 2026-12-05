package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file is the node view's bottom line: the question that takes it over,
// the count of who needs you, and the keys it names when there is no project
// to take them from.

// needYou words the number of workers waiting for approval: "1 needs you",
// "2 need you".
func needYou(n int) string {
	if n == 1 {
		return "1 needs you"
	}
	return fmt.Sprintf("%d need you", n)
}

// SplitPrompt cuts a question that is too wide for one status line into the
// line the bar shows and the rest, which goes on the line under it. The question is wrapped at spaces, so the verb at the
// start and the y/n after it stay on the first line and the details follow. A
// prompt that fits, or one with escape codes (a text box with its cursor), is
// returned as it is with nothing left over.
func SplitPrompt(prompt string, width int) (first, rest string) {
	if width < 3 || strings.Contains(prompt, "\x1b") || ansi.StringWidth(" "+OneLine(prompt)) <= width {
		return prompt, ""
	}
	lines := WrapText(OneLine(prompt), width-2)
	return lines[0], strings.Join(lines[1:], " ")
}
