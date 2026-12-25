package tokens

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	grokOwn    = "f12aac24-25e2-4d79-abe2-450688560fe5"
	grokNew    = "febb48c0-17a1-44a6-95af-e897d22e9a3c"
	grokBlank  = "831d05a7-3b14-4128-98ce-95f1717727b4"
	grokApple  = "Single-word reply request saying apple"
	grokPear   = "Reply with the one word: pear"
	grokInTab  = "  main /p/t/live/gk                                                                     29k / 256k │ [Dashboard]"
	grokAsNew  = "  main /p/t/live/gk                                                                       0 / 256k │ [Dashboard]"
	grokInList = "  main /p/t/live/gk                                                            29k / 256k │ ‹ 1/3 › │ [Dashboard]"
)

func grokHome(t *testing.T, pids map[string]int, titles map[string]string) string {
	t.Helper()
	home := t.TempDir()
	var rows []string
	for _, id := range []string{grokOwn, grokNew, grokBlank} {
		if pid := pids[id]; pid != 0 {
			rows = append(rows, `{"session_id":"`+id+`","pid":`+strconv.Itoa(pid)+`,"pid_start":1,"cwd":"/w","opened_at":"2026-12-24T10:00:00Z"}`)
		}
		title, ok := titles[id]
		if !ok {
			continue
		}
		meta := map[string]any{"schemaVersion": 1, "sessionId": id, "isArchived": false}
		if title != "" {
			meta["title"] = title
		}
		raw, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		writeGrok(t, grokMetaFile(home, id), string(raw))
	}
	writeGrok(t, GrokOpenFile(home), "["+strings.Join(rows, ",")+"]")
	return home
}

