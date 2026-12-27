package tracking

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Which records and listings the one rule binds by their process, asked of
// the programs table (internal/programs Tracking) and nowhere else: every
// place that builds an Index, syncs a project or picks a process to stop
// goes through these (guard_kinds_test.go fails a second, hand-written
// condition). A record of a program Arbor does not know is never bound to
// a process and never claims a Claude Code listing.

// BindsByProcess reports whether n is an agent record the rule binds by its
// process: an agent node of a program tracked by its process (Claude Code,
// and a record saved with no runtime word). A Codex agent follows its row
// key; a record of any other program is not followed at all.
func BindsByProcess(n *tree.Node) bool {
	return n != nil && n.Type == tree.NodeAgent && ListsByProcess(n.AgentRuntime)
}

// SharedFolderRefusal is why Arbor can't tell which conversation of its
// program the agent of record n is in: n has no worktree of its own, its
// program does not list its conversations, and n's last start gave it no
// report of its conversation (programs.ConversationReported): because the
// person has that setting of their own (programs.Kind.OwnReportReason) or
// Arbor could not read their config for certain (UnreadConfigReason), or
// for want of one (programs.Kind.SharedFolderReason). "" otherwise.
func SharedFolderRefusal(n *tree.Node) string {
	if n == nil || n.WorktreePath != "" {
		return ""
	}
	k := programs.ByRuntime(n.AgentRuntime)
	switch {
	case k.Learns(programs.ConversationReported) && n.ReportAs != "":
		return ""
	case k.Learns(programs.ConversationReported) && n.ReportOwn && n.ReportUnread:
		return UnreadConfigReason(k)
	case k.Learns(programs.ConversationReported) && n.ReportOwn:
		return k.OwnReportReason()
	}
	return k.SharedFolderReason()
}

func NamedUnknown(n *tree.Node) string {
	k := programs.ByRuntime(n.AgentRuntime)
	if n.ByHand || n.Outside {
		return "Arbor didn't start this " + k.Name + " agent, so it doesn't know which " + k.Name + " session it is in"
	}
	if CopyUnproven(n) {
		return CopyUnprovenReason(k)
	}
	return "Arbor doesn't know which " + k.Name + " session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
}

func CopyUnproven(n *tree.Node) bool {
	return n != nil && n.Type == tree.NodeAgent && n.BranchKind == tree.BranchAgent && n.ResumeID == "" && !n.Outside && !n.ByHand &&
		programs.ByRuntime(n.AgentRuntime).Launch().ForkFlag != ""
}

func CopyUnprovenReason(k programs.Kind) string {
	return "Arbor doesn't know yet which " + k.Name + " session this branch is in: " + k.Name + " names the copy itself, and its list of open sessions has not named one for this agent, so Arbor will not guess one"
}

// UnreadConfigReason is SharedFolderRefusal's reason for an agent of k whose
// start passed no report because a config file of the person's could not be
// read for certain (one that does not parse, or is past Arbor's bounds):
// Arbor never overrides a setting it can't rule out.
func UnreadConfigReason(k programs.Kind) string {
	return "Arbor can't tell which " + k.Name + " conversation is this agent's when the folder is shared: Arbor could not read your " + k.Name + " config for certain, so it did not add its own " + k.Launch().ReportKey
}

// ListsByProcess reports whether a listing of an agent of this runtime word
// is one the rule binds by its process (a Claude Code session); any other is
// matched by its row key only.
func ListsByProcess(runtime string) bool {
	return programs.ByRuntime(runtime).Tracking == programs.TrackByProcess
}

// RecordKey is the Agents view's row key of an agent node, "" when it has
// none: the key it lists under now (LiveKey, kept in memory only), else the
// key of its program and id (programs RowKey). A Claude Code agent started
// in tmux and saved before the list showed it has its tmux key as its id
// ("tmux:<name>") and is known by it, as in the run that started it; no
// other program's record is ever known by a "tmux:" key.
func RecordKey(n *tree.Node) string {
	switch k := programs.ByRuntime(n.AgentRuntime); {
	case n.LiveKey != "":
		return n.LiveKey
	case n.Type != tree.NodeAgent || n.ClaudeID == "":
		return ""
	case k.IsClaudeCode() && strings.HasPrefix(n.ClaudeID, "tmux:"):
		return n.ClaudeID
	default:
		return k.RowKey(n.ClaudeID)
	}
}

// FollowsNothing reports whether n is an agent record of a program this
// build can't see alive: one Arbor does not know (the unknown row). Such a
// record is a later Arbor's: the poll, repairStale and the pass after a
// reopen never end, rewrite or remove it, whether its process runs or not.
// Only the person's d forgets it.
func FollowsNothing(n *tree.Node) bool {
	return n != nil && n.Type == tree.NodeAgent && programs.ByRuntime(n.AgentRuntime).Tracking == programs.TrackNone
}
