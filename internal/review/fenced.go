package review

import "strings"

// Fenced puts text in a fenced code block whose fence is longer than any run
// of backticks in it, so GitHub shows it as it is: an @name or "Fixes #12" in
// it notifies nobody and closes nothing.
func Fenced(text string) string {
	longest, run := 0, 0
	for _, c := range text {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "text\n" + strings.TrimRight(text, "\n") + "\n" + fence + "\n"
}
