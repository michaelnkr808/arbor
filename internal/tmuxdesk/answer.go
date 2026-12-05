package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// This file answers an agent's question from Arbor.
//
// The idea in plain words: when Claude Code or Codex stops to ask "may I run
// this?", the question is just text on its screen with numbered choices. Arbor
// reads that text, shows the choices, and when you press a number it presses
// the same number in the agent's pane. Typing into another program is the
// risky part, so the rules are strict: only screens that look exactly like
// the two prompts we have seen are accepted, the pane must still be running
// the agent (never a shell), and right before pressing the key Arbor looks at
// the screen once more. If the prompt is not the very same one you chose from,
// nothing is pressed.
//
// The shapes were captured from real Claude Code and Codex screens.

// PromptKind says what a screen shows, for answering.
type PromptKind int

const (
	// PromptNone is any screen that is not a prompt Arbor knows. No options
	// are offered for it.
	PromptNone PromptKind = iota
	// PromptClaudePermission is Claude Code's "Do you want to ...?" prompt.
	PromptClaudePermission
	// PromptCodexApproval is Codex's "Would you like to ...?" prompt.
	PromptCodexApproval
	// PromptRefused is a first-run screen that must be answered by the owner
	// in the terminal (a trust dialog in a shape Arbor does not know, Codex's
	// update screen). Arbor recognises it only to refuse, with Prompt.Refusal
	// as the notice.
	PromptRefused
	// PromptClaudeStartup is Claude Code's one-time question when a session
	// starts, "turn on Code Mode?". It has two choices and no numbers on
	// screen, so Arbor numbers them (1 start without, 2 turn on) and moves the
	// cursor with the arrow keys. Arbor never picks one by itself.
	PromptClaudeStartup
	// PromptClaudeTrust is Claude Code's folder trust question, the first time
	// an agent starts in a folder: "Yes, I trust this folder" or "No, exit".
	// Arbor numbers them 1 (trust) and 2 (exit), whatever order and numbers
	// the screen shows, and answers like the Code Mode question: the arrow
	// keys move the cursor, the screen is read again, then Enter. Arbor never
	// picks one by itself; the owner presses A and a digit.
	PromptClaudeTrust
)

// Option is one numbered choice of a prompt.
type Option struct {
	Number int    // the digit that picks it
	Label  string // its words, wrapped lines joined, Codex's "(y)" hotkey removed
}

// Prompt is what ParsePrompt found on a screen.
type Prompt struct {
	Kind    PromptKind
	Options []Option
	// Block is the text of the prompt with its context (the command or the
	// file it is about), cleaned so that two captures of the same prompt are
	// equal even when the cursor mark moved. Answering compares it.
	Block string
	// Refusal is, for PromptRefused, the notice to show.
	Refusal string
	// PaneID is the pane the screen was read from. ParsePrompt leaves it
	// empty; the caller that captured the pane sets it, and AnswerChoice
	// refuses a prompt that was read from another pane than the target.
	PaneID string
}

