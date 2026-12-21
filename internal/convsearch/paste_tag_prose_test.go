package convsearch

import "testing"

func TestProseMentioningThePasteTagKeepsItsWords(t *testing.T) {
	r := newRig(t)
	prose := "we saw a <pasted_content tag in the log, and x > y so retry works"
	writeLines(t, r.conv(r.proj, "c1"), 10, cl(t, "user", 1, r.proj, prose))
	res := search(t, "retry", r.opts())
	if len(res.Hits) != 1 || res.Hits[0].Text != prose {
		t.Fatalf("hits = %q", texts(res))
	}
	if got := search(t, "saw", r.opts()); len(got.Hits) != 1 {
		t.Errorf("words before the mention lost: %q", texts(got))
	}
}

func TestOnlyWellFormedPasteTagsAreRemoved(t *testing.T) {
	cases := map[string]string{
		"a <pasted_content> b":              "a b",
		"a <pasted_content id=\"x1\"> b":    "a b",
		"a </pasted_content id=\"x1\"> b":   "a b",
		"a </pasted_content> b":             "a b",
		"a <pasted_content id=x1> b":        "a <pasted_content id=x1> b",
		"a <pasted_content id=\"x1\" b > c": "a <pasted_content id=\"x1\" b > c",
		"a <pasted_contentx> b":             "a <pasted_contentx> b",
	}
	for in, want := range cases {
		if got := cleanText(in); got != want {
			t.Errorf("cleanText(%q) = %q, want %q", in, got, want)
		}
	}
}
