package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *closeEnv) cutByQuit(t *testing.T) {
	t.Helper()
	feed(r.m, r.m.closeQuit())
	if r.m.closing.phase != closeNone {
		t.Fatalf("the quit left the close under way: %v", r.m.closing.phase)
	}
	r.m.claimKeeper = nil
}

func (r *closeEnv) typedInto(t *testing.T, name, text string) {
	t.Helper()
	line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	f, err := os.OpenFile(filepath.Join(filepath.Dir(r.transcript), "sess-"+name+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
}

func (r *closeEnv) startLook(t *testing.T, busy string) string {
	t.Helper()
	was := closeCutEvery
	closeCutEvery = 0
	t.Cleanup(func() { closeCutEvery = was })
	var all []fakeSession
	for _, name := range []string{"boss", "spec", "solo"} {
		s := fakeSession{ID: closeIDs[name], Name: name, Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour}
		if name == busy {
			s = working(closeIDs[name], name, r.a.Path)
		}
		s.SessionID = "sess-" + name
		all = append(all, s)
	}
	r.listing(all...)
	r.poll(t)
	r.m.startNotice = ""
	for _, next := range feed(r.m, r.m.closeCutLook()) {
		messages(next)
	}
	return r.m.startNotice
}

func closeSends(r *closeEnv) int {
	n := 0
	for _, s := range r.send.all() {
		if s.text == CloseText {
			n++
		}
	}
	return n
}

func TestACloseCutAfterItsSummaryIsPickedUpWithoutASecondClose(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.cutByQuit(t)
	r.typedInto(t, "spec", "<command-name>/close</command-name>")
	r.says(t, "spec", closeSummaryText)

	note := r.startLook(t, "")
	if want := "The close of spec was cut short when Arbor quit: its /close finished. :close spec picks it up"; !strings.Contains(note, want) {
		t.Fatalf("start notice %q, want %q", note, want)
	}
	if again := r.startLook(t, ""); again != "" {
		t.Errorf("a second look told it again: %q", again)
	}
	untold, _ := r.m.ws.CloseJournal()
	if e := untold[workspace.CloseKey(r.a.ID, "spec")]; !e.Told {
		t.Errorf("the shown notice was not noted as told: %+v", e)
	}

	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.closePrompt(), "without typing /close again") {
		t.Fatalf("no pick-up question: phase %v prompt %q notice %q", r.m.closing.phase, r.m.closePrompt(), r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if n := closeSends(r); n != 1 {
		t.Errorf("/close was typed %d times in all, want once", n)
	}
	if r.stops != 1 || len(r.starts) != 1 || r.starts[0] != r.a.Path+" spec" {
		t.Fatalf("stops %d starts %v notice %q", r.stops, r.starts, r.m.notice)
	}
	if r.m.ws.HasCloseJournal() {
		all, _ := r.m.ws.CloseJournal()
		t.Errorf("the finished pick-up left its journal entry: %+v", all)
	}
}

func TestACloseCutWhileCloseRunsWaitsForIt(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.cutByQuit(t)
	r.typedInto(t, "spec", "<command-name>/close</command-name>")

	note := r.startLook(t, "spec")
	if want := "The close of spec was cut short when Arbor quit: its /close was still running. :close spec picks it up"; !strings.Contains(note, want) {
		t.Fatalf("start notice %q, want %q", note, want)
	}
	selectAgent(t, r.m, "spec")
	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.closePrompt(), "has not finished") {
		t.Fatalf("no pick-up question: phase %v prompt %q notice %q", r.m.closing.phase, r.m.closePrompt(), r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeWaiting || closeSends(r) != 1 || r.stops != 0 {
		t.Fatalf("after y: phase %v sends %d stops %d notice %q", r.m.closing.phase, closeSends(r), r.stops, r.m.notice)
	}
	r.set(t, "spec", "working")
	if r.stops != 0 {
		t.Fatal("stopped while /close still ran")
	}
	r.finish(t, "spec")
	if closeSends(r) != 1 || r.stops != 1 || len(r.starts) != 1 {
		t.Fatalf("sends %d stops %d starts %v notice %q", closeSends(r), r.stops, r.starts, r.m.notice)
	}
	if r.m.ws.HasCloseJournal() {
		t.Error("the finished pick-up left its journal entry")
	}
}

func TestACloseCutBeforeCloseRanNeverTypesItTwice(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	note := r.startLook(t, "")
	if want := "The close of spec was cut short when Arbor quit before its /close ran. :close spec closes it from the start"; !strings.Contains(note, want) {
		t.Fatalf("start notice %q, want %q", note, want)
	}
	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.closePrompt(), "It runs /close") {
		t.Fatalf("no plain question: %v %q %q", r.m.closing.phase, r.m.closePrompt(), r.m.notice)
	}
	r.typedInto(t, "spec", "<command-name>/close</command-name>")
	closeStep(r.m, pressCmd(r.m, "y"))
	if closeSends(r) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "does not type it again") {
		t.Fatalf("sends %d phase %v notice %q", closeSends(r), r.m.closing.phase, r.m.notice)
	}
}

func TestACutCloseNoticeLostOnTheWayIsToldAgain(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	was, wasTell := closeCutEvery, closeCutTellFor
	closeCutEvery, closeCutTellFor = 0, 0
	t.Cleanup(func() { closeCutEvery, closeCutTellFor = was, wasTell })
	r.poll(t)
	if msgs := messages(r.m.closeCutLook()); len(msgs) != 1 || len(msgs[0].(closeCutMsg).notices) != 1 {
		t.Fatalf("the first look found %v", msgs)
	}
	if note := r.startLook(t, ""); !strings.Contains(note, "cut short") {
		t.Errorf("a notice that never reached the screen was not told again: %q", note)
	}
}

func TestACancelledAndAFinishedCloseLeaveNoJournal(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	if !r.m.ws.HasCloseJournal() {
		t.Fatal("the close wrote no journal entry before typing /close")
	}
	closeStep(r.m, r.m.closeCommand("off"))
	if r.m.ws.HasCloseJournal() {
		t.Error("a cancelled close left its journal entry")
	}
	if note := r.startLook(t, ""); note != "" {
		t.Errorf("a cancelled close is told at the next start: %q", note)
	}
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if len(r.starts) != 1 {
		t.Fatalf("starts %v notice %q", r.starts, r.m.notice)
	}
	if r.m.ws.HasCloseJournal() {
		t.Error("a finished close left its journal entry")
	}
}

func TestACutCloseTwoWindowsOneNoticeOnePickUp(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.cutByQuit(t)
	r.typedInto(t, "spec", "<command-name>/close</command-name>")
	r.says(t, "spec", closeSummaryText)

	one := r.startLook(t, "")
	r.m.claimKeeper = nil
	two := r.startLook(t, "")
	if !strings.Contains(one, "cut short") || two != "" {
		t.Fatalf("notices: first %q second %q", one, two)
	}

	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", r.m.notice)
	}
	key := workspace.CloseKey(r.a.ID, "spec")
	other := workspace.CloseClaim{Token: "other-window", Session: "spec", Until: time.Now().Add(time.Hour)}
	if err := r.m.ws.ClaimClose(key, other, time.Now()); err != nil {
		t.Fatal(err)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "being closed in another window") || r.stops != 0 || closeSends(r) != 1 {
		t.Fatalf("y after the other window: phase %v notice %q stops %d sends %d", r.m.closing.phase, r.m.notice, r.stops, closeSends(r))
	}
	if c, _ := r.m.ws.CloseClaims(time.Now()); c[key].Token != "other-window" {
		t.Errorf("the other window's claim was touched: %+v", c)
	}
}
