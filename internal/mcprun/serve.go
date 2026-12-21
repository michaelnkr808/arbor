package mcprun

import "time"

// ServeKey is the fingerprint a server of Arbor's own tools writes its record
// under, with the agent's tmux session as the name.
const ServeKey = "serve"

// WriteServe records that a server of Arbor's own tools answered the first
// request of the agent in the tmux session name, at at.
func WriteServe(home, name string, at time.Time) error {
	return writeRecord(home, Record{Fingerprint: ServeKey, Name: name, State: StateStart, At: at})
}
