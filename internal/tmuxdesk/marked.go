package tmuxdesk

import (
	"context"
	"strings"
)

// MarkedOrigins is every pane an Arbor has moved beside itself right now,
// with the name of the session it came from (its @arbor-origin mark), read
// with one list-panes and nothing else, so a read-only Desk can ask it.
//
// The idea in plain words: while an Arbor shows an agent, tmux says the
// agent's pane belongs to that Arbor's session. The Arbor that moved it knows
// better (its own Origins), but another reader of the same tmux, such as
// `arbor report` for another computer, only has the mark on the pane. With
// it the agent keeps its own name everywhere. nil when tmux can't be asked.
func (d *Desk) MarkedOrigins(ctx context.Context) map[string]string {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t#{"+originOption+"}")
	if err != nil {
		return nil
	}
	origins := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		id, text, found := strings.Cut(line, "\t")
		if !found || strings.TrimSpace(text) == "" || !paneIDPattern.MatchString(id) {
			continue
		}
		if mk, ok := parseMarker(text); ok {
			origins[id] = mk.Session
		}
	}
	return origins
}
