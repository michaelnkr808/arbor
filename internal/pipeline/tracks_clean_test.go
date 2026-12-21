package pipeline_test

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestTrackTextCleansAsThePageDoes(t *testing.T) {
	for _, s := range []string{
		"\x1b]52;c;ZXZpbA==\x07grab", "\x1b[2J\x1b[31mred", "a\u202eevil\u202cb", "\u2066iso\u2069", "<script>alert(1)</script>",
		"]]>", "\"quoted\" 'single' & amp", "tab\there\nnewline  spaced", "zero\u200bwidth", "\ufeffbom", "e\u0301\ufe0f", "\u00ad\u034f\u2060",
		"#12 add the basket page", "plain words",
	} {
		if got, want := pipeline.TrackText(s, 1000), ui.OneLine(s); got != want {
			t.Errorf("TrackText(%q) = %q, the page has %q", s, got, want)
		}
	}
}
