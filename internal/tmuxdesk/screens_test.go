package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type screenRig struct {
	d    *Desk
	log  string
	dir  string
	seen int
}

func newScreenRig(t *testing.T) *screenRig {
	t.Helper()
	d, log := fakeDesk(t, false)
	r := &screenRig{d: d, log: log, dir: t.TempDir()}
	t.Setenv("FAKE_TMUX_CAPDIR", r.dir)
	return r
}

func (r *screenRig) show(t *testing.T, pane int, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, fmt.Sprintf("_%d", pane)), []byte(text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *screenRig) read(t *testing.T, panes []CodexPane) ([]ScreenNote, []string) {
	t.Helper()
	notes := r.d.ReadScreens(context.Background(), panes, 20, func(program string) func(string) ScreenNote {
		if program == "mute" {
			return nil
		}
		return func(text string) ScreenNote { return ScreenNote{State: strings.TrimSpace(text)} }
	})
	if len(notes) != len(panes) {
		t.Fatalf("%d notes for %d panes", len(notes), len(panes))
	}
	all := calls(t, r.log)
	var asked []string
	for _, c := range all[r.seen:] {
		if c[0] == "capture-pane" {
			asked = append(asked, c[3])
		}
	}
	r.seen = len(all)
	return notes, asked
}

func screenPanes(program string, n int) []CodexPane {
	var out []CodexPane
	for i := 1; i <= n; i++ {
		out = append(out, CodexPane{Session: fmt.Sprintf("s%d", i), PaneID: fmt.Sprintf("%%%d", i), Program: program, Created: time.Unix(1700000000, 0)})
	}
	return out
}

func TestEveryScreenIsReadInOnePollWhenThereIsTime(t *testing.T) {
	r := newScreenRig(t)
	r.d.ScreenTime = time.Minute
	panes := screenPanes("grok", 30)
	for i := range panes {
		r.show(t, i+1, "idle")
	}
	notes, asked := r.read(t, panes)
	if len(asked) != 30 {
		t.Errorf("%d screens read, want 30", len(asked))
	}
	for i, n := range notes {
		if n.State != "idle" || n.Unread {
			t.Errorf("pane %d: %+v", i+1, n)
		}
	}
}

func TestScreensPastTheTimeAreReadInTurnAndKeepWhatTheyLastSaid(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("grok", 5)
	for i := range panes {
		r.show(t, i+1, "working")
	}
	r.d.ScreenTime = time.Minute
	r.read(t, panes)
	r.d.ScreenTime = time.Nanosecond
	var turns []string
	for range 10 {
		notes, asked := r.read(t, panes)
		if len(asked) != 1 {
			t.Fatalf("%d screens read with no time left, want one", len(asked))
		}
		turns = append(turns, asked[0])
		for i, n := range notes {
			if n.State != "working" {
				t.Errorf("pane %d lost what it last said: %+v", i+1, n)
			}
			if read := panes[i].PaneID == asked[0]; n.Unread == read {
				t.Errorf("pane %d read %v, marked %+v", i+1, read, n)
			}
		}
	}
	if got := strings.Join(turns, " "); got != "%1 %2 %3 %4 %5 %1 %2 %3 %4 %5" {
		t.Errorf("turns %s", got)
	}
}

func TestAScreenNeverReadSaysNothingAndComesFirstNextTime(t *testing.T) {
	r := newScreenRig(t)
	r.d.ScreenTime = time.Nanosecond
	panes := screenPanes("muse", 3)
	for i := range panes {
		r.show(t, i+1, "idle")
	}
	notes, asked := r.read(t, panes)
	if len(asked) != 1 || notes[1].State != "" || !notes[1].Unread || !notes[2].Unread {
		t.Fatalf("asked %v, notes %+v", asked, notes)
	}
	r.read(t, panes)
	notes, _ = r.read(t, panes)
	for i, n := range notes {
		if n.State != "idle" {
			t.Errorf("pane %d after three polls: %+v", i+1, n)
		}
	}
}

func TestAChangedStateIsLookedAtAgainBeforeTheOthers(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("agy", 4)
	for i := range panes {
		r.show(t, i+1, "working")
	}
	r.d.ScreenTime = time.Minute
	r.read(t, panes)
	r.d.ScreenTime = time.Nanosecond
	r.show(t, 1, "idle")
	notes, asked := r.read(t, panes)
	if asked[0] != "%1" || notes[0].State != "idle" || !notes[0].Unsettled {
		t.Fatalf("asked %v, note %+v", asked, notes[0])
	}
	notes, asked = r.read(t, panes)
	if asked[0] != "%1" || notes[0].Unsettled {
		t.Fatalf("the changed state was not confirmed next: asked %v, note %+v", asked, notes[0])
	}
	if _, asked = r.read(t, panes); asked[0] != "%2" {
		t.Errorf("then asked %v, want the one that waited longest", asked)
	}
}

func TestAScreenThatKeepsChangingLeavesTurnsForTheOthers(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("grok", 3)
	for i := range panes {
		r.show(t, i+1, "working")
	}
	r.d.ScreenTime = time.Minute
	r.read(t, panes)
	r.d.ScreenTime = time.Nanosecond
	read := map[string]int{}
	for i := range 12 {
		r.show(t, 1, fmt.Sprintf("state %d", i))
		_, asked := r.read(t, panes)
		read[asked[0]]++
	}
	if read["%2"] < 2 || read["%3"] < 2 {
		t.Errorf("screens read: %v", read)
	}
}

func TestAFailedReadKeepsWhatTheScreenLastSaid(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("opencode", 2)
	r.show(t, 1, "working")
	r.show(t, 2, "idle")
	r.read(t, panes)
	good := r.d.TmuxBin
	r.d.TmuxBin = filepath.Join(t.TempDir(), "no-tmux")
	notes, _ := r.read(t, panes)
	if notes[0].State != "working" || !notes[0].Unread || notes[1].State != "idle" || !notes[1].Unread {
		t.Errorf("after a failed read: %+v", notes)
	}
	r.d.TmuxBin = good
	notes, _ = r.read(t, panes)
	if notes[0].Unread || notes[1].Unread {
		t.Errorf("after tmux answered again: %+v", notes)
	}
}

func TestAnotherAgentInTheSamePaneNeverGetsTheOldOnesState(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("grok", 2)
	r.show(t, 1, "working")
	r.show(t, 2, "working")
	r.read(t, panes)
	r.d.ScreenTime = time.Nanosecond
	for _, change := range []func(*CodexPane){
		func(p *CodexPane) { p.Program = "muse" },
		func(p *CodexPane) { p.Created = p.Created.Add(time.Hour) },
	} {
		next := screenPanes("grok", 2)
		change(&next[0])
		change(&next[1])
		notes, asked := r.read(t, next)
		for i, n := range notes {
			if next[i].PaneID != asked[0] && n.State != "" {
				t.Errorf("a new agent in %s has the old one's state: %+v", next[i].PaneID, n)
			}
		}
	}
	r.read(t, nil)
	notes, _ := r.read(t, panes)
	if notes[0].State != "working" || notes[1].State != "" {
		t.Errorf("after every pane was gone once: %+v", notes)
	}
}

func TestAProgramWhoseScreenSaysNothingIsNeverCaptured(t *testing.T) {
	r := newScreenRig(t)
	if _, asked := r.read(t, screenPanes("mute", 3)); len(asked) != 0 {
		t.Errorf("captured %v", asked)
	}
}
