package main

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestSendReachesAGrokBuildAndAMuseCodeAgentAndTheyCanAnswer(t *testing.T) {
	e := newReqEnv(t)
	e.now = time.Now()
	gk, mu := programs.ByID(programs.IDGrok).Runtime, programs.ByID(programs.IDMuse).Runtime
	e.saveAgents(t, e.project.ID,
		agentRecord("boss", tree.RuntimeClaude, ""),
		agentRecord("gk", gk, ""),
		agentRecord("mu", mu, ""),
	)
	e.paneOf["%5"], e.paneOf["%6"] = "gk", "mu"
	e.sessions["boss"], e.sessions["gk"], e.sessions["mu"] = true, true, true
	sendPanes["gk"], sendPanes["mu"] = "%5", "%6"
	t.Cleanup(func() { delete(sendPanes, "gk"); delete(sendPanes, "mu") })
	if code, _, errOut := e.send("%1", "", "nobody", "hi"); code != 1 || !strings.Contains(errOut, "the ones it reaches are: gk, mu") {
		t.Errorf("code %d err %q", code, errOut)
	}
	for _, to := range []string{"gk", "mu"} {
		if code, out, errOut := e.send("%1", "", to, "please", "run", "the", "tests"); code != 0 || !strings.Contains(out, "Sent to "+to+"'s mailbox") {
			t.Fatalf("%s: code %d out %q err %q", to, code, out, errOut)
		}
	}
	if code, _, errOut := e.send("%5", "done\n", "mu", "-"); code != 0 {
		t.Fatalf("gk to mu: %q", errOut)
	}
	if code, _, errOut := e.send("%6", "", "boss", "done too"); code != 0 {
		t.Fatalf("mu to boss: %q", errOut)
	}
	_, mail, problem := e.ws.LoadHeldMail()
	if problem != "" || len(mail) != 4 {
		t.Fatalf("mail %+v problem %q", mail, problem)
	}
	want := [][3]string{{"boss", "gk", "please run the tests"}, {"boss", "mu", "please run the tests"}, {"gk", "mu", "done"}, {"mu", "boss", "done too"}}
	for i, w := range want {
		if m := mail[i]; m.From != w[0] || m.To != w[1] || m.Text != w[2] {
			t.Errorf("mail %d: %+v, want %v", i, m, w)
		}
	}
}
