package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

func TestCopyTextPutsTheTextInATmuxBufferAsItIs(t *testing.T) {
	d, run := privateDesk(t)
	text := "grok mcp add fs -- '/opt/arbor dir/arbor' mcp run --home '/x y' --name fs"
	if err := d.CopyText(context.Background(), text); err != nil {
		t.Fatal(err)
	}
	if got := run("show-buffer"); got != text {
		t.Errorf("the buffer holds %q, want %q", got, text)
	}
	for _, bad := range []string{"", "a\x00b", strings.Repeat("x", MaxCopyText+1)} {
		if err := d.CopyText(context.Background(), bad); err == nil {
			t.Errorf("%d bytes were taken", len(bad))
		}
	}
}
