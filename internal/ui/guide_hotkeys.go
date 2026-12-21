package ui

import "strings"

// GuideHotkeysMarker is the line in docs/guide.md that GuideLines replaces
// with the hotkey list.
//
// The idea in plain words: the Guide's Hotkeys section is not written by
// hand. It is built from KeyTable, the same table that builds the bottom line
// and the "?" list, so a key added there shows up in the Guide too, and a
// test fails if one does not.
const GuideHotkeysMarker = "<!-- hotkeys -->"

// guideHotkeyGroups are the places the Hotkeys section lists, in order, and
// the table views each one covers.
var guideHotkeyGroups = []struct {
	Title string
	Views []string
}{
	{"The main list", []string{KeyAgents, KeyOne, KeyAll}},
	{"Vim mode (on in Settings)", []string{KeyVim}},
	{"Notes on a diff", []string{KeyDiffNotes}},
	{"The inbox", []string{KeyInbox}},
	{"The Pipeline page", []string{KeyPipeline}},
	{"The Search page", []string{KeySearch}},
	{"The Usage page", []string{KeyUsage}},
	{"Home", []string{KeyHome}},
	{"The Guide", []string{KeyGuide}},
}

// GuideHotkeys is the Hotkeys section's body as Guide Markdown: a line per
// place, then a bullet per key with its short description. A row with no
// description is left out, as in the "?" list.
func GuideHotkeys() string {
	var b strings.Builder
	for _, g := range guideHotkeyGroups {
		b.WriteString("### " + g.Title + "\n\n")
		for _, view := range g.Views {
			for _, k := range KeysOf(view) {
				if k.Does == "" {
					continue
				}
				b.WriteString("- " + guideCode(k.Label) + " " + k.Does + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// guideCode wraps a key label as inline code, with a longer fence when the
// label holds a backtick itself.
func guideCode(s string) string {
	fence := "`"
	if strings.Contains(s, "`") {
		fence = "``"
		s = " " + s + " "
	}
	return fence + s + fence
}
