package ui

import "strconv"

// This file is the one table of keys.
//
// The idea in plain words: Arbor used to say what its keys do in three places
// (the hint line, the "?" list and the key handlers), and they drifted apart.
// Now the hint line and the "?" list are both built from the rows below, and
// a test (internal/app/keytable_test.go) reads the key handlers' source and
// fails when a key is handled but missing here, or listed here but handled by
// nothing. A key that only a rare action used moved into the ":" palette
// (palette.go in internal/app); it is not in this table because no key
// reaches it any more.
//
// A row says: which view it belongs to, the exact key strings the handlers
// switch on (Keys), how the "?" list shows it (Label, Does), and, per row
// context, the short fragment the hint line shows (Hints). The hint line is
// the fragments of the rows that have one for the context, in table order.

// Key views. "" is a key that works in every view. The one screen's keys are
// the Agents keys, the One keys and the every-view keys.
const (
	KeyAgents = "agents"
	// KeyOne is the keys that only the one screen adds on top
	// of the Agents keys: the tree actions on the selected agent, and the
	// list's width.
	KeyOne = "one"
	// KeyInbox is the keys of the inbox, the second main view (Tab;
	// internal/app/inbox.go and internal/inboxview).
	KeyInbox = "inbox"
	// KeyHome and KeyGuide are the keys of Home and the Guide, the panels a
	// newcomer starts from (internal/app/home.go).
	KeyHome  = "home"
	KeyGuide = "guide"
	KeyAll   = ""
)

// Hint contexts: what the cursor is standing on.
const (
	HintAgentsNone    = "agents/none"
	HintAgentsRecent  = "agents/recent-head"
	HintAgentsOther   = "agents/other-head"
	HintAgentsHead    = "agents/head"
	HintAgentsRecord  = "agents/record"
	HintAgentsNode    = "agents/node"
	HintAgentsWorker  = "agents/worker"
	HintAgentsFold    = "agents/fold"
	HintAgentsOtherAg = "agents/other-agent"
	HintAgentsDim     = "agents/dim"
	HintAgentsSession = "agents/session"
	HintAgentsDefault = "agents/default"

	// HintRemoteHead and HintRemote are another machine's heading and rows
	// (internal/machines): only moving, folding, s, W, Esc (while something
	// is shown) and Enter work on them.
	HintRemoteHead = "remote/head"
	HintRemote     = "remote/row"
	// HintRemoteFold is a remote lead's workers or finished line: Enter and
	// Space open and close it.
	HintRemoteFold = "remote/fold"

	// The inbox's contexts: what the inbox cursor is on.
	HintInboxNone  = "inbox/none"  // an empty inbox
	HintInboxNeeds = "inbox/needs" // an agent that needs you
	HintInboxPR    = "inbox/pr"    // a pull request
	HintInboxFlag  = "inbox/flag"  // a failed or blocked task, a stopped autopilot
	// HintInboxRequest is a lead's request (a specialist, a new craft) and
	// HintInboxRetire a specialist idle for days.
	HintInboxRequest = "inbox/request"
	HintInboxRetire  = "inbox/retire"

	HintAnswer = "answer" // a numbered prompt is up in the preview (A, then a number)
	HintShown  = "shown"  // an agent is shown beside Arbor (Esc puts it back)
)

// HintLetterBack ends the help line of the agent letters: the same swap as
// Enter, and the way back is the existing pane key.
const HintLetterBack = "pressing the letter of the agent already shown just moves into it. Your tmux pane key (see the notice after a show) comes back to the list"

// LabelKeys are the keys an agent's label is typed with: each agent in
// the list carries a label made of them (one letter, or two: see
// LabelPrefixes), and pressing it shows that agent beside Arbor.
//
// The idea in plain words: like switching AeroSpace workspaces with a key, one
// press swaps which agent sits beside the list. They are capital letters
// because every lowercase letter that is left is either a key (j, k, c, r, b,
// u, w, m, y, n, z, g, h, l, q) or one that still says where an old key moved to
// (a, d, e, o, p, s, t, v, x). The capitals Arbor uses itself (A, B, D, G,
// N, P, R, W, Y) are left out, and so are the digits (the view keys). The key
// table below lists exactly these, and its drift test checks the handlers agree.
var LabelKeys = []string{"F", "J", "K", "L", "M", "S", "T", "H", "E", "C", "U", "V", "X", "Z", "I", "O"}

