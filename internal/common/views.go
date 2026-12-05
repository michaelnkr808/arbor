package common

// ViewKind says which of the left pane's views is showing.
type ViewKind int

// The views. The one screen is the Agents view, the zero value; Settings is a
// panel opened from ":" (it runs on the old view's code).
const (
	ViewAgents ViewKind = iota
	ViewSettings
)

// Focus says which pane receives key presses.
type Focus int

// The two panes that can have focus.
const ()
