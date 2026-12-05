package claudecode

import "strings"

// tidyLines trims each line's right edge and drops blank lines (the cursor
// moves we turned into line breaks leave many of them).
func tidyLines(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// tailLines returns the last n lines of text. n <= 0 returns all of it.
func tailLines(text string, n int) string {
	if n <= 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
