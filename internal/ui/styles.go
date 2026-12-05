// Package ui draws Arbor's screen: the one-screen list of projects and
// agents, the diff pane, and the status bar along the bottom. These are plain functions and
// small structs that turn data into strings; the app package decides when to
// call them and what to do with key presses.
package ui

import "github.com/charmbracelet/lipgloss"

// Colors and text styles shared by all panes, all taken from the palette in
// theme.go. A lipgloss.Style is a reusable recipe for decorating a string;
// calling .Render(text) applies it.
//
// They are filled in by rebuildStyles (palette.go), at start and again on every
// ApplyTheme, so none of them keeps an old colour.
var (
	colorFold lipgloss.Color // amber-orange, folds

	doneStyle   lipgloss.Style
	killedStyle lipgloss.Style
	userStyle   lipgloss.Style
	// Fold entries: a colored label and a left bar. Folded nodes
	// in the tree get the same color so the two read as one idea.
	foldStyle lipgloss.Style
)