// Above is the part of Block that comes before the first numbered option: the
// command, file or header lines and the question. The right pane shows it so
// the owner can see what they would approve. Blank lines at the edges are left
// out.
func (p Prompt) Above() []string {
	if p.Kind == PromptClaudeStartup {
		return []string{"Claude Code asks: turn on Code Mode (experimental)?", "A session started in Code Mode can be resumed only with Code Mode on."}
	}
	if p.Kind == PromptClaudeTrust {
		out := []string{"Claude Code asks whether you trust this folder (the first time an agent starts in it):"}
		if strings.Contains(p.Block, trustAddQuestion) {
			out = []string{"Claude Code asks whether to add a folder (an --add-dir flag) to this session:"}
		}
		for _, line := range strings.Split(p.Block, "\n") {
			if trustOption(line) != 0 {
				break
			}
			if line != "" && line != "Security guide" && !strings.HasPrefix(line, "Accessing workspace") {
				out = append(out, line)
			}
		}
		return out
	}
	var out []string
	for _, line := range strings.Split(p.Block, "\n") {
		if optionNumber(line) == 1 {
			break
		}
		if boxRule(line) {
			continue // the box's own lines say nothing
		}
		out = append(out, line)
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Summary is the prompt in one line, for a list: the tool and what it is
// about ("Bash command: mkdir -p /tmp/x"), without the question. Claude cuts
// a long command anywhere to fit the box, so its "│" lines are joined back
// without a space. "" for a prompt with nothing above its options.
func (p Prompt) Summary() string {
	above := p.Above()
	if len(above) > 0 && optionNumber(above[len(above)-1]) == 0 &&
		(strings.HasPrefix(above[len(above)-1], claudeQuestion) || strings.HasPrefix(above[len(above)-1], codexQuestion)) {
		above = above[:len(above)-1] // the question itself says nothing
	}
	if len(above) == 0 {
		return ""
	}
	var parts []string
	command := ""
	for _, l := range above[1:] {
		if rest, ok := strings.CutPrefix(l, "│"); ok {
			command += strings.TrimSpace(rest)
			continue
		}
		parts = append(parts, l)
	}
	if command != "" {
		return above[0] + ": " + command
	}
	return strings.Join(append([]string{above[0]}, parts...), " · ")
}

// Answerable reports whether the prompt can be answered with a digit.
func (p Prompt) Answerable() bool {
	return (p.Kind == PromptClaudePermission || p.Kind == PromptCodexApproval || p.Kind == PromptClaudeStartup || p.Kind == PromptClaudeTrust) && len(p.Options) > 0
}

// Label is the words of option number n, "" when there is no such option.
func (p Prompt) Label(n int) string {
	for _, o := range p.Options {
		if o.Number == n {
			return o.Label
		}
	}
	return ""
}

// ShortLabel is the first clause of option n's words, for the log: it stops
// before anything that could be a command, a path or a long explanation, so a
// log line says "2 Yes, and don't ask again" and not what was allowed.
func (p Prompt) ShortLabel(n int) string {
	label := p.Label(n)
	if label == "" {
		return ""
	}
	var words []string
	for _, w := range strings.Fields(label) {
		if w == "for" || w == "from" || w == "access" || w == "that" || w == "·" ||
			strings.HasPrefix(w, "(") || strings.ContainsAny(w, "/`$~\\") {
			break
		}
		words = append(words, w)
		if len(words) == 8 {
			break
		}
	}
	return strconv.Itoa(n) + " " + strings.Join(words, " ")
}

const (
	// blockContext is how many lines above the question belong to the block.
	blockContext = 24
	// refusedWindow is how many lines from the bottom the first-run screens
	// are looked for in.
	refusedWindow = 14

	claudeQuestion = "Do you want to"
	claudeFooter   = "Esc to cancel"
	claudeAmend    = "Tab to amend"
	codexQuestion  = "Would you like to"
	codexFooter    = "Press enter to confirm"

	// RefusalTrust and RefusalUpdate are the notices for the refused screens.
	RefusalTrust  = "That's Claude's trust dialog; answer it yourself"
	RefusalUpdate = "That's Codex's update screen; answer it yourself"
)

// codexHeaders are the only lines Codex puts between its question and its
// options.
var codexHeaders = []string{"Environment:", "Reason:", "$ ", "Description:", "Destination:"}

// optionLine matches a numbered choice. A leading "❯" or "›" is the cursor.
var optionLine = regexp.MustCompile(`^\s*[❯›]?\s*(\d+)\.\s+(.+)$`)

// hotkeyTail matches Codex's "(y)" or "(esc)" at the end of a choice.
var hotkeyTail = regexp.MustCompile(`\s+\((?:[A-Za-z]|esc)\)$`)

// cleanLines splits a screen into lines without control characters, tabs or
// trailing spaces, and drops the blank ones. Nothing else is changed.
func cleanLines(screen string) []string {
	var out []string
	for _, line := range strings.Split(screen, "\n") {
		line = strings.Map(func(r rune) rune {
			if r == '\t' || r == ' ' { // Claude puts a no-break space after its "❯"
				return ' '
			}
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, line)
		line = strings.TrimRight(line, " ")
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// indentOf is the number of spaces a line starts with.
func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// ParsePrompt reads a captured screen. It returns a PromptClaudePermission or
// PromptCodexApproval only for the exact shapes the spike captured, anchored
// to the bottom of the screen (the footer line is the last line, so an old
// prompt further up the scrollback, or the same words in some output, do not
// count). The Claude trust dialog and the Codex update screen come back as
// PromptRefused. Everything else is PromptNone.
func ParsePrompt(screen string) Prompt {
	lines := cleanLines(screen)
	if len(lines) == 0 {
		return Prompt{}
	}
	if p := parseTrust(lines); p.Kind != PromptNone {
		return p
	}
	if refusal := firstRunRefusal(lines); refusal != "" {
		return Prompt{Kind: PromptRefused, Refusal: refusal}
	}
	if p := parseStartup(lines); p.Kind != PromptNone {
		return p
	}
	lines = dropTrailingRules(lines)
	if len(lines) == 0 {
		return Prompt{}
	}
	last := lines[len(lines)-1]
	switch {
	case strings.Contains(last, claudeFooter) && strings.Contains(last, claudeAmend):
		return parseChoices(lines, PromptClaudePermission, claudeQuestion)
	case strings.Contains(last, codexFooter):
		return parseChoices(lines, PromptCodexApproval, codexQuestion)
	}
	return Prompt{}
}

const (
	startupFooter = "Enter to confirm"
	startupSkip   = "Esc to start without it"
	startupNo     = "No, start without it"
	startupYes    = "Yes, turn on Code Mode"
	// startupWindow is how many lines from the bottom the question is looked
	// for in (the whole screen is about 25 lines).
	startupWindow = 30
)

// startupOptions are the two choices of the Code Mode question, numbered by
// Arbor (the screen shows none).
var startupOptions = []Option{{Number: 1, Label: "start without Code Mode"}, {Number: 2, Label: "turn on Code Mode"}}

// startupCursor says which choice of the Code Mode question the cursor is on
// (1 or 2), or 0 when the screen is not that question in its exact shape: the
// footer is the last line, and the two choices, in this order, are on
// consecutive lines followed by the "Tell us how it goes" line.
func startupCursor(lines []string) int {
	if len(lines) < 4 {
		return 0
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, startupFooter) || !strings.Contains(last, startupSkip) {
		return 0
	}
	tail := lines[max(0, len(lines)-startupWindow):]
	no := -1
	for i, line := range tail {
		// the last one: an older drawing of the question may be above it
		if t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "❯")); t == startupNo {
			no = i
		}
	}
	// The two choices, then the "Tell us how it goes" line, then the footer.
	// (The title above them is not required: in a short pane it has scrolled off.)
	if no < 0 || no+3 >= len(tail) || !strings.Contains(tail[no+2], "Tell us how it goes with /feedback") {
		return 0
	}
	first, yes := strings.TrimSpace(tail[no]), strings.TrimSpace(tail[no+1])
	if strings.TrimSpace(strings.TrimPrefix(yes, "❯")) != startupYes {
		return 0
	}
	switch {
	case strings.HasPrefix(first, "❯") && !strings.HasPrefix(yes, "❯"):
		return 1
	case strings.HasPrefix(yes, "❯") && !strings.HasPrefix(first, "❯"):
		return 2
	}
	return 0
}

// parseStartup reads the Code Mode question, anchored to the bottom of the
// screen. Anything else is the zero Prompt.
func parseStartup(lines []string) Prompt {
	if startupCursor(lines) == 0 {
		return Prompt{}
	}
	// The block is the choices and the lines under them: the explanation above
	// can have scrolled partly off a short pane, and a block that changed with
	// that would make every answer look like a changed screen.
	tail := lines[max(0, len(lines)-startupWindow):]
	for i := len(tail) - 1; i >= 0; i-- {
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tail[i]), "❯")) == startupNo {
			return Prompt{Kind: PromptClaudeStartup, Options: startupOptions, Block: blockText(tail[i:])}
		}
	}
	return Prompt{}
}

// ---- Claude's folder trust question ----

const (
	trustYes = "Yes, I trust this folder"
	// Claude Code 2.1.335 asks this for a folder inside a git repository
	// (an agent's own worktree): yes trusts the whole repository.
	trustYesRepo = "Yes, I trust this folder and its repository"
	trustNo      = "No, exit"
	// The question for a folder added with --add-dir (an agent started with
	// the owner's extra flags): the same two choices and footer, other words.
	trustAddYes      = "Yes, add it"
	trustAddHeader   = "Adding a new directory"
	trustAddQuestion = "Is this a directory you created" // short: a narrow pane wraps the rest
	trustFooter      = "Enter to confirm"
	// trustWindow is how many lines from the bottom the trust question is
	// read in: its explanation wraps to many lines in a narrow pane.
	trustWindow = 40
)

// trustOptions are the two choices of the trust question as Arbor numbers
// them (the words are Claude's).
var trustOptions = []Option{{Number: 1, Label: trustYes}, {Number: 2, Label: trustNo}}

// trustRepoOptions are the choices of the question for a folder inside a repository.
var trustRepoOptions = []Option{{Number: 1, Label: trustYesRepo}, {Number: 2, Label: trustNo}}

// trustAddOptions are the choices of the --add-dir question as Arbor numbers them.
var trustAddOptions = []Option{{Number: 1, Label: trustAddYes}, {Number: 2, Label: trustNo}}

// trustOption says which of Arbor's numbers a line of the trust question is:
// 1 for "Yes, I trust this folder", 2 for "No, exit", 0 for any other line.
// The cursor mark and a number of the screen's own in front are left out.
func trustOption(line string) int {
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "❯"))
	if m := optionLine.FindStringSubmatch(t); m != nil {
		t = strings.TrimSpace(m[2])
	}
	switch t {
	case trustYes, trustYesRepo, trustAddYes:
		return 1
	case trustNo:
		return 2
	}
	return 0
}

