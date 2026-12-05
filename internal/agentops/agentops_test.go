package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// ---- sending and streaming ----

// ---- branch and fold ----

// ---- the Fold and Worker roles choose the provider ----

func roleHost(t *testing.T, st *State, h *fakeHost) *[]string {
	t.Helper()
	h.ws = workspace.Open(t.TempDir())
	if _, err := h.ws.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	var built []string
	st.Factory = func(id, model, effort string) (llm.Provider, error) {
		built = append(built, id+"|"+model+"|"+effort)
		return newFakeProvider("ok"), nil
	}
	return &built
}

func TestTheFoldRoleChoosesItsOwnBackendAndModel(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	built := roleHost(t, st, h)
	h.effort = "high"
	if _, err := st.ProviderForRole("fold"); err != nil { // the name is matched ignoring case
		t.Fatal(err)
	}
	if want := "claudecode|haiku|high"; len(*built) != 1 || (*built)[0] != want {
		t.Errorf("built = %v, want [%s]", *built, want)
	}
}

func TestWithoutARoleTheCurrentProviderIsUsedSilently(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	roleHost(t, st, h)
	current := newFakeProvider("mine")
	p, err := st.providerForJob("Nonesuch", func() (llm.Provider, error) { return current, nil })
	if err != nil || p != llm.Provider(current) || h.notice != "" {
		t.Errorf("provider %v, err %v, notice %q", p, err, h.notice)
	}
	if _, err := st.ProviderForRole("Nonesuch"); err != ErrNoRole {
		t.Errorf("err = %v, want ErrNoRole", err)
	}
}

func TestARoleWhoseBackendIsNotReadyFallsBackAndSaysSo(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	built := roleHost(t, st, h)
	h.notReady[keys.ClaudeCode] = "claude not found"
	current := newFakeProvider("mine")
	p, err := st.foldProvider(func() (llm.Provider, error) { return current, nil })
	if err != nil || p != llm.Provider(current) {
		t.Fatalf("provider %v, err %v", p, err)
	}
	if !strings.Contains(h.notice, "isn't ready (claude not found)") || !strings.HasSuffix(h.notice, "using your current provider") {
		t.Errorf("notice = %q", h.notice)
	}
	if len(*built) != 0 {
		t.Errorf("a provider was built for a backend that is not ready: %v", *built)
	}
}

// ---- workers and approval ----

// ---- Claude Code sessions as nodes ----

func TestClaudeNodesFollowTheirSessionsAndEndAfterThreeMisses(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	node := startedNode(t, h, tree.RootID, "arbor-fix", "sess-1", "/tmp/wt", string(claudecode.StateIdle))

	st.SyncClaudeNodes(time.Now()) // no poll has worked yet: nothing is judged
	if h.misses["sess-1"] != 0 || node.Status == tree.StatusKilled {
		t.Fatal("a node was judged before any poll worked")
	}

	h.polled = true
	h.sessions = []claudecode.Session{{ID: "sess-1", State: claudecode.StateWorking}}
	st.SyncClaudeNodes(time.Now())
	if node.Status != tree.StatusRunning || node.ClaudeState != string(claudecode.StateWorking) {
		t.Errorf("working session: status %s, state %q", node.Status, node.ClaudeState)
	}

	h.sessions = []claudecode.Session{{ID: "sess-1", State: claudecode.StateNeedsYou}}
	st.SyncClaudeNodes(time.Now())
	if node.Status != tree.StatusWaiting {
		t.Errorf("needs-you session: status %s", node.Status)
	}
	if got := strings.Join(h.events, "|"); !strings.Contains(got, `Claude session "arbor-fix" needs you`) {
		t.Errorf("log = %v", h.events)
	}

	h.sessions = nil // claude no longer lists it
	for i := 1; i <= 2; i++ {
		st.SyncClaudeNodes(time.Now())
		if node.Status == tree.StatusKilled {
			t.Fatalf("the node ended after %d missing polls", i)
		}
	}
	st.SyncClaudeNodes(time.Now())
	if node.Status != tree.StatusKilled {
		t.Errorf("status after three misses = %s, want killed", node.Status)
	}
	if st.ClaudeNodeFor("sess-1") != nil {
		t.Error("a removed node is still found as live")
	}
}

// ---- pure helpers ----
