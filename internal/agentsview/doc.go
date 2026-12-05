// Package agentsview is the Agents view and everything that belongs to
// it: the poll of Claude Code's session list, the tmux desk (agents that live
// in tmux sessions), Codex panes, the quiet check, the agent history (the
// Recent group), the notification listeners, previews, the c
// picker and the projects headings.
//
// The idea in plain words: one State holds everything the view remembers. The
// shell (internal/app) owns a State and gives it keys and messages; the State
// asks the shell for the few things it cannot know itself through the small
// Host interface in host.go (the open project, the tree, a notice, the review
// action). This package never imports internal/app.
//
// The shell and the agentops package also look at the agents. They do it through the
// exported methods in api.go, never through the fields.
package agentsview
