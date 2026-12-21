package setupscan

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWriteSaysTheCurrentStateOfTheCodexReview(t *testing.T) {
	for _, tc := range []struct {
		on   bool
		want string
		not  string
	}{
		{true, "Codex auto review is on: ", "Codex auto review is off"},
		{false, "Codex auto review is off: ", "Codex auto review is on"},
	} {
		var b bytes.Buffer
		Write(&b, Report{}, "/home/u", time.Now(), WriteOptions{Asking: true, Width: -1, CodexReviewOn: tc.on})
		out := b.String()
		if strings.Count(out, tc.want) != 1 || strings.Contains(out, tc.not) || !strings.Contains(out, "Settings (Autopilot, Review autopilot PRs, Space)") {
			t.Errorf("on=%v:\n%s", tc.on, out)
		}
	}
}
