package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The --name of a hand relaunch matches a record by its session, its title, or
// the name it was asked to start under when the session has it with a clash
// suffix; never by cutting digits off the session's name.
func TestARelaunchMatchesTheAskedNameNotTheShape(t *testing.T) {
	for _, c := range []struct {
		session, asked, name string
		want                 bool
	}{
		{"arb-2", "arb", "arb", true},
		{"arb-97", "arb-97", "arb", false},
		{"arb-97", "", "arb", false},
		{"arb-97", "arb-97", "arb-97", true},
	} {
		n := staleNode{Session: c.session, Asked: c.asked}
		if got := relaunchNamed(n, c.name); got != c.want {
			t.Errorf("session %q asked %q, --name %q: %v, want %v", c.session, c.asked, c.name, got, c.want)
		}
	}
}

// Two projects keep a record under the same tmux session name "x-2": this
// project's (a record saved before the asked name was kept) and another
// project's, asked as "x". w on this project's agent must not read the other
// project's asked name and rename it to "x".
func TestWReadsTheAskedNameOfItsOwnProjectOnly(t *testing.T) {
	r, calls := resumeRig(t)
	mine, err := r.h.tree.AddAgentNode(tree.RootID, "x-2", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	mine.ClaudeID, mine.Process.TmuxSession, mine.Kept = "term-mine", "x-2", true
	other := tree.NewManager("beta")
	theirs, err := other.AddAgentNode(tree.RootID, "x", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	theirs.ClaudeID, theirs.Process.TmuxSession, theirs.AskedName, theirs.Paused = "term-theirs", "x-2", "x", true
	r.h.others = append(r.h.others, ProjectTree{ID: "beta-123", Tree: other})
	r.s.syncRoles()
	r.s.RefreshNameClaims()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "x-2", false); err != nil {
		t.Fatal(err)
	}
	// Both records hold x-2, so the start takes another name on x-2 itself;
	// never the other project's asked name x.
	if o := (*calls)[0]; o.Name == "x" || o.Again != "" {
		t.Errorf("w took the other project's asked name: options = %+v", o)
	}
	// Its own project's record, asked as x, does bring it back.
	mine.AskedName = "x"
	r.s.syncRoles()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "x-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Name != "x" {
		t.Errorf("w with its own record asked as x: options = %+v", o)
	}
}

// A record that holds "arb-97" (paused) while w starts another record's
// agent asked "arb-97" again: the start lands on "arb-97-2", never "arb-2".
func TestAStartAgainBesideARecordHoldingTheNameKeepsItsDigits(t *testing.T) {
	r, calls := resumeRig(t)
	held, err := r.h.tree.AddAgentNode(tree.RootID, "arb-97", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	held.ClaudeID, held.Process.TmuxSession, held.AskedName, held.Paused = "term-held", "arb-97", "arb-97", true
	askedRecord(t, r, "arb-97", "arb-97") // a second record under the name: the one w starts
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "arb-97", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "arb-97-2" {
		t.Errorf("options = %+v, want arb-97-2", o)
	}
	// A new start asked "arb-97" while the paused record keeps it.
	if got := r.s.freeName("arb-97"); got != "arb-97-2" {
		t.Errorf("a new start asked arb-97 got %q, want arb-97-2", got)
	}
}