// LabelPrefixes are the two label keys that start a two-letter label instead
// of being one.
//
// The idea in plain words: sixteen single letters run out on a busy desk. So O
// and I are never handed out alone: they are the first key of a two-letter
// label (OF, OJ ... then IF, IJ ...). The other fourteen are the single
// labels, handed out first, so a desk with fourteen agents or fewer looks
// exactly as it did. Pressing O or I waits for the second letter.
var LabelPrefixes = []string{"O", "I"}

// labelOrder is every label in the order they are handed out (LabelOrder).
var labelOrder = func() []string {
	var out []string
	for _, k := range LabelKeys {
		if !IsLabelPrefix(k) {
			out = append(out, k)
		}
	}
	for _, p := range LabelPrefixes {
		for _, k := range LabelKeys {
			out = append(out, p+k)
		}
	}
	return out
}()

// LabelOrder is every label an agent can get, in the order they are handed
// out: the fourteen single letters in LabelKeys order, then O and each of the
// sixteen keys, then I and each (46 in all). The slice is shared: do not
// change it.
func LabelOrder() []string { return labelOrder }

// IsLabelKey reports whether a key string is one of the sixteen label keys
// (the keys pressed, which may be the first of two).
func IsLabelKey(key string) bool {
	for _, k := range LabelKeys {
		if k == key {
			return true
		}
	}
	return false
}

// IsLabelPrefix reports whether a key starts a two-letter label (O or I).
func IsLabelPrefix(key string) bool {
	for _, p := range LabelPrefixes {
		if p == key {
			return true
		}
	}
	return false
}

// IsLabel reports whether s is a label an agent can hold: one of the fourteen
// single letters, or O or I and then one of the sixteen keys.
func IsLabel(s string) bool {
	for _, l := range labelOrder {
		if l == s {
			return true
		}
	}
	return false
}

// KeyDef is one row of the table.
type KeyDef struct {
	View string
	// Keys are the strings the key handlers switch on for this row.
	Keys []string
	// Label and Does are the "?" list's two columns; an empty Does keeps the
	// row out of the list (a navigation key shown in a combined row).
	Label, Does string
	// Hints is the hint-line fragment for each context the row shows in.
	Hints map[string]string
	// Bar is the fragment of the one screen's bottom line
	// for each hint context the row shows in. The context "*" means
	// every context.
	Bar map[string]string
	// Preview is the verb the agent preview's hint line puts after the key
	// ("shows it" gives "F shows it"). Only the label-letter rows have one.
	Preview string
}

