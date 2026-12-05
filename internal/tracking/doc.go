// Package tracking decides which running Claude process is which agent, and
// whether Arbor started it (docs/reference/agent-tracking.md).
//
// The idea in plain words: Arbor sees a list of running Claude processes every
// few seconds and has to say, for each one, "this is agent fa, which I
// started" or "this is someone else's". A record (an agent node in a
// project's tree) stands for one process, and a process is its pid plus its
// start time. Everything else Arbor knows (the pane, the tmux session's name,
// the conversation, the list id, the marks a start leaves) is only evidence,
// used in one fixed order to bind a process to a record or to tell whose it
// is. That order is written once, here, as small decision tables:
//
//   - Binds: is this listed process that record's process?
//   - OriginOf: did Arbor start it, and if so how is that known?
//   - ProjectOf and NameOf: which project's list it is under, and its name.
//   - FateOf: what becomes of a record its process is no longer bound to.
//
// Index applies Binds across every record of every project at once, so one
// process is never bound to two records.
//
// Reconcile is the poll's sync of one project on top of the Index: which
// node follows which listing, which listing gets a node of its own, and the
// fate of every record no listing is bound to (agentops SyncClaudeNodes
// applies its answers to the tree).
package tracking