func writeGrok(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func grokMine(pid int) bool { return pid == 100 }

func TestGrokShownNamesTheOneSessionItsProcessHasOpenWithoutReadingItsScreen(t *testing.T) {
	look := func() (GrokLook, bool) {
		t.Error("the screen was read")
		return GrokLook{}, false
	}
	if id, why := GrokShown(t.TempDir(), grokOwn, grokMine, look); id != grokOwn || why != "" {
		t.Errorf("no list: %q %q", id, why)
	}
	for _, c := range []struct {
		name     string
		pids     map[string]int
		id, says string
	}{
		{"its own", map[string]int{grokOwn: 100, grokNew: 200}, grokOwn, ""},
		{"a resumed new one", map[string]int{grokNew: 100}, grokNew, ""},
		{"none", map[string]int{grokOwn: 200}, "", "names none"},
	} {
		if id, why := GrokShown(grokHome(t, c.pids, nil), grokOwn, grokMine, look); id != c.id || (why == "") != (c.says == "") || !strings.Contains(why, c.says) {
			t.Errorf("%s: %q %q, want %q %q", c.name, id, why, c.id, c.says)
		}
	}
	home := t.TempDir()
	writeGrok(t, GrokOpenFile(home), "{")
	if id, why := GrokShown(home, grokOwn, grokMine, look); id != "" || !strings.Contains(why, "can't be read") {
		t.Errorf("damaged: %q %q", id, why)
	}
}

func TestGrokShownTellsWhichOfItsOpenSessionsIsOnTheScreen(t *testing.T) {
	two := map[string]string{grokOwn: grokApple, grokNew: grokPear}
	three := map[string]string{grokOwn: grokApple, grokNew: grokPear, grokBlank: ""}
	opened := func(name string) string {
		return "  " + name + " │ main /p/t/live/gk                        29k / 256k │ ‹ 2/2 › │ [Dashboard]"
	}
	for _, c := range []struct {
		name     string
		titles   map[string]string
		top      string
		title    string
		id, says string
	}{
		{"the new one after /new and a message", two, grokInTab, grokPear + " - grok", grokNew, ""},
		{"with a spinner before its title", two, grokInTab, "⠴ " + grokPear + " - grok", grokNew, ""},
		{"the older one opened from the dashboard, the pane's title stale", two, opened(grokApple), grokPear + " - grok", grokOwn, ""},
		{"the same as it was noted down in the live try", two, grokApple + " │ /p/t/live/gk │ 29k / 256k │ ‹ 2/2 › │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"a name cut on the top line", two, opened("Single-word rep…"), grokPear + " - grok", grokOwn, ""},
		{"a title cut in the pane's title", two, grokInTab, "Reply with the… - grok", grokNew, ""},
		{"a second /new", three, grokAsNew, "grok", grokBlank, ""},
		{"a second /new on its welcome screen", three, "   main /p/t/live/gk            ", "grok", grokBlank, ""},
		{"opened from the dashboard at 130 columns", three, grokPear + " │ main /p/t/... 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokApple + " - grok", grokNew, ""},
		{"opened from the dashboard at 80 columns", three, "Reply with the one … │ main /p/t/c/s/6/s… 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokApple + " - grok", grokNew, ""},
		{"opened from the dashboard at 60 columns", three, "… │ main /p/t/c/s/6/… 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokApple + " - grok", "", "names none of them (send a message in the session you started with /new"},
		{"opened from the dashboard at 45 columns", three, "main … 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokPear + " - grok", "", "shows no name (send a message in the session you started with /new"},
		{"at 45 columns with a session called after the branch", map[string]string{grokOwn: "main menu fix", grokNew: grokPear}, "main … │ ‹ 1/2 › │ [Dashboard]", grokPear + " - grok", "", "shows no name (send a message in the session you started with /new"},
		{"narrower still, the pane's title stale", three, "main …", "grok", "", "no context figure beside [Dashboard]"},
		{"an untitled one opened from the dashboard", three, grokInList, grokPear + " - grok", "", "shows no name (send a message"},

		{"while it waits for an answer", two, grokInTab, "⠴ - Waiting for response… - grok", "", "/exit"},
		{"the moment after a turn", three, grokInTab, "grok", "", "try again in a moment"},
		{"a name cut to nothing", two, opened("…"), grokPear + " - grok", "", "/exit"},
		{"a name on the top line that is none of them", two, opened("Something else"), grokPear + " - grok", "", "/exit"},
		{"in an Arbor worktree at 80 columns", two, "arbor/bright-reed ~/L/A/a/worktrees/proj-f18c70/bri… 29k / 256k │ [Dashboard]", grokPear + " - grok", grokNew, ""},
		{"in an Arbor worktree at 60 columns", two, "arbor/bright-reed ~/L/A/a/worktre… 29k / 256k │ [Dashboard]", grokPear + " - grok", grokNew, ""},
		{"in an Arbor worktree with no room for the folder", two, "arbor/bright-re… 29k / 256k │ [Dashboard]", grokPear + " - grok", grokNew, ""},
		{"in an Arbor worktree, the older one again", two, "arbor/bright-reed ~/L/A/a/worktre… 29k / 256k │ [Dashboard]", grokApple + " - grok", grokOwn, ""},
		{"in an Arbor worktree, the moment after a turn", three, "arbor/bright-reed ~/L/A/a/worktre… 29k / 256k │ [Dashboard]", "grok", "", "try again in a moment"},
		{"in an Arbor worktree, opened from the dashboard with no room for its name", two, "arbor/bright-re… 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokPear + " - grok", "", "shows no name"},
		{"in an Arbor worktree, a second /new", three, "arbor/bright-reed ~/L/A/a/worktrees/proj-f18c70/bri… 0 / 256k │ [Dashboard]", "grok", grokBlank, ""},
		{"in an Arbor worktree, a second /new on its welcome screen", three, "…y-cedar worktree …/request-to-reply-with-a-long-name-plucky-cedar", "grok", "", "send it a message"},
		{"no counter", two, "main /p/t/live/gk                    [Dashboard]", grokPear + " - grok", "", "no context figure beside [Dashboard]"},
		{"no [Dashboard]", two, "main /p/t/live/gk                    29k / 256k", grokPear + " - grok", "", "no context figure beside [Dashboard]"},
		{"a name with no place at 130 columns, the pane's title stale", two, grokApple + " │ main /p/t/c/s/6/s/live/gk      29k / 256k │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"a name with no place at 100 columns, the pane's title stale", two, "Single-word reply request saying a… │ main /p/t/c/s/6/s/live/gk         29k / 256k │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"a name with no place at 80 columns, the pane's title stale", two, "Single-word reply reques… │ main /p/t/c/s/6/s/live… 29k / 256k │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"a name with no place at 60 columns, the pane's title stale", two, "Single-wor… │ main /p/t/c/s/6/… 29k / 256k │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"a name with no place that is none of them", two, "Something else │ main /p/t/c/s/6/… 29k / 256k │ [Dashboard]", grokPear + " - grok", "", "names none of them"},
		{"a title with the bar in it", map[string]string{grokOwn: "Pipes a │ b", grokNew: grokPear}, "Pipes a │ b │ main /p/t/c/s/6/… 29k / 256k │ ‹ 1/2 › │ [Dashboard]", grokPear + " - grok", grokOwn, ""},
		{"the dashboard", two, "  + New Agent                               Resume Session /resume │ Enable Worktree", grokPear + " - grok", "", "it shows its dashboard"},
		{"the welcome screen, the pane's title stale", two, "   main /p/t/live/gk            ", grokPear + " - grok", "", "send it a message"},
		{"a new one with no message, the pane's title stale", three, grokAsNew, grokPear + " - grok", "", "no message yet"},
		{"two of the same title", map[string]string{grokOwn: grokPear, grokNew: grokPear}, grokInTab, grokPear + " - grok", "", "/exit"},
		{"two of the same name", map[string]string{grokOwn: grokApple, grokNew: grokApple}, opened(grokApple), "grok", "", "/exit"},
		{"two cut to the same name", map[string]string{grokOwn: "Fix the login", grokNew: "Fix the logout"}, opened("Fix the log…"), "grok", "", "/exit"},
		{"two with no title", map[string]string{grokOwn: grokApple, grokNew: "", grokBlank: ""}, grokAsNew, "grok", "", "more than one of them has no title"},
		{"no title there and none untitled", two, grokAsNew, "grok", "", "try again in a moment"},
		{"a title that can't be read", map[string]string{grokOwn: grokApple}, grokInTab, grokPear + " - grok", "", "title of session " + grokNew},
	} {
		pids := map[string]int{grokOwn: 100, grokNew: 100}
		if _, ok := c.titles[grokBlank]; ok {
			pids[grokBlank] = 100
		}
		look := func() (GrokLook, bool) {
			return GrokLook{Screen: "\n" + c.top + "\n\n  ❯ hello\n", Title: c.title}, true
		}
		id, why := GrokShown(grokHome(t, pids, c.titles), grokOwn, grokMine, look)
		if id != c.id || (why == "") != (c.says == "") || !strings.Contains(why, c.says) {
			t.Errorf("%s: %q %q, want %q %q", c.name, id, why, c.id, c.says)
		}
		if strings.Contains(why, "wider") {
			t.Errorf("%s: asks for a wider pane, which an agent's pane can't be given for good: %q", c.name, why)
		}
		if strings.Contains(why, "/dashboard") {
			t.Errorf("%s: sends the person to the dashboard, where w is refused: %q", c.name, why)
		}
	}
	if id, why := GrokShown(grokHome(t, map[string]int{grokOwn: 100, grokNew: 100}, two), grokOwn, grokMine, func() (GrokLook, bool) { return GrokLook{}, false }); id != "" || !strings.Contains(why, "screen can't be read") {
		t.Errorf("no screen: %q %q", id, why)
	}
}