// trustScreen reads the trust question at the bottom of a screen: the index
// (in tail) of each choice's line, which one the cursor is on (Arbor's
// numbers), and the tail itself. ok is false unless it is the exact shape:
// the footer is the last line, the two choices are on consecutive lines just
// above it (blank lines are gone), exactly one of them carries the cursor,
// and the question's own words ("Is this a project you created or one you
// trust", or "Do you trust the files in this folder") are above them.
func trustScreen(lines []string) (at [3]int, cursor int, tail []string, ok bool) {
	if len(lines) < 4 {
		return at, 0, nil, false
	}
	tail = lines[max(0, len(lines)-trustWindow):]
	last := tail[len(tail)-1]
	if !strings.Contains(last, trustFooter) {
		return at, 0, nil, false
	}
	a, b := len(tail)-3, len(tail)-2 // the two choices, right above the footer
	if a < 1 {
		return at, 0, nil, false
	}
	na, nb := trustOption(tail[a]), trustOption(tail[b])
	if na == 0 || nb == 0 || na == nb {
		return at, 0, nil, false
	}
	at[na], at[nb] = a, b
	question := false
	// a narrow pane wraps the question anywhere: look at the lines run together
	words := make([]string, 0, a)
	for _, line := range tail[:a] {
		words = append(words, strings.Fields(line)...)
	}
	above := strings.Join(words, " ")
	if strings.Contains(above, "Is this a project you created or one you trust") || strings.Contains(above, "Do you trust the files in this folder") || strings.Contains(above, trustAddQuestion) {
		question = true
	}
	ca, cb := strings.HasPrefix(strings.TrimSpace(tail[a]), "❯"), strings.HasPrefix(strings.TrimSpace(tail[b]), "❯")
	switch {
	case !question:
		return at, 0, nil, false
	case ca && !cb:
		cursor = na
	case cb && !ca:
		cursor = nb
	default:
		return at, 0, nil, false
	}
	return at, cursor, tail, true
}

// parseTrust reads Claude's trust question, anchored to the bottom of the
// screen. The block is the dialog from its first line Arbor knows ("Accessing
// workspace:", or the question) down to the footer, so what is above the
// dialog (Claude's banner, a shell line) never makes two looks differ, and
// the cursor mark is left out of it (blockText).
func parseTrust(lines []string) Prompt {
	_, _, tail, ok := trustScreen(lines)
	if !ok {
		return Prompt{}
	}
	start := 0
	for i, line := range tail {
		if strings.HasPrefix(strings.TrimSpace(line), "Accessing workspace") {
			start = i
			break
		}
		if strings.Contains(line, "Is this a project you created") || strings.Contains(line, "Do you trust the files in this folder") {
			start = i
			break
		}
		if strings.HasPrefix(strings.TrimSpace(line), trustAddHeader) {
			start = i
			break
		}
	}
	block := blockText(tail[start:])
	if strings.Contains(block, trustAddQuestion) { // the --add-dir question: Yes means add it
		return Prompt{Kind: PromptClaudeTrust, Options: trustAddOptions, Block: block}
	}
	if strings.Contains(block, trustYesRepo) { // the folder is inside a repository: yes trusts all of it
		return Prompt{Kind: PromptClaudeTrust, Options: trustRepoOptions, Block: block}
	}
	return Prompt{Kind: PromptClaudeTrust, Options: trustOptions, Block: block}
}

// firstRunRefusal says which refused screen the bottom of a screen is, or "".
func firstRunRefusal(lines []string) string {
	tail := lines[max(0, len(lines)-refusedWindow):]
	var trust, updateNow, skip bool
	for _, line := range tail {
		switch {
		case strings.Contains(line, "Yes, I trust this folder"), strings.Contains(line, "Is this a project you created or one you trust"),
			strings.Contains(line, "Do you trust the contents of this directory"):
			trust = true
		case strings.Contains(line, "Update now"):
			updateNow = true
		case strings.Contains(line, "Skip"):
			skip = true
		}
	}
	switch {
	case trust:
		return RefusalTrust
	case updateNow && skip:
		return RefusalUpdate
	}
	return ""
}

// parseChoices finds the question line above the footer and the numbered
// choices under it. The shape must be the whole one from the spike: Claude's
// first option is the line right after the question; Codex has only its known
// header lines between the question and the first option; the first option
// says "Yes" and the last says "No". Model text that happens to say "Do you
// want to ..." above some other dialog fails these and offers nothing.
func parseChoices(lines []string, kind PromptKind, question string) Prompt {
	footer := len(lines) - 1
	q := -1
	for i := footer - 1; i >= 0 && i >= footer-blockContext; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), question) {
			q = i
			break
		}
	}
	if q < 0 {
		return Prompt{}
	}
	first := q + 1 // the line of option 1
	if kind == PromptCodexApproval {
		first = codexFirstOption(lines, q, footer)
	}
	if first < 0 || first >= footer || optionNumber(lines[first]) != 1 {
		return Prompt{}
	}
	var options []Option
	for _, line := range lines[first:footer] {
		if m := optionLine.FindStringSubmatch(line); m != nil {
			n, err := strconv.Atoi(m[1])
			if err != nil || n != len(options)+1 { // the choices count 1, 2, 3 in order
				return Prompt{}
			}
			options = append(options, Option{Number: n, Label: strings.TrimSpace(m[2])})
			continue
		}
		last := &options[len(options)-1] // a wrapped label continues the one before
		last.Label += " " + strings.TrimSpace(line)
	}
	if len(options) < 2 || len(options) > 9 {
		return Prompt{}
	}
	for i := range options {
		options[i].Label = strings.Join(strings.Fields(hotkeyTail.ReplaceAllString(options[i].Label, "")), " ")
	}
	if !strings.HasPrefix(options[0].Label, "Yes") || !strings.HasPrefix(options[len(options)-1].Label, "No") {
		return Prompt{}
	}
	return Prompt{Kind: kind, Options: options, Block: blockText(withoutTips(lines[blockStart(lines, kind, q) : footer+1]))}
}

// blockStart is the first line of a prompt's block. For Claude it is the top
// rule of the prompt's box, looked for up to boxContext lines above the
// question (a long command makes the box tall): the box holds all that would be approved (the tool, the command
// or file, the question, the options). The transcript above the box is left
// out, because Claude Code (2.1.333) counts the seconds on the tool's line
// there while the prompt waits ("Creating a folder · 12s") and blinks its ⏺:
// with that line in the block, every answer met a changed screen and was
// refused. Without such a rule (and for Codex) the block is the blockContext
// lines above the question, as before.
func blockStart(lines []string, kind PromptKind, q int) int {
	start := max(0, q-blockContext)
	if kind != PromptClaudePermission {
		return start
	}
	for i := q - 1; i >= max(0, q-boxContext); i-- {
		if plainRule(lines[i]) {
			return i
		}
	}
	return start
}

