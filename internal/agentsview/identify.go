package agentsview

import (
	"context"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// identifyTries and identifyPause are how often, and how far apart, the
// Identifier asks again when ps or tmux gives no answer right after a start:
// a few tries, well under a second in all (agent-tracking.md, "Records are whole when written"). Tests shorten them.
var (
	identifyTries = 4
	identifyPause = 100 * time.Millisecond
)

// Identifier returns what reads, right after Arbor started an agent, the
// start time of the process tmux gave its pane and which tmux server it runs
// on: what its record is bound by from then on (internal/tracking
// WriteProcess). ps and tmux are asked again a few times when they give no
// answer (identifyTries, identifyPause); what is still "" after that is left
// for the next poll: the record is written with its identity unknown, no
// stop key acts on it, and the poll that binds it (rule row 6b) reads it.
// Call Identifier on the screen thread, where it reads the model; the
// function it returns reads nothing of the model and blocks briefly, so call
// that from a command, never from Update.
func (m *State) Identifier() func(ctx context.Context, pid int) (start, server string) {
	_, ps := m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	desk := m.desk
	tries, pause := identifyTries, identifyPause
	return func(ctx context.Context, pid int) (start, server string) {
		if pid <= 1 {
			return "", ""
		}
		for i := 0; i < tries; i++ {
			if i > 0 {
				select {
				case <-ctx.Done():
					return start, server
				case <-time.After(pause):
				}
			}
			if start == "" {
				start, _ = ps(pid) // tmux has just answered with this pid: it runs, or it already ended
			}
			if server == "" && desk != nil && desk.Available() {
				if s, running, _, err := desk.ServerStartNotes(ctx); err == nil && running {
					server = s
				}
			}
			if start != "" && (server != "" || desk == nil || !desk.Available()) {
				break
			}
		}
		return start, server
	}
}
