package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// A put-back asked for by another computer (putback_request.go): arbor attach
// leaves a request, and the Arbor that shows that pane puts it back as Esc
// does.

// putBackMsgs runs one look for requests and returns the put-backs it asked for.
func putBackMsgs(m *Model) []agentsview.PutBackRequestMsg {
	var out []agentsview.PutBackRequestMsg
	for _, msg := range runBatch(m.waitTick()) {
		if p, ok := msg.(agentsview.PutBackRequestMsg); ok {
			out = append(out, p)
		}
	}
	return out
}

func TestPutBackRequestPutsTheShownAgentBackLikeEsc(t *testing.T) {
	sc, sb, _ := adoptScene(t) // %9 is shown beside Arbor
	home := sc.m.ws.Home()
	now := time.Unix(1_700_000_000, 0)
	sc.m.wait.now = func() time.Time { return now }

	// A request for a pane this Arbor does not show is another window's: left
	// alone.
	if err := RequestPutBack(home, "%5", now); err != nil {
		t.Fatal(err)
	}
	if got := putBackMsgs(sc.m); len(got) != 0 {
		t.Fatalf("a request for another pane asked for %v", got)
	}
	if _, err := os.Stat(putBackRequestPath(home, "%5")); err != nil {
		t.Errorf("another pane's request was taken: %v", err)
	}

	// The shown pane's request is taken once, private while it waits.
	if err := RequestPutBack(home, "%9", now); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(putBackRequestPath(home, "%9"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("request file: %v %v", info, err)
	}
	got := putBackMsgs(sc.m)
	if len(got) != 1 || got[0].Pane != "%9" {
		t.Fatalf("put-backs asked for: %v", got)
	}
	if _, err := os.Stat(putBackRequestPath(home, "%9")); !os.IsNotExist(err) {
		t.Errorf("the request is still there after it was taken: %v", err)
	}
	if again := putBackMsgs(sc.m); len(again) != 0 {
		t.Errorf("the request counted twice: %v", again)
	}
	hides := sb.hides
	sc.m.Update(got[0])
	if sb.hides != hides+1 {
		t.Fatalf("hides %d, want one more than %d", sb.hides, hides)
	}
	if !strings.Contains(sc.m.notice, "back where it came from (another computer opened it)") {
		t.Errorf("notice = %q", sc.m.notice)
	}
}

// A put-back never costs half-typed text: while something that takes typing
// is open (the rule of the jump request, waitBusy), the request is answered
// "busy" and the agent stays, also after the box closes.
func TestPutBackRequestWaitsWhileSomethingTakesTyping(t *testing.T) {
	sc, sb, _ := adoptScene(t) // %9 is shown
	home := sc.m.ws.Home()
	now := time.Unix(1_700_000_000, 0)
	sc.m.wait.now = func() time.Time { return now }
	sc.m.view = common.ViewSettings // the Settings page takes typing
	if !sc.m.waitBusy() {
		t.Fatal("the Settings page does not count as busy")
	}
	if err := RequestPutBack(home, "%9", now); err != nil {
		t.Fatal(err)
	}
	hides := sb.hides
	if got := putBackMsgs(sc.m); len(got) != 0 {
		t.Fatalf("a put-back while Settings is open: %v", got)
	}
	if !PutBackBusy(home, "%9") {
		t.Fatal("the request was not answered busy, so attach would wait in vain")
	}
	if sc.m.notice != putBackBusyNote {
		t.Errorf("notice = %q", sc.m.notice)
	}
	sc.m.view = common.ViewAgents
	if got := putBackMsgs(sc.m); len(got) != 0 {
		t.Errorf("an answered request was acted on later: %v", got)
	}
	if sb.hides != hides {
		t.Errorf("hides %d, want %d", sb.hides, hides)
	}
	if CancelPutBack(home, "%9") {
		t.Error("the answered request was gone before attach removed it")
	}
}

func TestPutBackRequestForAPaneNoLongerShownDoesNothing(t *testing.T) {
	sc, sb, _ := adoptScene(t) // %9 is shown, not %4
	hides := sb.hides
	sc.m.Update(agentsview.PutBackRequestMsg{Pane: "%4"})
	if sb.hides != hides {
		t.Errorf("a put-back for %%4 hid %%9")
	}
}

func TestStalePutBackRequestIsRemovedAndIgnored(t *testing.T) {
	sc, sb, _ := adoptScene(t)
	home := sc.m.ws.Home()
	now := time.Unix(1_700_000_000, 0)
	sc.m.wait.now = func() time.Time { return now }
	for _, at := range []time.Time{now.Add(-PutBackRequestFreshFor - time.Second), now.Add(PutBackRequestFreshFor + time.Second)} {
		if err := RequestPutBack(home, "%9", at); err != nil {
			t.Fatal(err)
		}
		if got := putBackMsgs(sc.m); len(got) != 0 {
			t.Errorf("a request made at %v (now %v) asked for %v", at, now, got)
		}
		if _, err := os.Stat(putBackRequestPath(home, "%9")); !os.IsNotExist(err) {
			t.Errorf("the old request is still there: %v", err)
		}
	}
	// A damaged one, and one whose content names another pane, likewise.
	for _, body := range []string{"{not json", `{"at":"` + now.Format(time.RFC3339Nano) + `","pane":"%5"}`} {
		if err := os.WriteFile(putBackRequestPath(home, "%9"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := putBackMsgs(sc.m); len(got) != 0 {
			t.Errorf("%q asked for %v", body, got)
		}
	}
	if sb.hides != 0 {
		t.Errorf("hides = %d", sb.hides)
	}
}

func TestSweepRemovesOnlyOldPutBackRequests(t *testing.T) {
	home := t.TempDir()
	now := time.Unix(1_700_000_000, 0)
	if err := RequestPutBack(home, "%5", now.Add(-time.Minute)); err != nil { // its attach was cut off
		t.Fatal(err)
	}
	if err := RequestPutBack(home, "%6", now); err != nil { // another window's, still waiting
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "putback-request-7.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	sweepPutBackRequests(home, now)
	for pane, want := range map[string]bool{"%5": false, "%6": true, "%7": false} {
		_, err := os.Stat(putBackRequestPath(home, pane))
		if (err == nil) != want {
			t.Errorf("%s: there %v, want %v", pane, err == nil, want)
		}
	}
}

func TestPutBackRequestNamesOnlyPaneIDs(t *testing.T) {
	home := t.TempDir()
	for _, pane := range []string{"", "%", "12", "%1/2", "%../x", "%12a", "@3"} {
		if err := RequestPutBack(home, pane, time.Now()); err == nil {
			t.Errorf("%q: accepted", pane)
		}
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
	if got := putBackRequestPath(home, "%12"); got != filepath.Join(home, "putback-request-12.json") {
		t.Errorf("path = %q", got)
	}
	if !CancelPutBack(home, "%12") {
		t.Error("cancelling a request that is not there: want taken (gone)")
	}
	if err := RequestPutBack(home, "%12", time.Now()); err != nil {
		t.Fatal(err)
	}
	if CancelPutBack(home, "%12") {
		t.Error("cancelling a waiting request: want not taken")
	}
}
