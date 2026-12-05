package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

func catchRig(t *testing.T) (*answerRig, string, string) {
	t.Helper()
	r, _ := labelRig(t)
	a := &r.s.agents
	return r, r.s.agentName(a.Sessions[0]), r.s.agentName(a.Sessions[1])
}

func ago(r *answerRig, d time.Duration) time.Time { return r.s.QuietNow(time.Time{}).Add(-d) }

// Only a handoff between two agents Arbor lists is kept; a message to anything
// else (a subagent, an agent not on the desk) is not.
func TestCatchUpKeepsHandoffsBetweenListedAgentsOnly(t *testing.T) {
	r, n1, n2 := catchRig(t)
	r.s.takeCatchUps(map[string]tokens.CatchUp{"claude:s1": {Handoffs: []tokens.Handoff{
		{ID: "a", Out: true, Other: n2, Text: "to a listed agent", At: ago(r, time.Minute)},
		{ID: "b", Out: true, Other: "nobody-listed", Text: "to a stranger", At: ago(r, time.Minute)},
		{ID: "c", Out: true, Other: n1, Text: "to itself", At: ago(r, time.Minute)},
	}}})
	up := r.s.agents.CatchUps["claude:s1"]
	if len(up.Handoffs) != 1 || up.Handoffs[0].ID != "a" {
		t.Fatalf("kept %+v", up.Handoffs)
	}
}

// The line is the newest of a fresh recap and the latest handoff.
func TestCatchLineIsTheNewestOfRecapAndHandoff(t *testing.T) {
	r, _, n2 := catchRig(t)
	line := func(up tokens.CatchUp) CatchLine {
		r.s.takeCatchUps(map[string]tokens.CatchUp{"claude:s1": up})
		c, ok := r.s.CatchUpOf("claude:s1")
		if !ok {
			return CatchLine{}
		}
		return c
	}
	out := tokens.Handoff{ID: "h1", Out: true, Other: n2, Text: "Run the sweep", At: ago(r, 2*time.Minute)}
	in := tokens.Handoff{ID: "h2", Other: n2, Text: "Sweep is done", At: ago(r, time.Minute)}
	if c := line(tokens.CatchUp{Handoffs: []tokens.Handoff{out}}); c.Text != "→ to "+n2+": Run the sweep" || c.Age != "2m" {
		t.Errorf("handoff out: %+v", c)
	}
	if c := line(tokens.CatchUp{Handoffs: []tokens.Handoff{out, in}}); c.Text != "← from "+n2+": Sweep is done" || c.Age != "1m" {
		t.Errorf("newest handoff: %+v", c)
	}
	if c := line(tokens.CatchUp{Recap: "Waiting on the sweep.", RecapAt: ago(r, 30*time.Second), Handoffs: []tokens.Handoff{out}}); c.Text != "recap: Waiting on the sweep." || c.Age != "now" {
		t.Errorf("a newer recap: %+v", c)
	}
	if c := line(tokens.CatchUp{Recap: "Old plan.", RecapAt: ago(r, 10*time.Minute), Handoffs: []tokens.Handoff{out}}); !strings.HasPrefix(c.Text, "→ to") {
		t.Errorf("an older recap won over a handoff: %+v", c)
	}
	if c := line(tokens.CatchUp{Recap: "Stale.", RecapAt: ago(r, time.Second), RecapStale: true}); c.Text != "" {
		t.Errorf("a stale recap is shown: %+v", c)
	}
	if c := line(tokens.CatchUp{}); c.Text != "" {
		t.Errorf("nothing to show gave a line: %+v", c)
	}
}

// A new handoff is logged once, as names and the summary only; one from before
// Arbor first looked, or seen again, is not.
func TestNewHandoffsAreLoggedOnce(t *testing.T) {
	r, n1, n2 := catchRig(t)
	fh := r.s.host.(*fakeHost)
	old := tokens.Handoff{ID: "old", Out: true, Other: n2, Text: "ancient", At: ago(r, time.Hour)}
	r.s.takeCatchUps(map[string]tokens.CatchUp{"claude:s1": {Handoffs: []tokens.Handoff{old}}})
	if len(fh.logs) != 0 {
		t.Fatalf("an old handoff was logged: %q", fh.logs)
	}
	fresh := tokens.Handoff{ID: "new", Out: true, Other: n2, Text: "Run the sweep", At: r.s.QuietNow(time.Time{}).Add(time.Second)}
	reply := tokens.Handoff{ID: "rep", Other: n1, Text: "this is the receiving side of the same message", At: fresh.At}
	for i := 0; i < 3; i++ {
		r.s.takeCatchUps(map[string]tokens.CatchUp{
			"claude:s1": {Handoffs: []tokens.Handoff{fresh, old}},
			"claude:s2": {Handoffs: []tokens.Handoff{reply}},
		})
	}
	want := n1 + " → " + n2 + ": Run the sweep"
	if len(fh.logs) != 1 || fh.logs[0] != want {
		t.Fatalf("logs = %q, want one %q", fh.logs, want)
	}
}

// readCatchUps reads each Claude target's file through the cache and skips Codex.
func TestReadCatchUpsReadsClaudeTargets(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/s.jsonl"
	line := `{"type":"system","subtype":"away_summary","content":"Doing the thing.","timestamp":"` + time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano) + `","uuid":"r"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readCatchUps(&tokens.Cache{}, []tokenTarget{
		{Key: "claude:x", Path: func() string { return path }},
		{Key: "codex:y", Codex: true, Path: func() string { return path }},
	})
	if len(got) != 1 || got["claude:x"].Recap != "Doing the thing." {
		t.Fatalf("got %+v", got)
	}
}
