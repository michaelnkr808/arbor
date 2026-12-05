package ui

import "testing"

// Titles and summaries are cleaned of invisible characters too.
func TestOneLineDropsInvisibleCharacters(t *testing.T) {
	in := "a" + string(rune(0x200b)) + "b" + string(rune(0x200e)) + "c" + string(rune(0x3164)) + "d\n\te" + string(rune(0xfe0f))
	if got := OneLine(in); got != "abcd e" {
		t.Errorf("OneLine = %q", got)
	}
}