// boxContext is how far above the question the top of Claude's prompt box is
// looked for: the whole capture (answerLines).
const boxContext = answerLines

// optionNumber is the number of a numbered-choice line, 0 for any other line.
func optionNumber(line string) int {
	m := optionLine.FindStringSubmatch(line)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// codexFirstOption is the index of option 1 of a Codex prompt, or -1 when
// something other than a known header line (or the wrapped rest of one) sits
// between the question and the options.
func codexFirstOption(lines []string, q, footer int) int {
	headerIndent := -1
	for i := q + 1; i < footer; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if optionNumber(lines[i]) == 1 && headerIndent >= 0 {
			return i
		}
		known := false
		for _, h := range codexHeaders {
			if strings.HasPrefix(trimmed, h) {
				known = true
			}
		}
		switch {
		case known:
			headerIndent = indentOf(lines[i])
		case headerIndent >= 0 && indentOf(lines[i]) >= headerIndent && optionNumber(lines[i]) == 0:
			// the wrapped rest of a long header line
		default:
			return -1
		}
	}
	return -1
}

// blockText joins lines with the cursor mark ("❯" or "›") at the start of a
// line turned into a space, so moving the cursor does not change the block.
func blockText(lines []string) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case strings.HasPrefix(trimmed, "❯"):
			trimmed = " " + strings.TrimPrefix(trimmed, "❯")
		case strings.HasPrefix(trimmed, "›"):
			trimmed = " " + strings.TrimPrefix(trimmed, "›")
		}
		out[i] = strings.TrimSpace(trimmed)
	}
	return strings.Join(out, "\n")
}

// ---- the composer, for typed replies ----

const (
	// claudeComposerLines is how far up from the bottom Claude's input line is
	// looked for.
	claudeComposerLines = 8
	// workingMark is on the status line of both programs while they work.
	workingMark = "esc to interrupt"
)

// isRule is true for a horizontal rule ("────"), also one with a short label
// drawn into it. Claude Code draws the session name into the right end of the
// input box's rule ("──────── my-agent ─"), for a fresh named session as well
// as a resumed one, so the shape is "a long run of ─ at one end, little else".
func isRule(line string) bool {
	r := []rune(strings.TrimSpace(line))
	if len(r) < 8 || (r[0] != '─' && r[len(r)-1] != '─') {
		return false
	}
	rules, other := 0, 0
	for _, c := range r {
		if c == '─' {
			rules++
		} else {
			other++
		}
	}
	return rules >= 8 && other <= 48 && rules >= 2*other
}

// plainRule is a rule that starts in the first column and has only ─ in it:
// the top of Claude's prompt box. An indented or labelled line, such as a line
// of a command, never counts.
func plainRule(line string) bool {
	return len(line) >= 8*len("─") && strings.Trim(line, "─") == ""
}

// boxRule is a line drawn only of the rules of Claude's prompt box: the
// box's top (─) and the dashes around the command (╌).
func boxRule(line string) bool {
	return len(line) > 0 && strings.Trim(line, "─╌") == ""
}

// dropTrailingRules cuts the box rule (with the session name in it) that
// Claude Code draws under its permission prompt: the footer is then the last
// line above it, not the last line of the screen.
func dropTrailingRules(lines []string) []string {
	for len(lines) > 0 && isRule(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// withoutTips leaves out Claude's "Tip: ..." lines: advice that can come and
// go between two looks at the same prompt and says nothing about what would
// be approved (the command, file and options stay in the block).
func withoutTips(lines []string) []string {
	// Claude's tip sits in one fixed spot: the box's top rule, the tool title
	// ("Bash command"), then the tip. Only that one line is left out; a line
	// that merely starts with "Tip: " anywhere else (a command, a wrapped
	// option) stays in the block.
	//
	// A tip too long for the pane wraps (Claude Code 2.1.333 in 80 columns:
	// "... choose \"switch to auto mode\"", then "below"): its wrapped tail is
	// left out too. A line counts as the tail only when its first word could
	// not have fitted at the end of the line above (the box's top rule gives
	// the pane's width), it is indented like the tip, and it is not the line
	// right above the box's dashed rule (that is the tool's description).
	skip, tail := -1, 0
	for i := 0; i+2 < len(lines); i++ {
		if plainRule(lines[i]) && !strings.HasPrefix(strings.TrimSpace(lines[i+1]), "Tip: ") &&
			strings.HasPrefix(strings.TrimSpace(lines[i+2]), "Tip: ") {
			skip, tail = i+2, 0 // the last such spot is the live prompt's
			width := utf8.RuneCountInString(lines[i])
			for j := i + 2; j+2 < len(lines) && tail < 2 && tipWraps(lines[j], lines[j+1], width) && !boxRule(strings.TrimSpace(lines[j+2])); j++ {
				tail++
			}
		}
	}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if skip < 0 || i < skip || i > skip+tail {
			out = append(out, l)
		}
	}
	return out
}

// tipWraps reports whether next is the wrapped rest of line in a pane width
// columns wide: same indent, and next's first word would not have fitted after
// line (Claude keeps one column free at the right edge).
func tipWraps(line, next string, width int) bool {
	f := strings.Fields(next)
	if len(f) == 0 || indentOf(next) != indentOf(line) || plainRule(next) {
		return false
	}
	return utf8.RuneCountInString(line)+1+utf8.RuneCountInString(f[0]) > width-1
}

// ReplyReady says whether the screen is one a typed reply may go to: the
// agent is idle (not working), its own input line is showing, and no question,
// menu or first-run screen is on top of it. Claude's input line is the "❯"
// line with a rule line right above it (the ruled box), so a shell's "❯"
// prompt does not count. When it is not ready, why says so in words for a
// notice. program is ProgramClaude or ProgramCodex.
func ReplyReady(screen, program string) (ok bool, why string) {
	return replyReady(screen, program, claudeComposerLines)
}

// pastedWindow is how far up from the bottom the input line is looked for
// once text has been pasted into it: Claude's box grows by one line for every
// wrapped line of the text (at least 20 characters to a line), so a long reply
// pushes the "❯" line up past claudeComposerLines.
func pastedWindow(text string) int {
	return claudeComposerLines + min(60, utf8.RuneCountInString(text)/20+1)
}

// replyReady is ReplyReady with the input line looked for in the bottom
// window lines.
func replyReady(screen, program string, window int) (ok bool, why string) {
	switch p := ParsePrompt(screen); p.Kind {
	case PromptRefused:
		return false, p.Refusal
	case PromptClaudePermission, PromptCodexApproval, PromptClaudeStartup, PromptClaudeTrust:
		return false, "It's asking a question with numbered options; press a number, or show it with Enter and answer there"
	case PromptNone:
		// not a prompt Arbor knows: the input line decides below
	}
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-window):]
	for _, line := range tail {
		if strings.Contains(line, workingMark) {
			return false, "It's working; wait until it is idle, or show it with Enter"
		}
	}
	if program == ProgramCodex {
		if ComposerVisible(screen) {
			return true, ""
		}
		return false, "Codex is not showing its input line"
	}
	composer := false
	for i, line := range tail {
		t := strings.TrimSpace(line)
		// Any other menu or question has one of these words on screen.
		if strings.Contains(t, "Esc to cancel") || strings.Contains(t, "Enter to confirm") || strings.Contains(t, "Enter to select") {
			return false, "Claude is showing a menu; show it with Enter to answer it"
		}
		if (t == "❯" || strings.HasPrefix(t, "❯ ")) && !optionLine.MatchString(t) && i > 0 && isRule(tail[i-1]) {
			composer = true
		}
	}
	if !composer {
		return false, "Claude is not showing its input line"
	}
	return true, ""
}

