package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func oldTmux(t *testing.T, d *Desk) {
	t.Helper()
	wrap := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \" $* \" in *\" new-session \"*\" -e \"*) echo 'new-session: unknown option -- e' >&2; exit 1 ;; esac\nexec \"$OLD_TMUX_REAL\" \"$@\"\n"
	if err := os.WriteFile(wrap, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OLD_TMUX_REAL", d.TmuxBin)
	d.TmuxBin = wrap
}

func TestAPlainOpenCodeStartIsNeverRefusedOverItsProjectLines(t *testing.T) {
	ways := map[string]func(ctx context.Context, d *Desk, o StartOptions) error{
		"start": func(ctx context.Context, d *Desk, o StartOptions) error { _, err := d.Start(ctx, o); return err },
		"recorded": func(ctx context.Context, d *Desk, o StartOptions) error {
			_, err := d.StartRecorded(ctx, o)
			return err
		},
	}
	cases := map[string]struct {
		file string
		set  func(t *testing.T, d *Desk)
	}{
		"no settings folder": {"lines.md", func(_ *testing.T, d *Desk) { d.OpenCodeConfigDir = "" }},
		"a folder that can't be made": {"lines.md", func(t *testing.T, d *Desk) {
			d.OpenCodeConfigDir = filepath.Join(writeFile(t, "a file"), "opencode")
		}},
		"both of the owner's variables":      {"lines.md", func(t *testing.T, d *Desk) { ownersTmux(t, d, true) }},
		"a name OpenCode reads as a pattern": {"li[nes.md", func(*testing.T, *Desk) {}},
		"a tmux before 3.2":                  {"lines.md", oldTmux},
	}
	for name, c := range cases {
		for way, start := range ways {
			for _, lines := range []bool{true, false} {
				d, log, _ := openCodeDesk(t)
				c.set(t, d)
				path := filepath.Join(t.TempDir(), c.file)
				if err := os.WriteFile(path, []byte("lines"), 0o600); err != nil {
					t.Fatal(err)
				}
				TakeMCPNotes()
				ctx := context.Background()
				if lines {
					ctx = WithLinesOnly(ctx, path)
				}
				err := start(ctx, d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: path})
				notes := strings.Join(TakeMCPNotes(), "\n")
				if !lines {
					if err == nil {
						t.Errorf("%s, %s: an identity was left out", name, way)
					}
					continue
				}
				if err != nil {
					t.Errorf("%s, %s: refused: %v", name, way, err)
					continue
				}
				if args := newSession(t, log); strings.Contains(strings.Join(args, " "), "OPENCODE_CONFIG") {
					t.Errorf("%s, %s: args %q", name, way, args)
				}
				if !strings.Contains(notes, "oc starts without the lines about its project") {
					t.Errorf("%s, %s: notes %q", name, way, notes)
				}
			}
		}
	}
}

func TestAPlainOpenCodeStartGetsItsProjectLines(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	path := writeFile(t, "lines")
	if _, err := d.StartRecorded(WithLinesOnly(context.Background(), path), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: path}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	config := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "OPENCODE_CONFIG="); ok {
			config = v
		}
	}
	if data, err := os.ReadFile(config); err != nil || !strings.Contains(string(data), path) {
		t.Errorf("settings %q %v", data, err)
	}
}
