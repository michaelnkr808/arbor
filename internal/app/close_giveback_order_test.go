package app

import (
	"strings"
	"testing"
	"time"
)

func TestWRightAfterACloseEndsIsNotRefusedByItsOwnClaimBeforeTheGiveBackRuns(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	claimKey, token := r.m.closing.claimKey, r.m.closing.token
	if claims, err := r.m.ws.CloseClaims(time.Now()); err != nil || claims[claimKey].Token != token {
		t.Fatalf("the close wrote no claim: %v %v", claims, err)
	}
	release := r.m.closeClear(&r.m.closing)
	if release == nil {
		t.Fatal("the close gave no give-back command")
	}
	if claims, _ := r.m.ws.CloseClaims(time.Now()); claims[claimKey].Token != token {
		t.Fatal("the claim went back before its command ran")
	}
	selectAgent(t, r.m, "spec")
	row, _ := r.m.agents.CursorRow()
	acted := false
	r.m.oneOnAgent(row, "w", func() { acted = true })
	if !acted || strings.Contains(r.m.notice, "close claim") {
		t.Errorf("w right after the close ended was refused: %q", r.m.notice)
	}
	if msg := release(); msg != nil {
		t.Fatalf("give-back: %#v", msg)
	}
	if claims, _ := r.m.ws.CloseClaims(time.Now()); claims[claimKey].Token != "" {
		t.Errorf("the claim is still in the file after the give-back: %v", claims)
	}
}