// pastedStart reports whether the input line of the screen shows the start of
// text (or the program's own "[Pasted text" stand-in for a long paste).
func pastedStart(screen, text string) bool {
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-max(10, pastedWindow(text))):]
	at := -1
	for i, line := range tail {
		t := strings.TrimSpace(line)
		if (strings.HasPrefix(t, "❯") || strings.HasPrefix(t, "›")) && optionNumber(t) == 0 {
			at = i
		}
	}
	if at < 0 {
		return false
	}
	shown := strings.Join(strings.Fields(strings.Join(tail[at:], " ")), " ")
	start := []rune(strings.Join(strings.Fields(text), " "))
	if len(start) > 20 {
		start = start[:20]
	}
	return strings.Contains(shown, string(start)) || strings.Contains(shown, "[Pasted text")
}

// ---- cleaning a reply ----

const (
	// MaxReplyRunes is the most characters a reply may have. The input box in
	// the Agents view has the same limit.
	MaxReplyRunes = 2000
)

// hiddenRune says a character must never be typed into an agent: control,
// format (bidi overrides, zero-width), default-ignorable and variation
// characters. CleanReply and CleanSendText share it.
func hiddenRune(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
		unicode.Is(unicode.Variation_Selector, r)
}

// CleanReply prepares a reply: control, format, bidi, zero-width and
// variation characters are dropped, every kind of white space becomes a single
// space (the reply is one line), and the result is cut to MaxReplyRunes
// characters and MaxSendBytes bytes. cut says text was dropped.
func CleanReply(text string) (cleaned string, cut bool) {
	var b strings.Builder
	lastSpace, runes := true, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			r = ' '
		}
		if hiddenRune(r) {
			continue
		}
		if r == ' ' {
			if lastSpace {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		if runes == MaxReplyRunes || b.Len()+len(string(r)) > MaxSendBytes {
			cut = true
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimRight(b.String(), " "), cut
}

// ReplyPrefixProblem says why text can't be sent as a reply because of its
// first character, "" when it can. A leading "/", "!" or "#" would be taken by
// the agent as a command, a shell escape or a memory note, not as a message.
func ReplyPrefixProblem(text string) string {
	if text != "" && strings.ContainsRune("/!#", rune(text[0])) {
		return "starts with " + text[:1] + ", which the agent would treat as a command; reply from the agent itself"
	}
	return ""
}

// ---- typing ----

// ErrScreenChanged is the refusal when the screen is not what the user chose
// from. Nothing was typed (or, for a reply, the text was pasted but Enter was
// not pressed).
var ErrScreenChanged = errors.New("the screen changed; look again")

// ErrNotAgent is the refusal when the pane does not run the agent any more.
var ErrNotAgent = errors.New("that pane is not running the agent any more")

// Target is a pane Arbor may type into: the pane's id, the tmux session it is
// in, and the agent's process id (Claude Code; 0 for Codex, which is found by
// the program tmux runs in the pane). The caller got them from the poll that
// identified the agent (the process followed up through its parents to the
// pane).
type Target struct {
	PaneID  string
	Session string
	PID     int
}

// shells are the programs a pane runs when the agent is gone; Arbor never
// types into them.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true, "tcsh": true, "csh": true, "nu": true, "pwsh": true, "login": true}

// checkTarget refuses anything that is not the agent in a plain pane: a bad
// id, Arbor's own pane (or, only when tmux does not say which pane Arbor is
// in, Arbor's whole session), a pane that is in
// another session than the poll said, a pane whose program is a shell (for
// Claude Code, unless the agent process below that shell still runs claude
// and is in the terminal's foreground process group on the pane's terminal:
// runsClaude, foregroundIn), an agent process that is gone or no longer
// inside that pane, or (Codex) a pane that does not run codex.
//
// One pane in another session passes: an agent shown beside Arbor. Showing it
// moves its pane into Arbor's own session, so tmux names Arbor's session, but
// the pane carries the @arbor-origin mark naming the session it came from.
// Such a pane is accepted when it sits in Arbor's own session and its mark is
// well formed and names t.Session (shownFrom), or when another Arbor window
// shows it: its mark names t.Session and the stand-in tagged with its id sits
// in t.Session (shownAway, shown.go). Every other check still applies.
func (d *Desk) checkTarget(ctx context.Context, t Target, program string) error {
	if !paneIDPattern.MatchString(t.PaneID) || !ValidName(t.Session) {
		return errors.New("not a pane Arbor can type into")
	}
	ownPane := d.Getenv("TMUX_PANE")
	if ownPane != "" && ownPane == t.PaneID {
		return errors.New("that is Arbor's own pane")
	}
	// Arbor is its pane, not its session: an agent the owner started in
	// another window of the session Arbor runs in is typed into like any
	// other. Only when tmux does not name Arbor's pane is the whole session
	// refused, since any pane of it could then be Arbor's.
	ownSession, inOwn, err := d.OwnSession(ctx)
	if err != nil {
		return err
	} else if inOwn && ownPane == "" && ownSession == t.Session {
		return errors.New("that is Arbor's own session, and tmux does not say which pane Arbor is")
	}
	// The answer starts with the pane's own id: for a pane that is gone tmux
	// answers about some other pane, and nothing may be typed into that.
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", t.PaneID,
		"#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_start_command}")
	if err != nil {
		return err
	}
	id, rest, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != t.PaneID {
		return ErrNotAgent
	}
	f := strings.SplitN(rest, "\t", 4)
	if len(f) != 4 {
		return ErrNotAgent
	}
	if f[0] != t.Session && !(inOwn && f[0] == ownSession && d.shownFrom(ctx, t.PaneID, ownSession, t.Session)) {
		// Shown beside another Arbor window: its marks still name t.Session.
		if _, ok := d.shownAway(ctx, t.PaneID, t.Session); !ok {
			return ErrNotAgent
		}
	}
	current, start := f[1], f[3]
	isShell := shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(current), "-"))]
	panePID, _ := strconv.Atoi(f[2])
	if program == ProgramCodex {
		if isShell || !IsCodexCommand(current, start) {
			return ErrNotAgent
		}
		return nil
	}
	if t.PID <= 1 {
		return ErrNotAgent
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return err
	}
	if _, alive := parents[t.PID]; !alive {
		return ErrNotAgent
	}
	if _, ok := walkToPane(parents, t.PID, func(p int) bool { return p == panePID }); !ok {
		return ErrNotAgent
	}
	// Never an Arbor window, this one's or another's: a claude Arbor runs as
	// its own child (a headless claude -p, say) sits under Arbor's pane, and
	// Arbor's pane is never typed into. The pane's program is Arbor, or a
	// process between the agent and the pane is.
	if d.arborPane(ctx, parents, t.PID, panePID, current) {
		return errArborPane
	}
	// Below a shell, the agent is never the shell itself (the pane's own
	// process), its command line is still claude's (a reused pid is not), and
	// it is in the terminal's foreground process group.
	if isShell && (t.PID == panePID || !d.runsClaude(ctx, t.PID) || !d.foregroundIn(ctx, t.PID, t.PaneID)) {
		return ErrNotAgent
	}
	return nil
}

