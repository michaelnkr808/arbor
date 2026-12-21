package tracking

import "testing"

// Every origin has a tracking word and, unless it is never listed, a
// published word (arbor list --json). A new origin fails here until it is
// mapped in originWords.
func TestEveryOriginHasAPublicWord(t *testing.T) {
	if len(originWords) != int(numOrigins) {
		t.Fatalf("%d words for %d origins", len(originWords), numOrigins)
	}
	for o := Origin(0); o < numOrigins; o++ {
		if o.String() == "" {
			t.Errorf("origin %d has no tracking word", o)
		}
		if (o.Public() == "") != (o == NotAnAgent) {
			t.Errorf("origin %q: published word %q", o, o.Public())
		}
	}
	for o, want := range map[Origin]string{ByRecord: "arbor", ByJournal: "arbor", ByMarks: "arbor", Adopted: "adopted", Adoptable: "outside", Terminal: "terminal"} {
		if o.Public() != want {
			t.Errorf("%q publishes %q, want %q", o, o.Public(), want)
		}
	}
}
