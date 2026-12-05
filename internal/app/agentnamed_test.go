package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// The review: two agents of the same name made :restart NAME say
// "put the cursor on one and type :restart", which restarts every idle
// agent. Now the refusal names the qualified forms, and they pick.
func TestPickNamedWithDuplicateNamesForCloseAndRestart(t *testing.T) {
	rows := []agentsview.RestartRow{
		{Key: "k1", Name: "fern", Project: "Alpha"},
		{Key: "k2", Name: "fern", Project: "Beta"},
		{Key: "k3", Name: "oak", Project: "Alpha"},
		{Key: "k4", Name: "Write the docs", Project: "Alpha", Worker: true},
		{Key: "k5", Name: "twin", Project: "Gamma"},
		{Key: "k6", Name: "twin", Project: "Gamma"},
	}
	for _, word := range []string{"close", "restart"} {
		key, why := pickNamed(rows, "fern", word)
		if key != "" || !strings.Contains(why, ":"+word+" Alpha/fern or :"+word+" Beta/fern") {
			t.Errorf("%s fern: key %q why %q", word, key, why)
		}
		if strings.Contains(why, "cursor") {
			t.Errorf("%s fern: the refusal sends the owner to the cursor: %q", word, why)
		}
		if key, why := pickNamed(rows, "beta/FERN", word); key != "k2" {
			t.Errorf("%s beta/FERN: key %q why %q", word, key, why)
		}
		if key, why := pickNamed(rows, "Gamma/fern", word); key != "" || !strings.Contains(why, "No agent is named fern in Gamma") {
			t.Errorf("%s Gamma/fern: key %q why %q", word, key, why)
		}
		if key, _ := pickNamed(rows, "OAK", word); key != "k3" {
			t.Errorf("%s OAK: key %q", word, key)
		}
		if key, why := pickNamed(rows, "write the docs", word); key != "" || !strings.Contains(why, "crew worker") {
			t.Errorf("%s a worker: key %q why %q", word, key, why)
		}
		_, why = pickNamed(rows, "twin", word)
		if word == "restart" && (strings.Contains(why, "cursor") || !strings.Contains(why, "can't tell them apart")) {
			t.Errorf("restart twin: %q", why)
		}
		if word == "close" && !strings.Contains(why, "cursor") {
			t.Errorf("close twin: %q", why)
		}
	}
}
