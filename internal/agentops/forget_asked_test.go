package agentops

import "testing"

// R's question names its agents by project and node id. Node ids repeat across
// projects: a reload of one project that removed its node at a position closes
// the question, one of another project with a gone node at the same position
// does not.
func TestForgetAskedOnlyCountsTheProjectItAsked(t *testing.T) {
	st, _ := newState(t, newFakeProvider())
	st.restoreAsk = []restoreRef{{Project: "p1", NodeID: "1.1"}, {Project: "p2", NodeID: "1.2"}}
	if st.ForgetAsked("p2", map[string]bool{"1.1": true}) || !st.RestorePending() {
		t.Fatal("a gone node of p2 at a position R asked about in p1 closed the question")
	}
	if !st.ForgetAsked("p1", map[string]bool{"1.1": true}) || st.RestorePending() {
		t.Error("a gone node R asked about did not close the question")
	}
}
