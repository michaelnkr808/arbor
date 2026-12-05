package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The Hotkeys section has a line for every key the table lists, and a key
// added to the table under a place the section does not cover fails here.
func TestGuideHotkeysCoverTheKeyTable(t *testing.T) {
	titleOf := map[string]string{}
	for _, g := range guideHotkeyGroups {
		for _, v := range g.Views {
			titleOf[v] = g.Title
		}
	}
	for _, width := range []int{60, 100} {
		// bullets[title] are the lines that start a bullet under that heading.
		bullets := map[string][]string{}
		cur := ""
		for _, l := range GuideLines("## Hotkeys\n\n"+GuideHotkeysMarker+"\n", width) {
			s := strings.TrimSpace(ansi.Strip(l.Text))
			if rest, ok := strings.CutPrefix(s, "• "); ok {
				bullets[cur] = append(bullets[cur], rest)
			} else if _, ok := titleSet(titleOf)[s]; ok {
				cur = s
			}
		}
		for _, k := range KeyTable {
			if k.Does == "" {
				continue
			}
			title, ok := titleOf[k.View]
			if !ok {
				t.Errorf("key %q (view %q) is in the table but the Guide's Hotkeys section has no place for view %q", k.Label, k.View, k.View)
				continue
			}
			want := strings.TrimSpace(guideCodeText(k.Label)) + " " + strings.Fields(k.Does)[0]
			found := false
			for _, b := range bullets[title] {
				if strings.HasPrefix(b, want) {
					found = true
				}
			}
			if !found {
				t.Errorf("width %d: no bullet %q under %q for the key %q", width, want, title, k.Label)
			}
		}
	}
}

func titleSet(m map[string]string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, t := range m {
		out[t] = struct{}{}
	}
	return out
}

// guideCodeText is the label as the drawn code span shows it.
func guideCodeText(s string) string { return s }

// The marker in the real guide is filled, never shown raw.
func TestGuideHotkeysMarkerIsReplaced(t *testing.T) {
	var lines []string
	for _, l := range GuideLines("# T\n\n"+GuideHotkeysMarker+"\n", 80) {
		lines = append(lines, ansi.Strip(l.Text))
	}
	if strings.Contains(strings.Join(lines, "\n"), "hotkeys -->") {
		t.Errorf("the marker was drawn as text:\n%s", strings.Join(lines, "\n"))
	}
}
