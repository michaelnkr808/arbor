package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// StartFresh (agents_refresh.go) starts a stopped agent as a NEW
// conversation: no --resume, through the same start again as a resume, under
// the same name and folder, with the skip its caller passes (its own node's),
// and the agent's own name as --name.
func TestStartFreshStartsANewConversationUnderTheSameName(t *testing.T) {
	r, calls := resumeRig(t)
	r.s.agents.Started["boss"] = StartedAgent{At: time.Now()}
	st, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", true)
	if err != nil || len(*calls) != 1 {
		t.Fatalf("start: %+v %v, %d starts", st, err, len(*calls))
	}
	o := (*calls)[0]
	if o.Resume != "" || o.Name != "boss" || o.Dir != r.alpha.Path || !o.SkipPermissions || !o.NameAsSession {
		t.Errorf("options = %+v", o)
	}
	if st.Name != "boss" || st.Pane != "%5" || st.PID != 55 {
		t.Errorf("started %+v", st)
	}
	if _, err := r.s.StartFresh(context.Background(), "", "boss", false); err == nil {
		t.Error("started with no folder")
	}
	// After Arbor was quit and opened again this run has no start record of
	// the agent: the skip its record in the project keeps is passed in.
	delete(r.s.agents.Started, "boss")
	if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", true); err != nil || len(*calls) != 2 || !(*calls)[1].SkipPermissions {
		t.Errorf("skip from the record: %v, starts %+v", err, *calls)
	}
	if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", false); err != nil || len(*calls) != 3 || (*calls)[2].SkipPermissions {
		t.Errorf("no skip recorded anywhere, yet skipped: %v, starts %+v", err, *calls)
	}
}

// The identity it was started with comes back: its prompt, effort and
// permission mode, as a resume gives them back.
func TestStartFreshGivesTheIdentityBack(t *testing.T) {
	r := newRoleRig(t)
	r.recordNode(t, "boss", "Lead", "high", "plan")
	if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", false); err != nil {
		t.Fatal(err)
	}
	o := r.opts[len(r.opts)-1] // the rig's start hook (startAgain goes through it, as for a resume)
	if o.Resume != "" || o.Permission != "plan" || !strings.Contains(strings.Join(o.Args, " "), "--effort high") {
		t.Fatalf("options = %+v", o)
	}
	data, err := os.ReadFile(o.PromptFile)
	if err != nil || !strings.Contains(string(data), "Role words.") {
		t.Errorf("prompt %q: %q %v", o.PromptFile, data, err)
	}
}
