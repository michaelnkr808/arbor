package tmuxdesk

import (
	"context"
	"maps"
	"testing"
)

func TestPaneTitles(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "%1\tOC | Fix the login\n%2\t\n%3\ta\ttab\nbad\tline\n"))
	got, err := d.PaneTitles(context.Background())
	if want := map[string]string{"%1": "OC | Fix the login", "%2": "", "%3": "a\ttab"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("titles %q, %v; want %q", got, err, want)
	}
}