// KeyTable is every key, in the order hints and lists show them.
var KeyTable = []KeyDef{
	// ---- Agents ----
	{View: KeyAgents, Keys: []string{"j", "down", "k", "up"}, Label: "j/k", Does: "move"},
	{View: KeyAgents, Keys: []string{"enter"}, Label: "↵", Does: "show the agent beside Arbor (a project: jump to its agent)", Hints: map[string]string{
		HintAgentsRecent:  "↵ open or close the list",
		HintAgentsOther:   "↵ show its agents",
		HintAgentsHead:    "↵ jump to its agent",
		HintAgentsRecord:  "↵ show the record",
		HintAgentsNode:    "↵ open its node",
		HintAgentsWorker:  "↵ show it",
		HintAgentsFold:    "↵ open or close the workers",
		HintAgentsOtherAg: "↵ show it",
		HintAgentsDim:     "↵ show it (Arbor leaves your own terminals alone)",
		HintAgentsSession: "↵ show it",
		HintAgentsDefault: "↵ open",
		HintRemote:        "↵ open",
		HintRemoteHead:    "↵ open its desk",
		HintRemoteFold:    "↵ open or close the workers",
	}, Bar: map[string]string{
		HintAgentsRecent:  "↵ open or close",
		HintAgentsOther:   "↵ show its agents",
		HintAgentsHead:    "↵ jump to its agent",
		HintAgentsRecord:  "↵ show the record",
		HintAgentsNode:    "↵ open",
		HintAgentsWorker:  "↵ show it",
		HintAgentsFold:    "↵ open or close",
		HintAgentsOtherAg: "↵ show it",
		HintAgentsDim:     "↵ show it",
		HintAgentsSession: "↵ open",
		HintAgentsDefault: "↵ open",
		HintRemote:        "↵ open",
		HintRemoteHead:    "↵ open its desk",
		HintRemoteFold:    "↵ open or close",
	}},
	// The brief's hint sits right after Enter so a narrow line keeps it.
	{View: KeyOne, Keys: []string{"e"}, Label: "e", Does: "edit the project's brief in your editor (on a project heading, or in the :brief panel; :brief shows it); in the :team panel, change an agent's line", Bar: map[string]string{HintAgentsHead: "e edit brief"}},
	{View: KeyAgents, Keys: []string{"r"}, Label: "r", Does: "reply to the agent", Hints: map[string]string{HintAgentsSession: "r reply"}, Bar: map[string]string{HintAgentsSession: "r reply"}},
	{View: KeyAgents, Keys: []string{"A"}, Label: "A", Does: "answer a numbered prompt (then a digit)", Hints: map[string]string{HintAnswer: "A then 1-"}},
	{View: KeyAgents, Keys: []string{"D"}, Label: "D", Does: "diff pane for the agent's worktree", Hints: map[string]string{HintAgentsWorker: "D diff", HintAgentsSession: "D diff"}, Bar: map[string]string{HintAgentsWorker: "D diff"}},
	{View: KeyAgents, Keys: []string{"a"}, Label: "a", Does: "add the folder of an agent under Other as a project (also :adopt)", Hints: map[string]string{HintAgentsOtherAg: "a add its folder as a project"}, Bar: map[string]string{HintAgentsOtherAg: "a add as project"}},
	{View: KeyAgents, Keys: []string{"c"}, Label: "c", Does: "start an agent in the project under the cursor", Hints: map[string]string{
		HintAgentsNone: "c start an agent", HintAgentsHead: "c start an agent here",
		HintAgentsOtherAg: "c start", HintAgentsSession: "c start", HintAgentsDefault: "c start an agent",
	}, Bar: map[string]string{HintAgentsNone: "c start an agent", HintAgentsHead: "c start here", HintAgentsOtherAg: "c start"}},
	{View: KeyAgents, Keys: []string{"z"}, Label: "za zo zc", Does: "(z, then a, o or c) fold, open or close the project, the workers or the finished list under the cursor"},
	{View: KeyAgents, Keys: []string{" "}, Label: "space", Does: "fold or open a project, the workers line or \"N finished\"", Hints: map[string]string{
		HintAgentsRecent: "space fold", HintAgentsOther: "space fold", HintAgentsHead: "space fold", HintAgentsFold: "space fold", HintRemoteFold: "space fold",
	}, Bar: map[string]string{HintAgentsRecent: "space fold", HintAgentsOther: "space fold", HintAgentsHead: "space fold", HintAgentsFold: "space fold", HintRemoteHead: "space fold", HintRemoteFold: "space fold"}},
	{View: KeyAgents, Keys: []string{"esc"}, Label: "Esc", Does: "put the agent shown beside Arbor back (while one is shown)", Hints: map[string]string{HintShown: "Esc hides"}},
	{View: KeyAgents, Label: ":", Hints: map[string]string{
		HintAgentsWorker: ": review",
	}},
	{View: KeyAgents, Keys: LabelKeys, Label: "F J K L ... OF", Does: "show the agent with that capital letter beside Arbor (the letter is drawn on its row; another machine's agents have letters too); past fourteen agents the labels are two letters, O or I and then one more (OF, IJ): press O or I, then the second letter (Esc cancels); " + HintLetterBack, Hints: map[string]string{HintAgentsSession: "Shift+letter shows an agent"}, Preview: "shows it"},

	// ---- the one screen: what it adds to the Agents keys ----
	{View: KeyOne, Keys: []string{"j", "down", "k", "up"}, Label: "j/k", Does: ""}, // the Agents row above lists them
	{View: KeyOne, Keys: []string{"enter"}, Label: "↵", Does: ""},                  // Enter on a Recent record opens the record in a panel; the Agents row above lists Enter
	{View: KeyOne, Keys: []string{"esc"}, Label: "Esc", Does: "close a panel (a record, a diff, or Settings and the rest opened from :); a place opened from Home goes back to Home; with nothing to close, clear, cancel or put back, open Home"},
	{View: KeyOne, Keys: []string{","}, Label: ",", Does: "open Settings"},
	{View: KeyOne, Keys: []string{"~"}, Label: "~", Does: "open Home: what Arbor is, the keys to start with, and every place (Settings, the Guide, the inbox, the projects ...); ~ again or Esc closes it", Bar: map[string]string{"*": "~ home"}},
	{View: KeyOne, Keys: []string{"<", ">"}, Label: "< >", Does: "make the list narrower or wider (while no agent is shown beside Arbor)"},
	{View: KeyOne, Keys: []string{"s"}, Label: "s", Does: "hide or show the dim lines under the agents (recap, handoff, last said), so each agent is one line", Bar: map[string]string{HintRemote: "s dim lines", HintRemoteHead: "s dim lines", HintRemoteFold: "s dim lines"}},
	{View: KeyOne, Keys: []string{"b"}, Label: "b", Does: "branch the agent into a new worktree (type what it does first, then Enter)", Bar: map[string]string{HintAgentsSession: "b branch"}},
	{View: KeyOne, Keys: []string{"u"}, Label: "u", Does: "fold the agent's branch into its parent", Bar: map[string]string{HintAgentsSession: "u fold"}},
	{View: KeyOne, Keys: []string{"P"}, Label: "P", Does: "ship the agent's branch (commit, push, pull request)"},
	{View: KeyOne, Keys: []string{"w"}, Label: "w", Does: "pause the agent, or resume a paused one (or restore one a restart stopped)"},
	{View: KeyOne, Keys: []string{"d"}, Label: "d", Does: "delete the agent (asks y/n): ends just that agent and takes it off the list, and keeps its worktree and branch; a paused or restart-stopped agent is just forgotten; an agent with workers running can't be deleted yet"},
	{View: KeyOne, Keys: []string{"m"}, Label: "m", Does: "move an agent to another project (a list of projects; the last line goes back to the automatic place: its folder, or for an agent Arbor started, the project it was started for)", Hints: map[string]string{HintAgentsOtherAg: "m move to a project"}, Bar: map[string]string{HintAgentsOtherAg: "m move"}},
	{View: KeyOne, Keys: []string{"R"}, Label: "R", Does: "restore every agent a restart stopped (asks y/n; each continues its own conversation)"},
	{View: KeyOne, Keys: []string{"tab"}, Label: "Tab", Does: "switch to the inbox: everything that waits on you, across every project, in one list; Tab again comes back"},

	// ---- the inbox: it takes its own keys while it is up ----
	{View: KeyInbox, Keys: []string{"tab"}, Label: "Tab", Does: "back to the agent list", Bar: map[string]string{HintInboxNone: "Tab list", HintInboxNeeds: "Tab list", HintInboxPR: "Tab list", HintInboxFlag: "Tab list", HintInboxRequest: "Tab list", HintInboxRetire: "Tab list"}},
	{View: KeyInbox, Keys: []string{"j", "down", "k", "up"}, Label: "j/k", Does: "move"},
	{View: KeyInbox, Keys: []string{"enter"}, Label: "↵", Does: "show the item's agent beside Arbor, as Enter on the list does (a pull request: its project's lead, when it has one; a request: its details, and a proposed craft's whole file)", Bar: map[string]string{HintInboxNeeds: "↵ show", HintInboxPR: "↵ lead", HintInboxFlag: "↵ show", HintInboxRequest: "↵ details", HintInboxRetire: "↵ show"}},
	{View: KeyInbox, Keys: []string{"r"}, Label: "r", Does: "reply to the agent that needs you (as r on the list)", Bar: map[string]string{HintInboxNeeds: "r reply"}},
	{View: KeyInbox, Keys: []string{"A"}, Label: "A", Does: "answer the agent's numbered prompt, then a digit (as on the list)", Bar: map[string]string{HintInboxNeeds: "A answer"}},
	{View: KeyInbox, Keys: []string{"o"}, Label: "o", Does: "open the pull request in the browser", Bar: map[string]string{HintInboxPR: "o open"}},
	{View: KeyInbox, Keys: []string{"y"}, Label: "y", Does: "approve a lead's request: start the specialist in the project folder as its craft, or install the proposed craft into your identities (one key, no second question; refused when it expired or its lead is no longer the lead)", Bar: map[string]string{HintInboxRequest: "y approve"}},
	{View: KeyInbox, Keys: []string{"n"}, Label: "n", Does: "decline a lead's request (refused when it expired or its lead is no longer the lead)", Bar: map[string]string{HintInboxRequest: "n decline"}},
	{View: KeyInbox, Keys: []string{"p"}, Label: "p", Does: "pause a specialist that has been idle for days, the way :restart stops an agent (its conversation is kept; w brings it back; it stays a specialist)", Bar: map[string]string{HintInboxRetire: "p pause"}},
	{View: KeyInbox, Keys: []string{"x"}, Label: "x", Does: "dismiss a flag or a pull request (it comes back on a new failure or a new comment, an idle specialist's flag once it works and goes idle again, a lead's stale-brief flag once its brief changes and goes stale again, a full-context flag with its next conversation; an agent that needs you leaves by itself once answered)", Bar: map[string]string{HintInboxPR: "x dismiss", HintInboxFlag: "x dismiss", HintInboxRetire: "x dismiss"}},
	{View: KeyInbox, Keys: []string{"esc"}, Label: "Esc", Does: "put the agent shown beside Arbor back (while one is shown); otherwise, when the inbox was opened from Home, back to Home"},
	{View: KeyInbox, Label: "F J K L ... OF", Does: "show the agent with that letter beside Arbor (as on the list)"},
	{View: KeyInbox, Label: ", ~ s < >", Does: "as on the list: Settings, Home, the dim lines, the list's width (the keys that act on a row of the list only say so)"},

	// ---- Home: it takes every key itself ----
	{View: KeyHome, Keys: []string{"j", "down", "k", "up"}, Label: "j/k", Does: "move between the places"},
	{View: KeyHome, Keys: []string{"enter"}, Label: "↵", Does: "open the place under the cursor as a page of its own (Agents goes back to the list; when a place opens nothing, Home stays and says why)"},
	{View: KeyHome, Keys: []string{"tab"}, Label: "Tab", Does: "open the inbox"},
	{View: KeyHome, Keys: []string{"~"}, Label: "~", Does: "back to the list, as Esc does"},
	{View: KeyHome, Keys: []string{"esc"}, Label: "Esc", Does: ""}, // HelpKeysForOverlay lists Esc first
	{View: KeyHome, Keys: []string{","}, Label: ",", Does: "open Settings"},
	{View: KeyHome, Keys: []string{"R"}, Label: "R", Does: "restore the agents a restart stopped (asks y/n on the list)"},
	{View: KeyHome, Label: "F J K L ... OF", Does: "show the agent with that letter beside Arbor and close Home (as on the list)"},

	// ---- the Guide: it takes every key itself ----
	{View: KeyGuide, Keys: []string{"j", "down", "k", "up"}, Label: "j/k", Does: "scroll a line"},
	{View: KeyGuide, Keys: []string{" ", "pgdown", "b", "pgup"}, Label: "space b", Does: "a page down or up (PgDn and PgUp too)"},
	{View: KeyGuide, Keys: []string{"g", "home", "G", "end"}, Label: "g G", Does: "the top or the end"},
	{View: KeyGuide, Keys: []string{"n", "p"}, Label: "n p", Does: "the next or the previous section"},
	{View: KeyGuide, Keys: []string{"~"}, Label: "~", Does: "back to Home"},
	{View: KeyGuide, Keys: []string{"esc"}, Label: "Esc", Does: ""}, // HelpKeysForOverlay lists Esc first; opened from Home, Esc goes back there
	{View: KeyGuide, Keys: []string{","}, Label: ",", Does: "open Settings"},
	{View: KeyGuide, Label: "F J K L ... OF", Does: "show the agent with that letter beside Arbor and close the Guide (as on the list)"},

	// ---- every view ----
	{View: KeyAll, Keys: []string{"W"}, Label: "W", Does: "jump to the next agent that needs you (press again for the next)", Bar: map[string]string{"*": "W next", HintRemote: "W next", HintRemoteHead: "W next", HintRemoteFold: "W next"}},
	{View: KeyAll, Keys: []string{"`"}, Label: "`", Does: "flip to the agent that was shown beside Arbor before this one (press again to flip back), like tmux's last-window"},
	{View: KeyAll, Keys: []string{"?"}, Label: "?", Does: "this list", Bar: map[string]string{"*": "? keys"}},
	{View: KeyAll, Keys: []string{":"}, Label: ":", Does: "command palette: type a few letters of what you want (:review, :project, :restart ...)", Bar: map[string]string{"*": ": more"}},
	{View: KeyAll, Keys: []string{"q"}, Label: "q", Does: "quit"},
}

