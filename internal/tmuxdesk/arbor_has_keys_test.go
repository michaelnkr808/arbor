package tmuxdesk

import (
	"context"
	"reflect"
	"testing"
)

func TestArborHasKeysReadsWhetherArborsPaneIsActive(t *testing.T) {
	for _, c := range []struct {
		active string
		want   bool
	}{{"1\n", true}, {"0\n", false}} {
		d, log := fakeDesk(t, true)
		t.Setenv("FAKE_TMUX_OWN", c.active)
		got, err := NewSidebar(d).ArborHasKeys(context.Background())
		if err != nil || got != c.want {
			t.Errorf("pane_active %q: ArborHasKeys = %v, %v; want %v", c.active, got, err, c.want)
		}
		want := [][]string{{"display-message", "-p", "-t", "%3", "#{pane_id}\t#{pane_active}"}}
		if calls := calls(t, log); !reflect.DeepEqual(calls, want) {
			t.Errorf("calls = %q, want only the read %q", calls, want)
		}
	}
	d, _ := fakeDesk(t, true)
	t.Setenv("FAKE_TMUX_OWN", "1\n")
	t.Setenv("FAKE_TMUX_GONE", "1")
	if got, err := NewSidebar(d).ArborHasKeys(context.Background()); err == nil || got {
		t.Errorf("Arbor's pane gone: ArborHasKeys = %v, %v; want an error", got, err)
	}
	out, _ := fakeDesk(t, false)
	if _, err := NewSidebar(out).ArborHasKeys(context.Background()); err != ErrNotInTmux {
		t.Errorf("outside tmux: err = %v", err)
	}
}
