package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func ocShownEnv(t *testing.T) (*ocCloseEnv, string) {
	t.Helper()
	c := newOCCloseEnv(t)
	data, err := os.ReadFile("../tokens/testdata/opencode_resumed.db")
	if err != nil {
		t.Fatal(err)
	}
	db := tokens.OpenCodeDB(c.m.userHome)
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return c, "ses_" + strings.Repeat("D", 26)
}

func TestWReadsTheSessionTheOpenCodePaneShows(t *testing.T) {
	c, shown := ocShownEnv(t)
	c.setPanes(ocPaneLineIn(c.name, "%1", c.wt), "%1\tOC | Add the missing tests")
	if id, why := (treeHost{c.m}).ShownSession(context.Background(), c.node(t), "/work/new", nil, nil); id != shown || why != "" {
		t.Errorf("shown %q %q", id, why)
	}
	selectAgent(t, c.m, c.name)
	drain(c.m, pressCmd(c.m, "w"))
	if !strings.Contains(c.m.notice, "another folder, /work/new") || c.node(t).Paused || c.node(t).ResumeID != ocOldID {
		t.Errorf("notice %q, record %+v", c.m.notice, c.node(t))
	}
}

func TestWReadsWhichOfItsSessionsAGrokPaneShows(t *testing.T) {
	c := newGKCloseEnv(t)
	const shown = "febb48c0-17a1-44a6-95af-e897d22e9a3c"
	n := agentNamed(c.m.tree, c.name)
	grokHasOpen(t, c.m.userHome, n.Process.TmuxPID, map[string]string{gkOldID: "Say apple", shown: "Say pear"})
	for title, want := range map[string]string{"Say pear": shown, "Say apple": gkOldID} {
		setCapture(t, gkScreen(t, "turn-finished")+"\n"+title+" - grok\n")
		if id, why := (treeHost{c.m}).ShownSession(context.Background(), n, c.wt, nil, nil); id != want || why != "" {
			t.Errorf("%s: %q %q, want %q", title, id, why, want)
		}
	}
	setCapture(t, gkScreen(t, "turn-finished")+"\nSay plum - grok\n")
	selectAgent(t, c.m, c.name)
	drain(c.m, pressCmd(c.m, "w"))
	if !strings.Contains(c.m.notice, "2 sessions open in it") || n.Paused || n.ResumeID != gkOldID {
		t.Errorf("notice %q, record %+v", c.m.notice, n)
	}
}

func TestAGrokBuildAgentInAnArborWorktreeComesBackInTheSessionItsPaneShows(t *testing.T) {
	const shown = "febb48c0-17a1-44a6-95af-e897d22e9a3c"
	for width, top := range map[string]string{
		"80": "  arbor/bright-reed ~/L/A/a/worktrees/proj-f18c70/bri… 29k / 256k │ [Dashboard]",
		"60": "  arbor/bright-reed ~/L/A/a/worktre… 29k / 256k │ [Dashboard]",
	} {
		open := func(t *testing.T, takesKeys string) (*gkCloseEnv, *tree.Node) {
			c := newGKCloseEnv(t)
			n := agentNamed(c.m.tree, c.name)
			grokHasOpen(t, c.m.userHome, n.Process.TmuxPID, map[string]string{gkOldID: "Say apple", shown: "Say pear"})
			_, rest, _ := strings.Cut(gkScreen(t, "turn-finished"), "\n")
			setCapture(t, top+"\n"+rest+"\n")
			titled := filepath.Join(t.TempDir(), "tmux")
			script := "#!/bin/sh\ncase \"$*\" in *capture-pane*pane_title*) cat \"$FAKE_TMUX_CAPTURE\"; echo 'Say pear - grok'; exit;; *if-shell*) exit " + takesKeys + ";; esac\nexec '" + c.desk.TmuxBin + "' \"$@\"\n"
			if err := os.WriteFile(titled, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			c.desk.TmuxBin = titled
			c.setPanes(c.name + "\t%1\tgrok\t" + c.wt + "\t1700000000\t/opt/bin/grok --session-id " + gkOldID + "\n" +
				c.name + "\t%1\t" + strconv.Itoa(n.Process.TmuxPID) + "\t0\t0")
			selectAgent(t, c.m, c.name)
			return c, n
		}
		moved := func(t *testing.T, c *gkCloseEnv, n *tree.Node) {
			t.Helper()
			if n.ResumeID != shown || !slices.Contains(n.PrevResumeIDs, gkOldID) {
				t.Errorf("goes on with %q, earlier %v, want %q (notice %q)", n.ResumeID, n.PrevResumeIDs, shown, c.m.notice)
			}
		}
		t.Run("w at "+width+" columns", func(t *testing.T) {
			c, n := open(t, "0")
			runGit(t, c.wt, "init", "-q", "-b", "arbor/"+c.name)
			runGit(t, c.wt, "commit", "-q", "--allow-empty", "-m", "first")
			drain(c.m, pressCmd(c.m, "w"))
			if !strings.HasPrefix(c.m.notice, "Pause ") {
				t.Fatalf("no question: %q", c.m.notice)
			}
			drain(c.m, pressCmd(c.m, "y"))
			moved(t, c, n)
			if !n.Paused {
				t.Errorf("not paused: %q", c.m.notice)
			}
		})
		t.Run("restart at "+width+" columns", func(t *testing.T) {
			c, n := open(t, "1")
			colon(c.m, "restart "+c.name)
			if !strings.HasPrefix(c.m.notice, "Restart 1 idle agent?") {
				t.Fatalf("no question: %q", c.m.notice)
			}
			drain(c.m, pressCmd(c.m, "y"))
			moved(t, c, n)
		})
		t.Run("close at "+width+" columns", func(t *testing.T) {
			c, _ := open(t, "0")
			c.ask(t)
			if c.m.closing.oldID != shown {
				t.Errorf("closes %q, want %q", c.m.closing.oldID, shown)
			}
		})
	}
}

func grokHasOpen(t *testing.T, home string, pid int, titles map[string]string) {
	t.Helper()
	list := tokens.GrokOpenFile(home)
	files := map[string]string{}
	var rows []string
	for id, title := range titles {
		rows = append(rows, `{"session_id":"`+id+`","pid":`+strconv.Itoa(pid)+`}`)
		files[filepath.Join(filepath.Dir(list), "agent-host", "sessions", id, "meta.json")] = `{"sessionId":"` + id + `","title":"` + title + `"}`
	}
	files[list] = "[" + strings.Join(rows, ",") + "]"
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
