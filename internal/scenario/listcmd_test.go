package scenario

import (
	"encoding/json"
	"strings"
	"testing"
)

// `arbor list --json`, run in a pane beside a running Arbor: a desk with a
// lead, a plain agent and a paused one. The JSON names the same agents, and
// each state is the word the Agents list shows for it.
func TestListJSONMatchesTheAgentsList(t *testing.T) {
	d, pane := open(t)
	lead, _ := makeLead(d, pane)
	plain := startAgent(d, pane)
	paused := startAgent(d, pane)
	pause(d, pane, paused)
	listRow(d, pane, lead, "idle")
	listRow(d, pane, plain, "idle")

	code, out := inLeadPane(d, lead, "list", "--json")
	if code != 0 {
		t.Fatalf("arbor list --json: exit %d\n%s", code, out)
	}
	var doc struct {
		Version int `json:"version"`
		Agents  []struct {
			Name        string `json:"name"`
			Position    string `json:"position"`
			State       string `json:"state"`
			NeedsYou    bool   `json:"needs_you"`
			TmuxSession string `json:"tmux_session"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if doc.Version != 1 || len(doc.Agents) != 3 {
		t.Fatalf("want version 1 and 3 agents:\n%s", out)
	}
	positions := map[string]string{lead: "lead", plain: "", paused: ""}
	for _, a := range doc.Agents {
		want, ok := positions[a.Name]
		if !ok {
			t.Errorf("an agent %q nobody started:\n%s", a.Name, out)
			continue
		}
		if a.Position != want || a.NeedsYou {
			t.Errorf("%s: position %q needs_you %v, want position %q", a.Name, a.Position, a.NeedsYou, want)
		}
		// The state is the word the list's row shows.
		listRow(d, pane, a.Name, strings.ReplaceAll(a.State, "_", " "))
		if (a.State == "paused") != (a.Name == paused) {
			t.Errorf("%s: state %q", a.Name, a.State)
		}
	}

	// The same agents as plain lines, nothing coloured.
	code, text := inLeadPane(d, lead, "list")
	if code != 0 || strings.Contains(text, "\x1b") {
		t.Fatalf("arbor list: exit %d\n%q", code, text)
	}
	for _, name := range []string{lead, plain, paused} {
		if !strings.Contains(text, name) {
			t.Errorf("the plain list lacks %s:\n%s", name, text)
		}
	}
}
