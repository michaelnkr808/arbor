package tmuxdesk

import (
	"context"
	"testing"
)

func TestPaneLookReadsTheVisibleScreenAndTheTitleOfOnePane(t *testing.T) {
	r := newGrokQuitRig(t, "")
	r.run("select-pane", "-t", r.pane, "-T", "⠴ Fix the login - grok")
	screen, title, err := r.d.PaneLook(context.Background(), r.pane)
	if err != nil || title != "⠴ Fix the login - grok" || screen != r.screen() {
		t.Errorf("title %q, err %v, screen:\n%s\nwant:\n%s", title, err, screen, r.screen())
	}
	if _, _, err := r.d.PaneLook(context.Background(), "kid"); err == nil {
		t.Error("a name was taken for a pane id")
	}
}