// KeysOf is the rows of one view, in table order.
func KeysOf(view string) []KeyDef {
	var out []KeyDef
	for _, k := range KeyTable {
		if k.View == view {
			out = append(out, k)
		}
	}
	return out
}

// PreviewHint is the one hint line under an agent preview, built from
// the table so it cannot go stale: the agent's own letter when it has one
// ("F shows it" or "OF shows it", from the label rows), else the Enter row's
// fragment for the row's hint context ("↵ show it").
func PreviewHint(ctx, letter string) string {
	if IsLabel(letter) {
		for _, k := range KeyTable {
			if k.Preview != "" {
				return letter + " " + k.Preview
			}
		}
	}
	for _, k := range KeysOf(KeyAgents) {
		if len(k.Keys) == 1 && k.Keys[0] == "enter" {
			if h := k.Hints[ctx]; h != "" {
				return h
			}
			return k.Hints[HintAgentsSession]
		}
	}
	return ""
}

// AnswerHint is the preview's hint while a numbered prompt is up, such as
// "A then 1-3", built from the A row's fragment.
func AnswerHint(last int) string {
	for _, k := range KeysOf(KeyAgents) {
		if h := k.Hints[HintAnswer]; h != "" {
			return h + strconv.Itoa(max(last, 1))
		}
	}
	return ""
}