// errArborPane refuses a pane where an Arbor runs.
var errArborPane = errors.New("that pane is an Arbor window, not an agent")

// arborPane reports whether the pane is an Arbor's: its program (tmux's
// pane_current_command, the foreground program) is Arbor, or one of the
// processes from pid's parent up to the pane's own process runs Arbor. The
// command lines are read in one call; without a reader only the pane's
// program is looked at.
func (d *Desk) arborPane(ctx context.Context, parents map[int]int, pid, panePID int, current string) bool {
	if isArborProgram(current) {
		return true
	}
	if d.ReadArgs == nil {
		return false
	}
	var chain []int
	for cur, i := parents[pid], 0; cur > 1 && i < maxAncestors; i++ {
		chain = append(chain, cur)
		if cur == panePID {
			break
		}
		next, ok := parents[cur]
		if !ok || next == cur {
			break
		}
		cur = next
	}
	if len(chain) == 0 {
		return false
	}
	args, err := d.ProcessArgs(ctx, chain)
	if err != nil {
		return true // can't tell: refuse
	}
	for _, p := range chain {
		if f := strings.Fields(args[p]); len(f) > 0 && isArborProgram(f[0]) {
			return true
		}
	}
	return false
}

// isArborProgram reports whether a program name or path is Arbor: "arbor", or
// the name this very program runs under.
func isArborProgram(name string) bool {
	base := filepath.Base(strings.TrimPrefix(strings.TrimSpace(name), "-"))
	if base == "arbor" {
		return true
	}
	if exe, err := os.Executable(); err == nil && base == filepath.Base(exe) && !strings.HasSuffix(base, ".test") {
		return true
	}
	return false
}

// runsClaude reports whether process pid still runs claude: the program of its
// command line is named claude, or it is node or bun running a script whose
// path names claude. It guards against a pid the poll saw being reused by
// another process by the time Arbor acts.
func (d *Desk) runsClaude(ctx context.Context, pid int) bool {
	if d.ReadArgs == nil {
		return false
	}
	args, err := d.ProcessArgs(ctx, []int{pid})
	if err != nil {
		return false
	}
	return isClaudeArgs(args[pid])
}

// isClaudeArgs is the test of runsClaude on one command line.
func isClaudeArgs(line string) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return false
	}
	switch filepath.Base(f[0]) {
	case "claude":
		return true
	case "node", "bun":
		return len(f) > 1 && strings.Contains(strings.ToLower(f[1]), "claude")
	}
	return false
}

// foregroundIn reports whether process pid is in the foreground process group
// of the terminal of pane: its process group is the terminal's foreground
// process group, and its terminal is the pane's. It is the proof checkTarget asks for
// when tmux names a shell as the pane's program but the agent runs below it,
// as when a script ("zsh launch.sh") runs claude without exec: tmux names the
// leader of the foreground group, the script's shell, while claude is in that
// same group and reads the keys. A claude started in the background with &
// behind an interactive shell is in a group of its own that is not the
// terminal's foreground group (the shell's is), so keys typed into the pane go
// to the shell and it is refused.
func (d *Desk) foregroundIn(ctx context.Context, pid int, pane string) bool {
	if d.ReadJob == nil {
		return false
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_tty}")
	if err != nil {
		return false
	}
	id, tty, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != pane || !strings.HasPrefix(tty, "/dev/") {
		return false
	}
	job, err := d.ReadJob(ctx, pid)
	if err != nil {
		return false
	}
	return job.PGID > 1 && job.PGID == job.TPGID && job.TTY != "" && "/dev/"+strings.TrimPrefix(job.TTY, "/dev/") == tty
}

// Job is how a process stands on its terminal: its process group, the
// terminal's foreground process group (0 or less when it has no terminal),
// and the terminal's name as ps prints it ("ttys012", "pts/3").
type Job struct {
	PGID, TPGID int
	TTY         string
}

// psJob reads one process's Job with one ps call.
func (d *Desk) psJob(ctx context.Context, pid int) (Job, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-o", "pgid=,tpgid=,tty=", "-p", strconv.Itoa(pid))
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return Job{}, fmt.Errorf("ps: %w", err)
	}
	return parseJob(string(out))
}

// parseJob reads the "pgid tpgid tty" line of psJob.
func parseJob(out string) (Job, error) {
	f := strings.Fields(out)
	if len(f) != 3 {
		return Job{}, errors.New("ps: unexpected answer")
	}
	pgid, err1 := strconv.Atoi(f[0])
	tpgid, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil {
		return Job{}, errors.New("ps: unexpected answer")
	}
	return Job{PGID: pgid, TPGID: tpgid, TTY: f[2]}, nil
}

// shownFrom reports whether pane is in session ownSession and its
// @arbor-origin mark parses and names want. It reads the pane's id, session
// and mark in one tmux call and refuses an answer about another pane.
func (d *Desk) shownFrom(ctx context.Context, pane, ownSession, want string) bool {
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane,
		"#{pane_id}\t#{session_name}\t#{"+originOption+"}")
	if err != nil {
		return false
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 3)
	if len(f) != 3 || f[0] != pane || f[1] != ownSession {
		return false
	}
	mk, ok := parseMarker(f[2])
	return ok && mk.Session == want
}

// answerLines is how many lines of the pane are captured for the checks.
const answerLines = 60

