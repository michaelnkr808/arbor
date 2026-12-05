package tmuxdesk

import (
	"context"
	"testing"
)

// keysFile writes a fake "tmux list-keys" answer.
func keysFile(t *testing.T, bindings ...string) {
	t.Helper()
	text := "bind-key    -T prefix       d  detach-client\nbind-key -r -T prefix       L  resize-pane -R 2\n"
	for _, b := range bindings {
		text += b + "\n"
	}
	t.Setenv("FAKE_TMUX_KEYS", writeFile(t, text))
}

func TestDisplayKey(t *testing.T) {
	for raw, want := range map[string]string{
		"C-b": "Ctrl-b", "C-a": "Ctrl-a", "M-a": "Alt-a", "C-M-b": "Ctrl-Alt-b",
		"S-F1": "Shift-F1", "C-Space": "Ctrl-Space", "F12": "F12", "`": "`",
		"BTab": "Shift+Tab", "Left": "←", "Right": "→", "Up": "↑", "Down": "↓",
		"C-Left": "Ctrl-←", "M-Enter": "Alt-Enter", "PageUp": "Page Up",
		"None": "", "": "",
	} {
		if got := DisplayKey(raw); got != want {
			t.Errorf("DisplayKey(%q) = %q, want %q", raw, got, want)
		}
		if got := DisplayPrefix(raw); got != want {
			t.Errorf("DisplayPrefix(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPrefixIsReadFromTmux(t *testing.T) {
	t.Setenv("FAKE_TMUX_PREFIX", "C-a")
	d, _ := fakeDesk(t, false)
	key, ok := d.TmuxPrefix(context.Background())
	if key != "Ctrl-a" || !ok {
		t.Fatalf("prefix = %q ok=%v", key, ok)
	}
}

func TestPrefixIsAskedOnceAndAFailureWaitsBeforeAsking(t *testing.T) {
	t.Setenv("FAKE_TMUX_PREFIX", "C-b")
	d, log := fakeDesk(t, false)
	for i := 0; i < 3; i++ {
		d.TmuxPrefix(context.Background())
	}
	count := func() int {
		n := 0
		for _, c := range calls(t, log) {
			if c[0] == "show" && len(c) == 3 && c[1] == "-gv" && c[2] == "prefix" {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Errorf("show ran %d times, want 1", count())
	}

	t.Setenv("FAKE_TMUX_PREFIX", "") // no server answering
	d2, log2 := fakeDesk(t, false)
	for i := 0; i < 3; i++ {
		if _, ok := d2.TmuxPrefix(context.Background()); ok {
			t.Fatal("an empty answer counted as a prefix")
		}
	}
	n := 0
	for _, c := range calls(t, log2) {
		if c[0] == "show" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a failed read was repeated at once: %d calls", n)
	}
}

func TestFocusKeyIsReadFromTheBindings(t *testing.T) {
	cases := []struct {
		name    string
		prefix  string
		binding string
		want    string
		wantOK  bool
	}{
		{"tmux's own left arrow", "C-b", "bind-key -r -T prefix Left select-pane -L", "Ctrl-b ←", true},
		{"a moved prefix", "C-a", "bind-key    -T prefix       h                         select-pane -L", "Ctrl-a h", true},
		{"a key with no prefix", "C-b", "bind-key    -T root       M-h                         select-pane -L", "Alt-h", true},
		{"not bound", "C-b", "bind-key    -T prefix       h                         select-pane -R", FocusFallback, false},
		{"bound with more words", "C-b", "bind-key    -T prefix       h                         select-pane -L -Z", FocusFallback, false},
		{"Shift+Tab", "C-b", "bind-key    -T prefix       BTab                      select-pane -L", "Ctrl-b Shift+Tab", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			keysFile(t, c.binding)
			t.Setenv("FAKE_TMUX_PREFIX", c.prefix)
			d, _ := fakeDesk(t, true)
			if got := d.FocusPhrase(); got != FocusFallback {
				t.Errorf("before reading: %q", got)
			}
			got, ok := d.FocusKey(context.Background())
			if got != c.want || ok != c.wantOK {
				t.Errorf("FocusKey = %q, %v; want %q, %v", got, ok, c.want, c.wantOK)
			}
			if got := d.FocusPhrase(); got != c.want {
				t.Errorf("FocusPhrase after reading = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFocusKeyIsAskedOnce(t *testing.T) {
	keysFile(t, "bind-key -T prefix Left select-pane -L")
	t.Setenv("FAKE_TMUX_PREFIX", "C-b")
	d, log := fakeDesk(t, true)
	for i := 0; i < 3; i++ {
		d.FocusKey(context.Background())
	}
	n := 0
	for _, c := range calls(t, log) {
		if c[0] == "list-keys" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("list-keys ran %d times, want 1", n)
	}
}

func TestHasAncestor(t *testing.T) {
	parents := map[int]int{500: 450, 450: 400, 400: 1, 900: 1}
	if !HasAncestor(parents, 500, map[int]bool{400: true}) {
		t.Error("400 is an ancestor of 500")
	}
	if HasAncestor(parents, 500, map[int]bool{500: true}) {
		t.Error("a process is not its own ancestor")
	}
	if HasAncestor(parents, 900, map[int]bool{400: true}) {
		t.Error("900 has no such ancestor")
	}
}