// ShownHint is the hint while an agent is shown beside Arbor ("Esc hides"),
// built from the Esc row's fragment. It is the zero Hint when the table has
// none. The owner knows it means the agent in view, so it names no letter.
func ShownHint() Hint {
	for _, k := range KeyTable {
		if h := k.Hints[HintShown]; h != "" {
			return NewHint(h)
		}
	}
	return Hint{}
}

// InboxBarParts are the keys the bottom line names while the inbox is up, for
// the item under its cursor (ctx is one of the HintInbox* contexts), in table
// order. Tab is first: it is the way back, so a short line keeps it.
func InboxBarParts(ctx string) []Hint {
	var parts []Hint
	for _, k := range KeysOf(KeyInbox) {
		if h := k.Bar[ctx]; h != "" {
			parts = append(parts, NewHint(h))
		}
	}
	return parts
}

// HelpKeysForOne builds the "?" list of the one screen: the Agents keys, the
// keys the one screen adds, then the keys that work everywhere.
func HelpKeysForOne(vim bool) []HelpKey {
	var out []HelpKey
	for _, group := range []string{KeyAgents, KeyOne, KeyAll} {
		for _, k := range KeysOf(group) {
			if k.Does == "" {
				continue
			}
			out = append(out, HelpKey{Keys: k.Label, Does: k.Does})
		}
	}
	return out
}

// HelpKeysForOverlay builds the "?" list of a panel opened from : on the one
// screen (Settings, Identities ...): Esc, the view's own keys, then the keys
// that work everywhere.
func HelpKeysForOverlay(view string, vim bool) []HelpKey {
	out := []HelpKey{{Keys: "Esc", Does: "close this panel (back to Home when it was opened from there)"}}
	groups := []string{view, KeyAll}
	if view == KeyAll {
		groups = groups[:1]
	}
	for _, group := range groups {
		for _, k := range KeysOf(group) {
			if k.Does == "" {
				continue
			}
			out = append(out, HelpKey{Keys: k.Label, Does: k.Does})
		}
	}
	return out
}

// HelpKeysFor builds the "?" list of a view: the view's rows, then the rows
// that work everywhere. A row with no Does is not listed.
func HelpKeysFor(view string, vim bool) []HelpKey {
	var out []HelpKey
	for _, group := range []string{view, KeyAll} {
		for _, k := range KeysOf(group) {
			if k.Does == "" {
				continue
			}
			out = append(out, HelpKey{Keys: k.Label, Does: k.Does})
		}
	}
	return out
}