// AnswerChoice presses the digit of option number n in the target pane, but
// only if the pane still shows exactly the prompt the user chose from (want,
// as ParsePrompt read it from this same pane). Only the digit goes in
// (send-keys -l), with no Enter: both programs take the digit alone. It
// returns the short label of the option that was chosen. A prompt that has
// changed is ErrScreenChanged and nothing is typed.
func (d *Desk) AnswerChoice(ctx context.Context, t Target, want Prompt, n int) (string, error) {
	label := want.ShortLabel(n)
	if !want.Answerable() || label == "" || n < 1 || n > 9 {
		return "", errors.New("there is no such option")
	}
	if want.PaneID != t.PaneID {
		return "", ErrScreenChanged // the prompt was read from another pane
	}
	if want.Kind == PromptClaudeStartup {
		return d.answerStartup(ctx, t, want, n, label)
	}
	if want.Kind == PromptClaudeTrust {
		return d.answerTrust(ctx, t, want, n, label)
	}
	program := ProgramClaude
	if want.Kind == PromptCodexApproval {
		program = ProgramCodex
	}
	if err := d.checkTarget(ctx, t, program); err != nil {
		return "", err
	}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	if got := ParsePrompt(screen); got.Kind != want.Kind || got.Block != want.Block {
		return "", ErrScreenChanged
	}
	_, err = d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "-l", "--", strconv.Itoa(n))
	return label, err
}

// replyCounter makes the paste buffer names different.
var replyCounter int64

// Reply types text into the target pane and presses Enter, as one pasted
// message. Before pasting it checks the target (checkTarget) and that the
// agent is idle at its input line (ReplyReady). After pasting it reads the
// screen again and presses Enter only if the input line still shows the start
// of the pasted text and is still ready; otherwise the text is left in the
// agent's box and the error is ErrScreenChanged. The text is cleaned
// (CleanReply) and goes through tmux as arguments, never through a shell, in
// a bracketed paste (paste-buffer -p). cut says the text was shortened.
func (d *Desk) Reply(ctx context.Context, t Target, program, text string) (cut bool, err error) {
	text, cut = CleanReply(text)
	if text == "" {
		return cut, errors.New("nothing to send")
	}
	if why := ReplyPrefixProblem(text); why != "" {
		return cut, errors.New("the reply " + why)
	}
	if err := d.checkTarget(ctx, t, program); err != nil {
		return cut, err
	}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return cut, err
	}
	if ok, _ := ReplyReady(screen, program); !ok {
		return cut, ErrScreenChanged
	}
	arg := text
	// tmux reads a trailing ";" as the end of a command, so it is sent as "\;".
	if strings.HasSuffix(arg, ";") {
		arg = strings.TrimSuffix(arg, ";") + `\;`
	}
	// One tmux call sets the buffer and pastes it (-p brackets the paste, -d
	// deletes the buffer); the ";" argument joins the two commands. The name
	// is different every time.
	replyCounter++
	buffer := fmt.Sprintf("arbor-reply-%d-%d", time.Now().UnixNano(), replyCounter)
	if _, err := d.tmux(ctx, d.Timeout, "set-buffer", "-b", buffer, "--", arg, ";",
		"paste-buffer", "-p", "-d", "-b", buffer, "-t", t.PaneID); err != nil {
		_, _ = d.tmux(ctx, d.Timeout, "delete-buffer", "-b", buffer) // nothing may stay behind
		return cut, err
	}
	if !sleepCtx(ctx, d.EnterDelay) { // let the paste land before looking
		return cut, ctx.Err()
	}
	after, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return cut, err
	}
	ready, _ := replyReady(after, program, pastedWindow(text))
	if !(ready && pastedStart(after, text)) && !(program == ProgramClaude && scrolledPaste(after, text)) {
		return cut, ErrScreenChanged
	}
	_, err = d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Enter")
	return cut, err
}

// scrolledPaste reports whether Claude's input box shows the end of text in
// a box it scrolled: a long paste in a narrow pane makes the box show only
// its last lines under a top rule that says "↑ N more", so the "❯" line and
// the start of the text are out of sight. Then the box's lines, white space
// left out (they wrap anywhere), must be the end of text (also without white
// space), at least 20 characters of it, and nothing may ask or work.
func scrolledPaste(screen, text string) bool {
	if ParsePrompt(screen).Kind != PromptNone {
		return false
	}
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-pastedWindow(text)):]
	top := -1
	for i, line := range tail {
		t := strings.TrimSpace(line)
		if strings.Contains(t, workingMark) || strings.Contains(t, "Esc to cancel") || strings.Contains(t, "Enter to confirm") || strings.Contains(t, "Enter to select") {
			return false
		}
		if isRule(line) && strings.Contains(t, "↑") && strings.Contains(t, "more") {
			top = i
		}
	}
	if top < 0 {
		return false
	}
	var shown strings.Builder
	closed := false
	for _, line := range tail[top+1:] {
		if isRule(line) {
			closed = true
			break
		}
		shown.WriteString(line)
	}
	noSpace := func(s string) string { return strings.Join(strings.Fields(s), "") }
	got, want := noSpace(shown.String()), noSpace(text)
	return closed && len([]rune(got)) >= 20 && strings.HasSuffix(want, got)
}

// ---- typing a command ----

// slashCommands is the fixed list of commands Arbor may type into a Claude
// agent, each exactly as written (no argument): only "/close", for :close
// (internal/app/close.go). "/clear" is not on it: the fresh start clears.
// Every other text that starts with "/", "!" or "#" is still refused
// (ReplyPrefixProblem): a reply never becomes a command.
var slashCommands = map[string]bool{"/close": true}

// slashMenuLines is how many lines Claude's command menu (shown under the
// input box while the line starts with "/") may push the input line up.
const slashMenuLines = 14

// SlashCommandAllowed reports whether command is exactly one of the fixed
// list.
func SlashCommandAllowed(command string) bool { return slashCommands[command] }

// ErrCommandMenu is the refusal when Claude's command menu, open under the
// box, does not put the typed command first: Enter would run the highlighted
// row (another command), so Enter is not pressed and the command is left in
// the box.
var ErrCommandMenu = errors.New("Claude's command menu does not put it first, so Enter was not pressed")

