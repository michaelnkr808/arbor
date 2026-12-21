package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const closeLine = "<command-message>close</command-message>\n<command-name>/close</command-name>"

func TestAPickUpWithoutTheCloseLineIsAPlainClose(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", "please fix the login bug")
	r.says(t, "spec", "Fixed it.")
	if note := r.startLook(t, ""); !strings.Contains(note, "before its /close ran") {
		t.Fatalf("start notice %q", note)
	}
	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.closePrompt(), "It runs /close") {
		t.Fatalf("not a plain close: %v %q %q", r.m.closing.phase, r.m.closePrompt(), r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if closeSends(r) != 2 || r.m.closing.phase != closeWaiting {
		t.Fatalf("sends %d phase %v notice %q", closeSends(r), r.m.closing.phase, r.m.notice)
	}
}

func TestSummaryLabelsWithoutTheCloseLineStopNothing(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", "how far are we?")
	r.says(t, "spec", "Git: two commits ahead of main\nOpen loops: the flaky test in ci")
	if note := r.startLook(t, ""); !strings.Contains(note, "before its /close ran") {
		t.Fatalf("start notice %q", note)
	}
	colon(r.m, "close spec")
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.stops != 0 || closeSends(r) != 2 {
		t.Fatalf("stops %d sends %d notice %q", r.stops, closeSends(r), r.m.notice)
	}
}

func TestAPickUpIsCheckedAgainAtY(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	r.says(t, "spec", closeSummaryText)
	r.startLook(t, "")
	colon(r.m, "close spec")
	if r.m.closing.pick != pickStop {
		t.Fatalf("no pick-up: %v %q", r.m.closing.pick, r.m.notice)
	}
	var all []fakeSession
	for _, name := range []string{"boss", "spec", "solo"} {
		s := fakeSession{ID: closeIDs[name], Name: name, Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-" + name}
		if name == "spec" {
			s.SessionID = "sess-cleared"
		}
		all = append(all, s)
	}
	r.listing(all...)
	r.poll(t)
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.stops != 0 || closeSends(r) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "changed since the question") {
		t.Fatalf("stops %d sends %d phase %v notice %q", r.stops, closeSends(r), r.m.closing.phase, r.m.notice)
	}
}

func TestAPickUpCutByAQuitIsToldAgain(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	r.startLook(t, "")
	colon(r.m, "close spec")
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeWaiting {
		t.Fatalf("no pick-up: %v %q", r.m.closing.phase, r.m.notice)
	}
	r.cutByQuit(t)
	if note := r.startLook(t, ""); !strings.Contains(note, "its /close was still running") {
		t.Fatalf("a cut pick-up was not told: %q", note)
	}
	colon(r.m, "close spec")
	closeStep(r.m, pressCmd(r.m, "y"))
	closeStep(r.m, r.m.closeCommand("off"))
	if note := r.startLook(t, ""); note != "" {
		t.Errorf("a cancelled pick-up is told as cut by a quit: %q", note)
	}
	if closeSends(r) != 1 {
		t.Errorf("/close typed %d times", closeSends(r))
	}
}

func TestABusyPickUpTakesTheLiveFolder(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	if err := r.m.ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
		for k, e := range all {
			e.Dir = filepath.Join(t.TempDir(), "elsewhere")
			all[k] = e
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r.startLook(t, "spec")
	colon(r.m, "close spec")
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeWaiting {
		t.Fatalf("no pick-up: %v %q", r.m.closing.phase, r.m.notice)
	}
	r.finish(t, "spec")
	if len(r.starts) != 1 || r.starts[0] != r.a.Path+" spec" {
		t.Fatalf("starts %v notice %q", r.starts, r.m.notice)
	}
}

func TestADamagedJournalTypesNothing(t *testing.T) {
	r := newCloseEnv(t)
	path := filepath.Join(r.m.ws.Home(), workspace.CloseJournalFile)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if r.m.closing.phase == closeConfirm {
		closeStep(r.m, pressCmd(r.m, "y"))
	}
	if closeSends(r) != 0 || !strings.Contains(r.m.notice, workspace.CloseJournalFile) {
		t.Fatalf("sends %d notice %q", closeSends(r), r.m.notice)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the damaged journal was overwritten: %q", data)
	}
}

func TestMaybeTypedNeverLeadsToASecondClose(t *testing.T) {
	r := newCloseEnv(t)
	r.send.fail = autopilot.ErrMaybeSent
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	if !strings.Contains(r.m.notice, "may have been typed") {
		t.Fatalf("notice %q", r.m.notice)
	}
	r.send.fail = nil
	colon(r.m, "close spec")
	if r.m.closing.phase == closeConfirm {
		closeStep(r.m, pressCmd(r.m, "y"))
	}
	if closeSends(r) != 0 || r.m.closing.phase != closeNone {
		t.Fatalf("typed again after a may-have-been-typed: sends %d phase %v notice %q", closeSends(r), r.m.closing.phase, r.m.notice)
	}
	r.typedInto(t, "spec", closeLine)
	colon(r.m, "close spec")
	if r.m.closing.pick != pickWait {
		t.Fatalf("the /close that went in is not picked up: %v %q", r.m.closing.pick, r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if closeSends(r) != 0 || r.m.closing.phase != closeWaiting {
		t.Fatalf("sends %d phase %v notice %q", closeSends(r), r.m.closing.phase, r.m.notice)
	}
}
