package convsearch

import (
	"strings"
	"testing"
)

func TestPasteTagsAreNotShownAndNotSearched(t *testing.T) {
	r := newRig(t)
	pasted := "look at this\n\n<pasted_content id=\"p1\">\nthe flaky retry loop\n</pasted_content id=\"p1\">\n"
	writeLines(t, r.conv(r.proj, "c1"), 10,
		cl(t, "user", 1, r.proj, pasted),
		cl(t, "user", 2, r.proj, []any{text(pasted)}),
		cl(t, "assistant", 3, r.proj, []any{text("it was <pasted_content id=\"p2\">about retry</pasted_content id=\"p2\">")}),
	)
	res := search(t, "retry", r.opts())
	if len(res.Hits) != 3 {
		t.Fatalf("hits = %q", texts(res))
	}
	for _, h := range res.Hits {
		if strings.Contains(h.Text, "pasted_content") || strings.Contains(h.Text, "<") {
			t.Errorf("tag shown in %q", h.Text)
		}
	}
	if got := search(t, "pasted_content", r.opts()); len(got.Hits) != 0 {
		t.Errorf("tag name counted as a word: %q", texts(got))
	}
	if got := search(t, "id", r.opts()); len(got.Hits) != 0 {
		t.Errorf("tag attribute counted as a word: %q", texts(got))
	}
}