// SlashCommand types one command of the fixed list into an idle Claude agent
// and runs it. The checks are Reply's: the target (checkTarget), and the
// agent idle at its input line (ReplyReady) before anything is typed. The
// command is typed as keys (send-keys -l, as arguments, never through a
// shell), the way a person types it, so Claude opens its command menu over
// the box. Then the screen is read again, and Enter is pressed only if the
// input line shows exactly the command, no question with numbered options
// came up, the agent is not working and the menu's highlighted row is the
// command itself (with another row highlighted, Enter would pick that one).
// With the menu open, that Enter only completes the command (Claude Code
// 2.1 then shows the line as "/close  [mode]", the skill's argument hint, and
// the menu closes), so the screen is read once more: while the input line
// still holds the command alone, with no menu and no work going on, a second
// Enter runs it; an agent at work or an empty box by then (the first Enter
// ran it) gets no more keys. Otherwise the command is left in the box and the error is
// ErrScreenChanged, or ErrCommandMenu for a menu that highlights something
// else. A cancelled ctx stops it before each Enter.
func (d *Desk) SlashCommand(ctx context.Context, t Target, command string) error {
	if !slashCommands[command] {
		return errors.New(strconv.Quote(command) + " is not a command Arbor types")
	}
	if err := d.checkTarget(ctx, t, ProgramClaude); err != nil {
		return err
	}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return err
	}
	if ok, _ := ReplyReady(screen, ProgramClaude); !ok {
		return ErrScreenChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "-l", "--", command); err != nil {
		return err
	}
	for enter := 1; enter <= 2; enter++ {
		if !sleepCtx(ctx, d.EnterDelay) { // let the keys land before looking
			return ctx.Err()
		}
		after, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
		if err != nil {
			return err
		}
		box := commandBox(after, command)
		switch {
		case enter == 2 && (box.working || box.empty):
			return nil // the first Enter ran it (it works, or the box is empty)
		case !box.shown:
			return ErrScreenChanged
		case !box.menuOK:
			return ErrCommandMenu
		case enter == 2 && box.menu:
			return ErrScreenChanged // still a menu after its completion
		}
		if err := ctx.Err(); err != nil { // cancelled meanwhile: no Enter
			return err
		}
		if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Enter"); err != nil {
			return err
		}
		if !box.menu {
			return nil // no menu: that Enter ran it
		}
	}
	return nil
}

// commandScreen is what commandBox read of Claude's input box.
type commandScreen struct {
	shown   bool // the input line holds exactly the command (and maybe its argument hint), nothing asks, nothing works
	empty   bool // the input line is empty
	working bool // the agent works
	menu    bool // the command menu is open
	menuOK  bool // no menu, or its highlighted row is the command
}

// argHint is the argument hint Claude Code draws after a completed command
// ("/close  [mode]").
var argHint = regexp.MustCompile(`^\[[^\]]*\]$`)

// commandBox reads Claude's input line (a "❯" line right under a rule) and
// its command menu. The menu (Claude Code 2.1 draws it over the box, a "❯"
// marking the highlighted row; a menu under the box is read too, its first
// "/" row counting as the highlighted one) is open when such rows show.
func commandBox(screen, command string) commandScreen {
	var out commandScreen
	switch ParsePrompt(screen).Kind {
	case PromptRefused, PromptClaudePermission, PromptCodexApproval, PromptClaudeStartup, PromptClaudeTrust:
		return out
	case PromptNone:
	}
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-claudeComposerLines-slashMenuLines):]
	at := -1
	for i, line := range tail {
		if strings.Contains(line, workingMark) {
			out.working = true
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "❯") && !optionLine.MatchString(t) && i > 0 && isRule(tail[i-1]) {
			at = i
		}
	}
	if at < 0 || out.working {
		return out
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tail[at]), "❯"))
	out.empty = text == ""
	rest, ok := strings.CutPrefix(text, command)
	rest = strings.TrimSpace(rest)
	out.shown = ok && (rest == "" || argHint.MatchString(rest))
	out.menuOK = true
	// A menu over the box: indented rows right above its top rule (the
	// transcript's own lines start at the edge), the highlighted one marked
	// "❯ /...".
	top := at - 1
	for i := top - 1; i >= 0 && i >= top-slashMenuLines; i-- {
		if !strings.HasPrefix(tail[i], " ") || isRule(tail[i]) {
			break
		}
		if after, ok := strings.CutPrefix(strings.TrimSpace(tail[i]), "❯"); ok {
			if f := strings.Fields(after); len(f) > 0 && strings.HasPrefix(f[0], "/") {
				out.menu, out.menuOK = true, f[0] == command
			}
			break
		}
	}
	// A menu under the box: its first "/" row.
	below := at + 1
	for below < len(tail) && !isRule(tail[below]) {
		below++
	}
	for _, line := range tail[min(below+1, len(tail)):] {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "/") {
			f := strings.Fields(t)
			out.menu, out.menuOK = true, out.menuOK && f[0] == command
			break
		}
	}
	return out
}

// answerStartup chooses option n of the Code Mode question. The screen has no
// numbers, so the cursor is moved with Up or Down and then Enter is pressed.
// The screen is read before (it must be the same question), and again after
// the cursor moved and before Enter: Enter is pressed only if the cursor is on
// the chosen line and the question is otherwise unchanged. Otherwise nothing
// more is typed.
func (d *Desk) answerStartup(ctx context.Context, t Target, want Prompt, n int, label string) (string, error) {
	if err := d.checkTarget(ctx, t, ProgramClaude); err != nil {
		return "", err
	}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	got := ParsePrompt(screen)
	if got.Kind != PromptClaudeStartup || got.Block != want.Block {
		return "", ErrScreenChanged
	}
	cur := startupCursor(cleanLines(screen))
	for ; cur < n; cur++ {
		if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Down"); err != nil {
			return "", err
		}
	}
	for ; cur > n; cur-- {
		if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Up"); err != nil {
			return "", err
		}
	}
	if !sleepCtx(ctx, d.EnterDelay) { // let the cursor move before looking
		return "", ctx.Err()
	}
	after, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	if p := ParsePrompt(after); p.Kind != PromptClaudeStartup || p.Block != want.Block || startupCursor(cleanLines(after)) != n {
		return "", ErrScreenChanged
	}
	_, err = d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Enter")
	return label, err
}

// answerTrust chooses option n of the trust question (1 trust, 2 exit). As
// for the Code Mode question, the cursor is moved with Up or Down and Enter
// is pressed only after a second look shows the cursor on the chosen line and
// the question otherwise the same (the block: the dialog itself, nothing
// above it). Otherwise nothing more is typed.
func (d *Desk) answerTrust(ctx context.Context, t Target, want Prompt, n int, label string) (string, error) {
	if err := d.checkTarget(ctx, t, ProgramClaude); err != nil {
		return "", err
	}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	if got := ParsePrompt(screen); got.Kind != PromptClaudeTrust || got.Block != want.Block {
		return "", ErrScreenChanged
	}
	at, cur, _, ok := trustScreen(cleanLines(screen))
	if !ok {
		return "", ErrScreenChanged
	}
	key, steps := "Down", at[n]-at[cur]
	if steps < 0 {
		key, steps = "Up", -steps
	}
	for range steps {
		if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, key); err != nil {
			return "", err
		}
	}
	if !sleepCtx(ctx, d.EnterDelay) { // let the cursor move before looking
		return "", ctx.Err()
	}
	after, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	_, now, _, ok := trustScreen(cleanLines(after))
	if p := ParsePrompt(after); !ok || p.Kind != PromptClaudeTrust || p.Block != want.Block || now != n {
		return "", ErrScreenChanged
	}
	_, err = d.tmux(ctx, d.Timeout, "send-keys", "-t", t.PaneID, "Enter")
	return label, err
}
