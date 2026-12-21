package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestCloseAnOpenCodeAgentWithItsOwnServerRunning(t *testing.T) {
	server := "72100 72000 72100 12:00 {cellar}/opencode serve --stdio --port 0\n"
	daemon := "72300 72100 72300 00:47 {cache}/opencode/bin/opencode-pty/0.6.0-9a39dc481a87f890/opencode-pty daemon --runtime-dir {state}/opencode/pty --name f5c04484-faa7-42a9-80e7-238cd19edc84\n"
	for name, tc := range map[string]struct {
		children string
		refused  bool
	}{
		"its own server":                    {children: server},
		"its own server with no port":       {children: "72100 72000 72100 12:00 {cellar}/opencode serve --stdio\n"},
		"nothing beside it":                 {},
		"a sleep under its server":          {children: server + "72200 72100 72200 11:00 sleep 600\n", refused: true},
		"a dev server under its server":     {children: server + "72200 72100 72200 11:00 sh -c npm run dev\n72201 72200 72200 11:00 node dev.js\n", refused: true},
		"a sleep beside its server":         {children: server + "72300 72000 72300 11:00 sleep 600\n", refused: true},
		"a server through a shell":          {children: "72100 72000 72100 12:00 /bin/sh -c {cellar}/opencode serve --stdio --port 0\n", refused: true},
		"a server from another program":     {children: "72100 72000 72100 12:00 {elsewhere}/opencode serve --stdio --port 0\n", refused: true},
		"a server with more words":          {children: "72100 72000 72100 12:00 {cellar}/opencode serve --stdio --port 0 --hostname 0.0.0.0\n", refused: true},
		"another opencode command it began": {children: "72100 72000 72100 12:00 {cellar}/opencode run hi\n", refused: true},
		"its idle shell daemon":             {children: server + daemon},
		"a sleep in its shell daemon":       {children: server + daemon + "72400 72300 72400 00:39 sleep 30\n", refused: true},
		"a daemon from another program":     {children: server + "72300 72100 72300 00:47 {elsewhere}/opencode-pty daemon --runtime-dir {state}/opencode/pty --name f5c04484-faa7-42a9-80e7-238cd19edc84\n", refused: true},
		"a daemon with another name":        {children: server + "72300 72100 72300 00:47 {cache}/opencode/bin/opencode-pty/0.6.0-9a39dc481a87f890/opencode-pty daemon --runtime-dir {state}/opencode/pty --name x\n", refused: true},
		"a daemon beside its server":        {children: server + strings.Replace(daemon, "72100", "72000", 1), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			real := agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil })
			t.Cleanup(real)
			c := newOCCloseEnv(t)
			useRealBackground(t)
			cellar, bin, elsewhere, cache, state := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			pty := filepath.Join(cache, "opencode", "bin", "opencode-pty", "0.6.0-9a39dc481a87f890")
			if err := os.MkdirAll(pty, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{filepath.Join(cellar, "opencode"), filepath.Join(elsewhere, "opencode"), filepath.Join(elsewhere, "opencode-pty"), filepath.Join(pty, "opencode-pty")} {
				if err := os.WriteFile(f, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(filepath.Join(cellar, "opencode"), filepath.Join(bin, "opencode")); err != nil {
				t.Fatal(err)
			}
			children := strings.NewReplacer("{cellar}", cellar, "{elsewhere}", elsewhere, "{cache}", cache, "{state}", state).Replace(tc.children)
			table := "    1     0     1 10-00:00:00 /sbin/launchd\n72000     1 72000 01:00:00 " + filepath.Join(bin, "opencode") + " --standalone --session " + ocOldID + "\n" + children
			t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return table, nil }))
			selectAgent(t, c.m, c.name)
			colon(c.m, "close")
			switch {
			case tc.refused && (c.m.closing.phase != closeNone || !strings.Contains(c.m.notice, "still running")):
				t.Errorf("not refused: phase %v notice %q", c.m.closing.phase, c.m.notice)
			case !tc.refused && c.m.closing.phase != closeConfirm:
				t.Errorf("refused: %q", c.m.notice)
			}
		})
	}
}
