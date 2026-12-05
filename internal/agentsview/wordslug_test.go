package agentsview

import "testing"

// The branch name made from a task ends at a whole word, not mid-word.
func TestWordSlugEndsAtAWord(t *testing.T) {
	for _, c := range []struct {
		text  string
		limit int
		want  string
	}{
		{"add a file child.txt containing hello", 30, "add-a-file-child-txt"},
		{"Fix the login bug", 30, "fix-the-login-bug"},
		{"add-a-file-child-txt-containing", 31, "add-a-file-child-txt-containing"},
		{"supercalifragilisticexpialidocious-and-more", 10, "supercalif"},
		{"???", 30, "agent"},
	} {
		if got := wordSlug(c.text, c.limit); got != c.want {
			t.Errorf("wordSlug(%q, %d) = %q, want %q", c.text, c.limit, got, c.want)
		}
	}
}
