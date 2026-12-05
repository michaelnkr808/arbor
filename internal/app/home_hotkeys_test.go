package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/docs"
	"github.com/michaelnkr808/arbor/internal/ui"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// Home has no Keys place any more; the Guide carries the hotkeys, and ? still
// opens the quick list from Home and from the Guide.
func TestHomeHasNoKeysItemAndGuideHasHotkeys(t *testing.T) {
	for _, p := range homePlaces() {
		if p.name == "Keys" {
			t.Fatalf("Home still lists a Keys place")
		}
	}
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	pressDrawn(e.m, "~")
	if strings.Contains(strings.ToLower(screenText(e.m)), "keyboard shortcuts") {
		t.Errorf("Home still names keyboard shortcuts:\n%s", screenText(e.m))
	}
	pressDrawn(e.m, "?")
	if !e.m.helpOpen {
		t.Errorf("? on Home did not open the key list")
	}
	pressDrawn(e.m, "esc")
	runPaletteWord(e.m, "guide")
	found := false
	for _, l := range e.m.guideLines(100) {
		if l.Section == "Hotkeys" {
			found = true
		}
	}
	if !found {
		t.Errorf("the Guide has no Hotkeys section")
	}
	pressDrawn(e.m, "?")
	if !e.m.helpOpen {
		t.Errorf("? in the Guide did not open the key list")
	}
}

// docs/guide.md keeps the marker the app fills with the hotkeys; without it
// the Hotkeys section would be empty.
func TestGuideKeepsTheHotkeysMarker(t *testing.T) {
	if strings.Count(docs.Guide, ui.GuideHotkeysMarker) != 1 {
		t.Fatalf("docs/guide.md must hold exactly one %q line", ui.GuideHotkeysMarker)
	}
}

// Home's keys line names ? when it fits, and drops it with the other words
// on a narrow window.
func TestHomeHintNamesTheKeyList(t *testing.T) {
	if s := ui.HomeHint(160, "the list", false); !strings.Contains(s, "? keys") {
		t.Errorf("wide Home line has no \"? keys\": %q", s)
	}
}
