package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// damageClaims writes a damaged claims file and returns its bytes.
func damageClaims(t *testing.T, w *Workspace, now time.Time) []byte {
	t.Helper()
	if err := os.MkdirAll(w.Home(), 0o700); err != nil {
		t.Fatal(err)
	}
	damaged := []byte(`{"claims": {"p1/lead": {"token": "other-window", "until": "` + now.Add(time.Hour).UTC().Format(time.RFC3339) + `"}`)
	if err := os.WriteFile(w.closeClaimPath(), damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	return damaged
}

// movedClaims is the damaged files moved aside in the home.
func movedClaims(t *testing.T, w *Workspace) []string {
	t.Helper()
	moved, _ := filepath.Glob(filepath.Join(w.Home(), "refresh-claims.damaged-*.json"))
	return moved
}

// A damaged close-claims file is neither left broken nor silently emptied: it
// is moved aside under a dated name, the claim goes into a fresh file, and the
// owner is told which file was moved.
func TestADamagedCloseClaimFileIsMovedAside(t *testing.T) {
	w := newWS(t)
	now := time.Now()
	damaged := damageClaims(t, w, now)
	if err := w.ClaimClose(CloseKey("p1", "spec"), CloseClaim{Token: "mine", Until: now.Add(time.Hour)}, now); err != nil {
		t.Fatalf("claim on a damaged file: %v", err)
	}
	moved := movedClaims(t, w)
	if len(moved) != 1 {
		t.Fatalf("moved aside: %v", moved)
	}
	if data, _ := os.ReadFile(moved[0]); !bytes.Equal(data, damaged) {
		t.Errorf("the moved file is not the damaged one: %s", data)
	}
	claims, err := w.CloseClaims(now)
	if err != nil || len(claims) != 1 || claims[CloseKey("p1", "spec")].Token != "mine" {
		t.Errorf("the fresh file: %+v %v", claims, err)
	}
	said := w.TakeCloseClaimNotices()
	if len(said) != 1 || !strings.Contains(said[0], moved[0]) {
		t.Errorf("notice %q does not name %s", said, moved[0])
	}
	if again := w.TakeCloseClaimNotices(); len(again) != 0 {
		t.Errorf("the notice came twice: %q", again)
	}
}

// The autopilot and the lead nudge ask ClosingAgent: a damaged file does not
// make every agent count as being closed; it is moved aside and read fresh. A
// file that can't be read at all still counts as held.
func TestClosingAgentHealsADamagedFile(t *testing.T) {
	w := newWS(t)
	now := time.Now()
	damageClaims(t, w, now)
	if w.ClosingAgent("solo", "%1", now) {
		t.Error("a damaged file counts every agent as being closed")
	}
	if len(movedClaims(t, w)) != 1 || len(w.TakeCloseClaimNotices()) != 1 {
		t.Error("the damaged file was not moved aside with a notice")
	}
	if _, err := w.CloseClaims(now); err != nil {
		t.Errorf("no fresh file: %v", err)
	}

	if err := os.Chmod(w.closeClaimPath(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(w.closeClaimPath(), 0o600) })
	if _, err := os.ReadFile(w.closeClaimPath()); err == nil {
		t.Skip("running as a user who reads any file")
	}
	if !w.ClosingAgent("solo", "%1", now) {
		t.Error("a file that can't be read counts as not held")
	}
}

// A renewal (ClaimClose with the same token) brings back a claim the file no
// longer holds, as after a damaged file was moved aside.
func TestARenewalBringsBackAMissingClaim(t *testing.T) {
	w := newWS(t)
	now := time.Now()
	key := CloseKey("p1", "lead")
	claim := CloseClaim{Token: "other-window", Session: "lead", Until: now.Add(time.Hour)}
	if err := w.ClaimClose(key, claim, now); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.closeClaimPath(), []byte(`{"claims": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	claim.Until = now.Add(2 * time.Hour)
	if err := w.ClaimClose(key, claim, now); err != nil {
		t.Fatalf("renewal: %v", err)
	}
	if c, _ := w.CloseClaims(now); c[key].Token != "other-window" || !c[key].Until.Equal(claim.Until) {
		t.Errorf("the claim did not come back: %+v", c)
	}
}

// FindCloseClaim and ClosingAgent are one rule: a claim holds the agent in
// its tmux session (any spelling of the name) or its pane.
func TestFindCloseClaimMatchesBySessionOrPane(t *testing.T) {
	claims := map[string]CloseClaim{"p/a": {Token: "t", Session: "lead.one", Pane: "%7"}}
	for _, c := range []struct {
		session, pane string
		held          bool
	}{{"lead-one", "", true}, {"", "%7", true}, {"other", "%8", false}, {"", "", false}} {
		if _, ok := FindCloseClaim(claims, c.session, c.pane); ok != c.held {
			t.Errorf("FindCloseClaim(%q, %q) = %v, want %v", c.session, c.pane, ok, c.held)
		}
	}
}
