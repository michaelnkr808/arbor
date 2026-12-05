package tmuxdesk

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIsCodexCommand(t *testing.T) {
	cases := []struct {
		name           string
		current, start string
		want           bool
	}{
		{"current command", "codex", "-zsh", true},
		{"full path current", "/opt/homebrew/bin/codex", "", true},
		{"started through env", "node", `/usr/bin/env -u OPENAI_API_KEY -u CODEX_API_KEY /opt/bin/codex -m x`, true},
		{"quoted start", "node", `"env -u A B=c codex"`, true},
		{"resume stays", "codex", "codex resume 0123", true},
		{"fork stays", "codex", "env -u A codex fork 0123", true},
		{"a shell", "zsh", "zsh", false},
		{"claude", "claude", "/usr/bin/env -u A claude --model x", false},
		{"codex only as an argument", "vim", "vim codex", false},
		{"codex-like name", "codexd", "codexd", false},
		{"empty", "", "", false},
	}
	for _, sub := range []string{"exec", "review", "login", "logout", "delete", "app-server", "mcp-server", "mcp", "debug", "doctor"} {
		cases = append(cases, struct {
			name           string
			current, start string
			want           bool
		}{"subcommand " + sub, "codex", "/usr/bin/env -u X /opt/bin/codex " + sub + " --json", false})
	}
	for _, c := range cases {
		if got := IsCodexCommand(c.current, c.start); got != c.want {
			t.Errorf("%s: IsCodexCommand(%q, %q) = %v, want %v", c.name, c.current, c.start, got, c.want)
		}
	}
}

// pane builds one list-panes line in the order CodexPanes asks for.
func pane(session, id, current, path, created, start string) string {
	return strings.Join([]string{session, id, current, path, created, start}, "\t") + "\n"
}

func TestParseCodexPanes(t *testing.T) {
	out := pane("alpha", "%1", "zsh", "/work/a", "100", "zsh") + // a shell pane first
		pane("alpha", "%2", "codex", "/work/a", "100", "env codex") +
		pane("alpha", "%3", "codex", "/work/a2", "100", "env codex") + // a second codex pane
		pane("beta", "%4", "zsh", "/work/b", "200", "zsh") +
		"123\t456\n" + // a line in the other list-panes format
		pane("gamma", "%5", "node", "/work/c", "300", "/usr/bin/env -u X codex") +
		pane("delta", "%6", "codex", "/work/d", "400", "codex exec hi") + // a one-shot job
		pane("eps", "bad", "codex", "/work/e", "500", "codex") + // not a pane id
		"broken line\n"
	want := []CodexPane{
		{Session: "alpha", PaneID: "%2", Path: "/work/a", Created: time.Unix(100, 0)},
		{Session: "gamma", PaneID: "%5", Path: "/work/c", Created: time.Unix(300, 0)},
	}
	if got := parseCodexPanes(out); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestCodexPanesAsksOnlyForNamesAndCommands(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, pane("s1", "%7", "codex", "/w", "1", "codex")))
	got, err := d.CodexPanes(context.Background())
	if err != nil || len(got) != 1 || got[0].Session != "s1" || got[0].PaneID != "%7" {
		t.Fatalf("CodexPanes = %+v, %v", got, err)
	}
	for _, c := range calls(t, log) {
		if c[0] == "capture-pane" {
			t.Errorf("CodexPanes read a screen: %q", c)
		}
	}
}

// With two panes in one session, the codex pane is the one captured, by id.
func TestCapturePaneByIDReadsTheNamedPane(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t,
		pane("s1", "%1", "zsh", "/w", "1", "zsh")+pane("s1", "%2", "codex", "/w", "1", "codex")))
	t.Setenv("FAKE_TMUX_CAPTURE", writeFile(t, "screen\n"))
	panes, err := d.CodexPanes(context.Background())
	if err != nil || len(panes) != 1 {
		t.Fatalf("CodexPanes = %+v, %v", panes, err)
	}
	if _, err := d.CapturePaneByID(context.Background(), panes[0].PaneID, 20); err != nil {
		t.Fatal(err)
	}
	cs := calls(t, log)
	last := cs[len(cs)-1]
	if want := []string{"capture-pane", "-p", "-t", "%2", "-S", "-20"}; !reflect.DeepEqual(last, want) {
		t.Errorf("capture call = %q, want %q", last, want)
	}
}

func TestCapturePaneByIDRefusesOtherTargets(t *testing.T) {
	d, log := fakeDesk(t, false)
	for _, id := range []string{"", "-x", "=s:", "%", "%1x", "s1", "%1\n"} {
		if _, err := d.CapturePaneByID(context.Background(), id, 10); err == nil {
			t.Errorf("CapturePaneByID(%q) should fail", id)
		}
	}
	if c := calls(t, log); len(c) != 0 {
		t.Errorf("tmux was called for a bad id: %q", c)
	}
}
