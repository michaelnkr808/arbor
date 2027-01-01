package tmuxdesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file answers an agent's question from Arbor.
//
// The idea in plain words: when Claude Code, Codex or Grok Build stops to ask "may I run
// this?", the question is just text on its screen with numbered choices. Arbor
// reads that text, shows the choices, and when you press a number it presses
// the same number in the agent's pane. Typing into another program is the
// risky part, so the rules are strict: only screens that look exactly like
// the prompts we have seen are accepted, the pane must still be running
// the agent (never a shell), and right before pressing the key Arbor looks at
// the screen once more. If the prompt is not the very same one you chose from,
// nothing is pressed.
//
// The shapes were captured from real Claude Code, Codex and Grok Build screens.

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
	// PromptClaudeChoice is Claude Code's generic numbered select dialog
	// (a plugin's "Turn on the plugin ...?", the model's AskUserQuestion):
	// numbered options with the cursor on one, above the footer "Enter to
	// select · ↑/↓ to navigate · Esc to cancel". The digit alone picks and
	// submits (seen on Claude Code 2.1.337), except on a "Type something"
	// option, where it only opens a text field: that option is never offered,
	// and a dialog whose cursor sits in that field is not read as a prompt.
	// A multi-select dialog ("[ ]" boxes, where a digit only ticks a box) is
	// not one either.
	PromptClaudeChoice
	PromptGrokApproval
)

func (k PromptKind) program() programs.Kind {
	switch k {
	case PromptClaudePermission, PromptClaudeStartup, PromptClaudeTrust, PromptClaudeChoice:
		return programs.ByProgram(ProgramClaude)
	case PromptCodexApproval:
		return programs.ByProgram(ProgramCodex)
	case PromptGrokApproval:
		return programs.ByID(programs.IDGrok)
	case PromptNone, PromptRefused:
	}
	return programs.ByProgram("")
}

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
	// Whole is set when the whole question is in the capture: for
	// PromptClaudeChoice, the dialog's top rule and its tab line ("☐ ...")
	// are on screen, so Block is the dialog from its first line. A cut-off
	// dialog (only its last lines in the capture) is never Whole: two of
	// those can look the same while the parts above the cut differ, so
	// answering several agents at once requires it (agentsview answer_all.go).
	Whole bool
	// PaneID is the pane the screen was read from. ParsePrompt leaves it
	// empty; the caller that captured the pane sets it, and AnswerChoice
	// refuses a prompt that was read from another pane than the target.
	PaneID  string
	above   []string
	subject int
}

// Above is the part of Block that comes before the first numbered option: the
// command, file or header lines and the question. The right pane shows it so
// the owner can see what they would approve. Blank lines at the edges are left
// out.
func (p Prompt) Above() []string {
	if p.Kind == PromptGrokApproval {
		return slices.Clone(p.above)
	}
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
	lines := strings.Split(p.Block, "\n")
	first := lastFirstOption(lines)
	var out []string
	for i, line := range lines {
		if i == first {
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
	return (p.Kind == PromptClaudePermission || p.Kind == PromptCodexApproval || p.Kind == PromptClaudeStartup || p.Kind == PromptClaudeTrust || p.Kind == PromptClaudeChoice || p.Kind == PromptGrokApproval) && len(p.Options) > 0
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
		if rule, ok := strings.CutSuffix(w, ":"); ok && p.Kind == PromptGrokApproval {
			words = append(words, rule)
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
	RefusalTrust       = "That's Codex's trust screen; Enter shows its pane, answer it there"
	RefusalClaudeTrust = "That's Claude's trust dialog; Enter shows its pane, answer it there"
	RefusalUpdate      = "That's Codex's update screen; answer it yourself"
	RefusalSignIn      = "That's Codex's sign-in screen; sign in in its pane"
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
	if p := parseChoice(lines); p.Kind != PromptNone { // its own strict tail: one session rule at most
		return p
	}
	lines = dropTrailingRules(lines)
	if len(lines) == 0 {
		return Prompt{}
	}
	switch footerKind(lines[len(lines)-1]) {
	case PromptClaudePermission:
		return parseChoices(lines)
	case PromptCodexApproval:
		return parseCodexApproval(lines)
	case PromptNone, PromptRefused, PromptClaudeStartup, PromptClaudeTrust, PromptClaudeChoice, PromptGrokApproval:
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

const codexStartWindow = 20

var codexStartScreens = []struct {
	refusal string
	shape   *regexp.Regexp
}{
	{RefusalTrust, codexStartShape(`1\. (?:Trust and continue|Open restricted|Open existing task) (?:› )?2\. .*`, codexEnterFooter)},
	{RefusalTrust, codexStartShape(`Do you trust the contents of this directory.*1\. Yes, continue (?:› )?2\. .*`, codexEnterFooter)},
	{RefusalUpdate, codexStartShape(`(?:1\. Update now .*2\. Skip|› 3\. Skip until next version).*`, codexEnterFooter)},
	{RefusalSignIn, codexStartShape(`[›>] (?:\d\. .*)?Sign in (?:with|another way).*`, `(?i:press enter to continue)`)},
}

const codexEnterFooter = `(?:enter continue(?: and create sandbox)? · esc (?:quit|back|cancel|skip)(?: · ⌃c quit)?|Press enter to continue)`

func codexStartShape(body, footer string) *regexp.Regexp {
	return regexp.MustCompile(body + " " + footer + "$")
}

func CodexStartRefusal(screen string) string { return codexStartRefusal(cleanLines(screen)) }

func codexStartRefusal(lines []string) string {
	var words []string
	for _, line := range lines[max(0, len(lines)-codexStartWindow):] {
		words = append(words, strings.Fields(line)...)
	}
	joined := strings.Join(words, " ")
	for _, s := range codexStartScreens {
		if s.shape.MatchString(joined) {
			return s.refusal
		}
	}
	return ""
}

// firstRunRefusal says which refused screen the bottom of a screen is, or "".
func firstRunRefusal(lines []string) string {
	if refusal := codexStartRefusal(lines); refusal != "" {
		return refusal
	}
	tail := lines[max(0, len(lines)-refusedWindow):]
	var trust, claudeTrust, updateNow, skip bool
	for _, line := range tail {
		switch {
		case strings.Contains(line, "Yes, I trust this folder"), strings.Contains(line, "Is this a project you created or one you trust"):
			claudeTrust = true
		case strings.Contains(line, "Do you trust the contents of this directory"):
			trust = true
		case strings.Contains(line, "Update now"):
			updateNow = true
		case strings.Contains(line, "Skip"):
			skip = true
		}
	}
	switch {
	case claudeTrust:
		return RefusalClaudeTrust
	case trust:
		return RefusalTrust
	case updateNow && skip:
		return RefusalUpdate
	}
	return ""
}

// parseChoices finds the question line of Claude's permission prompt above
// the footer and the numbered choices under it. The shape must be the whole
// one from the spike: the first option is the line right after the question,
// says "Yes", and the last says "No". Model text that happens to say "Do you
// want to ..." above some other dialog fails these and offers nothing.
func parseChoices(lines []string) Prompt {
	footer := len(lines) - 1
	q := -1
	for i := footer - 1; i >= 0 && i >= footer-blockContext; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), claudeQuestion) {
			q = i
			break
		}
	}
	if q < 0 {
		return Prompt{}
	}
	options := yesToNo(lines[q+1 : footer])
	if options == nil {
		return Prompt{}
	}
	return Prompt{Kind: PromptClaudePermission, Options: options, Block: blockText(withoutTips(lines[blockStart(lines, q) : footer+1]))}
}

func yesToNo(lines []string) []Option {
	if len(lines) == 0 || optionNumber(lines[0]) != 1 {
		return nil
	}
	var options []Option
	for _, line := range lines {
		if m := optionLine.FindStringSubmatch(line); m != nil {
			n, err := strconv.Atoi(m[1])
			if err != nil || n != len(options)+1 { // the choices count 1, 2, 3 in order
				return nil
			}
			options = append(options, Option{Number: n, Label: strings.TrimSpace(m[2])})
			continue
		}
		last := &options[len(options)-1] // a wrapped label continues the one before
		last.Label += " " + strings.TrimSpace(line)
	}
	if len(options) < 2 || len(options) > 9 {
		return nil
	}
	for i := range options {
		options[i].Label = strings.Join(strings.Fields(hotkeyTail.ReplaceAllString(options[i].Label, "")), " ")
	}
	if !strings.HasPrefix(options[0].Label, "Yes") || !strings.HasPrefix(options[len(options)-1].Label, "No") {
		return nil
	}
	return options
}

// blockStart is the first line of a permission prompt's block: the top
// rule of the prompt's box, looked for up to boxContext lines above the
// question (a long command makes the box tall): the box holds all that would be approved (the tool, the command
// or file, the question, the options). The transcript above the box is left
// out, because Claude Code (2.1.333) counts the seconds on the tool's line
// there while the prompt waits ("Creating a folder · 12s") and blinks its ⏺:
// with that line in the block, every answer met a changed screen and was
// refused. Without such a rule the block is the blockContext lines above the
// question, as before.
func blockStart(lines []string, q int) int {
	for i := q - 1; i >= max(0, q-boxContext); i-- {
		if plainRule(lines[i]) {
			return i
		}
	}
	return max(0, q-blockContext)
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

// isRule is true for a horizontal rule ("────"), one with a short label drawn
// into it (at least twice as many ─ as other characters, a run of ─ at one
// end), or the session rule of any name length (sessionRule: ─ from the first
// column, one label of up to 48 characters, " ─" at the end). Claude Code draws
// the session name into the right end of the input box's rule
// ("──────── my-agent ─"), for a fresh named session as well as a resumed one.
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
	return rules >= 8 && other <= 48 && rules >= 2*other || sessionRule(line)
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
// notice. program is ProgramClaude, ProgramCodex or Antigravity's
// (AntigravityReadiness).
func ReplyReady(screen, program string) (ok bool, why string) {
	return replyReady(screen, program, claudeComposerLines)
}

// NotReady says, as a value, why a screen is not ready for a reply
// (ReplyReadiness), so a caller can tell a working agent from one that asks
// something without reading the words.
type NotReady int

const (
	Ready           NotReady = iota // at rest at its input line
	NotReadyRefused                 // a first-run screen Arbor never types into
	NotReadyAsking                  // a question with numbered options
	NotReadyWorking                 // working on a turn ("esc to interrupt")
	NotReadyMenu                    // another menu or question of Claude's
	NotReadyNoInput                 // its input line is not on the screen
)

const (
	AskingWhy     = "It's asking a question with numbered options"
	BoxHeldWhy    = "Its input box already holds text; open the agent and send or clear it"
	AskingAdvice  = "; press a number, or show it with Enter and answer there"
	WorkingWhy    = "It's working"
	WorkingAdvice = "; wait until it is idle, or show it with Enter"

	claudeNoInputWhy = "Claude is not showing its input line"
	codexNoInputWhy  = "Codex is not showing its input line"
)

func ReadinessDetail(why string) string {
	switch why {
	case claudeNoInputWhy, codexNoInputWhy, openCodeNoBox, openCodeNotIdleBox, openCodeUnreadBox, GrokUnreadWhy, antigravityNoBoxWhy, MuseNoBoxWhy:
		return ""
	}
	return why
}

// ReplyReadiness is ReplyReady with the reason as a value: Ready when the
// agent is at rest at its input line, else why not, and the words.
func ReplyReadiness(screen, program string) (NotReady, string) {
	return replyReadiness(screen, program, claudeComposerLines)
}

// ActivePanes are the panes someone is typing into now: the active pane of
// the current window of every client attached to the tmux server (one
// list-clients call). A pane shown beside Arbor counts only while the
// person's cursor is in it.
func (d *Desk) ActivePanes(ctx context.Context) (map[string]bool, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-clients", "-F", "#{pane_id}")
	if err != nil {
		return nil, err
	}
	return parseActivePanes(out), nil
}

// PaneProcess tells one run of the program in a pane from the next: the
// pane's own process and its terminal's foreground process group
// ("pid/tpgid"). A Codex started again from the pane's shell is another
// foreground group; one that was the pane's own program comes back in a new
// pane. An error when either can't be read.
func (d *Desk) PaneProcess(ctx context.Context, paneID string) (string, error) {
	if !paneIDPattern.MatchString(paneID) || d.ReadJob == nil {
		return "", errors.New("not a pane Arbor can read")
	}
	n, err := d.PanePID(ctx, paneID)
	if err != nil {
		return "", err
	}
	job, err := d.ReadJob(ctx, n)
	if err != nil {
		return "", err
	}
	if job.TPGID <= 1 {
		return "", errors.New("the pane has no foreground process")
	}
	return strconv.Itoa(n) + "/" + strconv.Itoa(job.TPGID), nil
}

func (d *Desk) PanePID(ctx context.Context, paneID string) (int, error) {
	if !paneIDPattern.MatchString(paneID) {
		return 0, errors.New("not a pane Arbor can read")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", paneID, "#{pane_id}\t#{pane_pid}")
	if err != nil {
		return 0, err
	}
	return ParsePanePID(out, paneID)
}

var errNoPaneProcess = errors.New("tmux did not say which process runs in the pane")

func ParsePanePID(out, paneID string) (int, error) {
	id, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if paneID != "" && id != paneID || !paneIDPattern.MatchString(id) {
		return 0, ErrNotAgent
	}
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 1 {
		return 0, errNoPaneProcess
	}
	return n, nil
}

// parseActivePanes reads list-clients' "#{pane_id}" lines.
func parseActivePanes(out string) map[string]bool {
	panes := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if id := strings.TrimSpace(line); paneIDPattern.MatchString(id) {
			panes[id] = true
		}
	}
	return panes
}

// pastedWindow is how far up from the bottom the input line is looked for
// once text has been pasted into it: Claude's box grows by one line for every
// line of the text and every wrapped line of it (at least 20 characters to a
// line), so a long reply pushes the "❯" line up past claudeComposerLines.
func pastedWindow(text string) int {
	rows := 0
	for _, line := range strings.Split(text, "\n") {
		rows += utf8.RuneCountInString(line)/20 + 1
	}
	return claudeComposerLines + min(60, rows)
}

// replyReady is ReplyReady with the input line looked for in the bottom
// window lines.
func replyReady(screen, program string, window int) (ok bool, why string) {
	r, why := replyReadiness(screen, program, window)
	return r == Ready, why
}

// codexPastedLines is how far up from the bottom Codex's input line is
// looked for once text has been pasted into it: Codex's box grows by a row
// for every wrapped row of the text (at least 20 characters to a row, as
// pastedWindow counts), with no cap of its own, and its "›" stays on the
// first. Text that fits on one row of 20 is looked for where ComposerVisible
// looks.
func codexPastedLines(text string) int {
	return composerLines + min(60, utf8.RuneCountInString(text)/20)
}

// pastedReady is replyReady once text has been pasted: Claude's input line
// is looked for in the bottom pastedWindow lines, Codex's in the bottom
// codexPastedLines; Antigravity is at its box (antigravityAtBox).
func pastedReady(screen, program, text string) bool {
	if programs.ByProgram(program).IsAntigravity() {
		return antigravityAtBox(cleanLines(screen))
	}
	if programs.ByProgram(program).IsOpenCode() {
		return openCodeStillAtBox(readOpenCodeLook(screen))
	}
	if programs.ByProgram(program).IsGrok() {
		return grokStillAtBox(screen)
	}
	if programs.ByProgram(program).IsMuse() {
		return museAtBox(screen)
	}
	r, _ := replyReadinessIn(screen, program, pastedWindow(text), codexPastedLines(text))
	return r == Ready
}

// replyReadiness is ReplyReadiness with the input line looked for in the
// bottom window lines.
func replyReadiness(screen, program string, window int) (NotReady, string) {
	return replyReadinessIn(screen, program, window, composerLines)
}

// replyReadinessIn is replyReadiness with Codex's input line looked for in
// the bottom codexWindow lines.
func replyReadinessIn(screen, program string, window, codexWindow int) (NotReady, string) {
	if programs.ByProgram(program).IsAntigravity() {
		return AntigravityReadiness(screen)
	}
	if programs.ByProgram(program).IsOpenCode() {
		return OpenCodeReadiness(screen)
	}
	if programs.ByProgram(program).IsGrok() {
		return GrokReadiness(screen)
	}
	if programs.ByProgram(program).IsMuse() {
		return MuseReadiness(screen)
	}
	switch p := ParsePrompt(screen); p.Kind {
	case PromptRefused:
		return NotReadyRefused, p.Refusal
	case PromptClaudePermission, PromptCodexApproval, PromptClaudeStartup, PromptClaudeTrust, PromptClaudeChoice:
		return NotReadyAsking, AskingWhy + AskingAdvice
	case PromptNone, PromptGrokApproval:
		// not a prompt Arbor knows: the input line decides below
	}
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-window):]
	for _, line := range tail {
		if strings.Contains(line, workingMark) {
			return NotReadyWorking, WorkingWhy + WorkingAdvice
		}
	}
	if programs.ByProgram(program).IsCodex() {
		if composerVisibleIn(screen, codexWindow) {
			return Ready, ""
		}
		return NotReadyNoInput, codexNoInputWhy
	}
	composer := false
	for i, line := range tail {
		t := strings.TrimSpace(line)
		// Any other menu or question has one of these words on screen.
		if strings.Contains(t, "Esc to cancel") || strings.Contains(t, "Enter to confirm") || strings.Contains(t, "Enter to select") {
			return NotReadyMenu, "Claude is showing a menu; show it with Enter to answer it"
		}
		if (t == "❯" || strings.HasPrefix(t, "❯ ")) && !optionLine.MatchString(t) && i > 0 && isRule(tail[i-1]) {
			composer = true
		}
	}
	if !composer {
		return NotReadyNoInput, claudeNoInputWhy
	}
	return Ready, ""
}

// pastedStart reports whether Claude's input box (claudeBox) shows the start
// of text (or the program's own "[Pasted text" stand-in for a long paste).
func pastedStart(screen, text string) bool {
	shown, _ := claudeBox(screen)
	return startShown(shown, text)
}

// pastedStartCodex is pastedStart for Codex. A paste of more than
// codexLargePaste characters shows there as "[Pasted Content N chars]"
// (codexStandInOf): that is this paste only when N is its own length and
// nothing else is in the box. A second paste of the same length gets " #2".
func pastedStartCodex(screen, text string) bool {
	shown := codexInput(screen)
	if n := utf8.RuneCountInString(text); n > codexLargePaste && strings.Contains(shown, codexStandInHead) {
		return codexBoxRows(screen) == codexStandInOf(n)
	}
	return startShown(shown, text)
}

func codexPasted(screen, text string) bool {
	if above, below, found := aroundCodexPaste(screen, text); found {
		ready, _ := ReplyReady(strings.Join(slices.Concat(above, []string{composerMark}, below), "\n"), ProgramCodex)
		return ready && !slices.ContainsFunc(below, func(line string) bool { return menuChoice.MatchString(strings.TrimSpace(codexRow(line))) })
	}
	return pastedReady(screen, ProgramCodex, text) && pastedStartCodex(screen, text)
}

func aroundCodexPaste(screen, text string) (above, below []string, found bool) {
	want := noSpace(text)
	if n := utf8.RuneCountInString(text); n > codexLargePaste {
		want = codexStandInOf(n)
	}
	lines := strings.Split(screen, "\n")
	for at := len(lines) - 1; at >= 0; at-- {
		if !strings.HasPrefix(strings.TrimSpace(codexRow(lines[at])), composerMark) {
			continue
		}
		box, end := codexBoxAt(lines, at)
		if box != want {
			continue
		}
		newer := slices.ContainsFunc(lines[end:], func(line string) bool {
			t := strings.TrimSpace(codexRow(line))
			return strings.HasPrefix(t, composerMark) && !menuChoice.MatchString(t)
		})
		return lines[:at], lines[end:], !newer
	}
	return nil, nil, false
}

func codexRow(line string) string { return strings.Join(cleanLines(line), "") }

func codexBoxAt(lines []string, at int) (box string, end int) {
	b := strings.TrimPrefix(strings.TrimSpace(codexRow(lines[at])), composerMark)
	for end = at + 1; end < len(lines); end++ {
		line := codexRow(lines[end])
		if line == "" || plainRule(line) {
			break
		}
		b += line
	}
	return noSpace(b), end
}

// codexBoxRows is codexInput without the footer: the input line and the rows
// under it up to the first empty one or rule, which Codex draws below its box.
func codexBoxRows(screen string) string {
	lines, at := strings.Split(screen, "\n"), -1
	for i, line := range lines {
		if t := strings.TrimSpace(codexRow(line)); strings.HasPrefix(t, composerMark) && !menuChoice.MatchString(t) {
			at = i
		}
	}
	if at < 0 {
		return ""
	}
	box, _ := codexBoxAt(lines, at)
	return box
}

// codexLargePaste is LARGE_PASTE_CHAR_THRESHOLD of Codex's
// codex-rs/tui/src/bottom_pane/chat_composer.rs (rust-v0.179.0), which counts
// Unicode characters; next_large_paste_placeholder there writes the words,
// held here without their spaces, as codexInput reads the box.
const (
	codexLargePaste  = 1000
	codexStandInHead = "[PastedContent"
)

func codexStandInOf(n int) string { return codexStandInHead + strconv.Itoa(n) + "chars]" }

func startShown(shown, text string) bool {
	start := []rune(noSpace(text))
	if len(start) > 20 {
		start = start[:20]
	}
	return shown != "" && (strings.Contains(shown, string(start)) || strings.Contains(shown, "[Pastedtext"))
}

func codexInput(screen string) string {
	lines := cleanLines(screen)
	at := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, composerMark) && !menuChoice.MatchString(t) {
			at = i
		}
	}
	if at < 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.TrimPrefix(strings.TrimSpace(lines[at]), composerMark))
	for _, line := range lines[at+1:] {
		if strings.TrimSpace(line) == "" || !strings.HasPrefix(line, "  ") {
			break
		}
		b.WriteString(line)
	}
	return noSpace(b.String())
}

// ---- cleaning a reply ----

const (
	// MaxReplyRunes is the most characters a one-line reply may have: what
	// Reply sends (a fold's summary, a reply for a blocked worker in one go,
	// the autopilot's brief) and what the reply box sends to a Codex agent.
	MaxReplyRunes = 2000
	// MaxMessageRunes is the most characters a message typed in the reply box
	// may have for a Claude agent (ReplyMessage). A message longer than
	// MaxSendBytes goes to tmux on the standard input of load-buffer, which
	// has no size limit of its own (an argument does: tmux 3.6b refuses a
	// command of about 9,900 bytes, which is why MaxSendBytes is 8,000), so
	// the cap is a choice: about four pages of text.
	MaxMessageRunes = 10000
	// maxMessageBytes caps a message in bytes too. A character is at most 4
	// bytes in UTF-8, so MaxMessageRunes is always the cap that is reached.
	maxMessageBytes = 4 * MaxMessageRunes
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
	return cleanReplyUpTo(text, MaxReplyRunes, MaxSendBytes)
}

func cleanReplyUpTo(text string, most, mostBytes int) (cleaned string, cut bool) {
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
		if runes == most || b.Len()+utf8.RuneLen(r) > mostBytes {
			cut = true
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimRight(b.String(), " "), cut
}

// lineBreak says r ends a line: a line feed, a carriage return (a CRLF pair
// is one break), the next-line control (U+0085) and the Unicode line and
// paragraph separators (U+2028, U+2029).
func lineBreak(r rune) bool {
	return r == '\n' || r == '\r' || r == 0x85 || r == 0x2028 || r == 0x2029
}

// tabSpaces is what a tab becomes in a message: the reply box turns a tab
// into the same four spaces.
const tabSpaces = "    "

// CleanMessage prepares a message from the reply box for a Claude agent. It
// is CleanReply that keeps the line breaks: a CRLF (or a lone CR, or a
// Unicode line separator) becomes one "\n", a tab becomes four spaces and any
// other white space one space (runs of spaces stay, so an indented line keeps
// its indent), and every control, format, bidi, zero-width and variation
// character is dropped as before. Spaces at the end of a line go, blank lines
// at the start and the end go, more than two blank lines in a row become two,
// and the message starts at its first character that is not white space (so
// the "/", "!" and "#" rule sees it). The result is cut to MaxMessageRunes
// characters; cut says text was dropped.
func CleanMessage(text string) (cleaned string, cut bool) {
	return cleanMessageUpTo(text, MaxMessageRunes, maxMessageBytes)
}

func cleanMessageUpTo(text string, most, mostBytes int) (cleaned string, cut bool) {
	var lines []string
	var line strings.Builder
	prevCR := false
	for _, r := range text {
		if r == '\n' && prevCR { // the second half of a CRLF
			prevCR = false
			continue
		}
		prevCR = r == '\r'
		switch {
		case lineBreak(r):
			lines = append(lines, strings.TrimRight(line.String(), " "))
			line.Reset()
			continue
		case r == '\t':
			line.WriteString(tabSpaces)
			continue
		case unicode.IsSpace(r):
			r = ' '
		}
		if hiddenRune(r) {
			continue
		}
		line.WriteRune(r)
	}
	lines = append(lines, strings.TrimRight(line.String(), " "))
	var b strings.Builder
	blanks, runes := 0, 0
	for _, l := range lines {
		if b.Len() == 0 {
			l = strings.TrimLeft(l, " ")
			if l == "" {
				continue // blank lines and spaces before the first character
			}
		}
		if l == "" {
			blanks++
			continue
		}
		next := strings.Repeat("\n", min(blanks, 2)+1)
		if b.Len() == 0 {
			next = ""
		}
		blanks = 0
		for _, r := range next + l {
			if runes == most || b.Len()+utf8.RuneLen(r) > mostBytes {
				return strings.TrimRight(b.String(), " \n"), true
			}
			b.WriteRune(r)
			runes++
		}
	}
	return b.String(), false
}

func keepsMessageLines(program string) bool {
	k := programs.ByProgram(program)
	return k.IsClaudeCode() || k.IsOpenCode() || k.IsGrok()
}

// MessageLimit is the most characters ReplyMessage types into an agent of
// program.
func MessageLimit(program string) int {
	if keepsMessageLines(program) {
		return MaxMessageRunes
	}
	return MaxReplyRunes
}

// MessageSize is how many characters of text would arrive in an agent of
// program: counted after the cleaning ReplyMessage does, with nothing cut.
func MessageSize(program, text string) int {
	clean := cleanReplyUpTo
	if keepsMessageLines(program) {
		clean = cleanMessageUpTo
	}
	whole, _ := clean(text, math.MaxInt, math.MaxInt)
	return utf8.RuneCountInString(whole)
}

// TooLongError is a message ReplyMessage did not type because it is longer
// than Arbor types into the agent's program: nothing was typed.
type TooLongError struct {
	Program    string
	Size, Most int
	First      bool // typed as a first message, counted in bytes
}

// TooLong is the TooLongError of text for an agent of program, nil when it
// fits whole.
func TooLong(program, text string) *TooLongError {
	if size, most := MessageSize(program, text), MessageLimit(program); size > most {
		return &TooLongError{Program: program, Size: size, Most: most}
	}
	return nil
}

// Sizes is "20,000 characters, Codex takes 2,000".
func (e *TooLongError) Sizes() string {
	if e.First {
		return GroupDigits(e.Size) + " bytes, " + programs.ByProgram(e.Program).Name + " takes " + GroupDigits(e.Most) + " in a first message"
	}
	return GroupDigits(e.Size) + " characters, " + programs.ByProgram(e.Program).Name + " takes " + GroupDigits(e.Most)
}

func (e *TooLongError) Error() string {
	return e.Sizes() + "; shorten it, or open the agent and paste it there"
}

// GroupDigits writes n with a comma between thousands ("10,000").
func GroupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func textProblem(k programs.Kind, text string) string {
	if why := ReplyPrefixProblem(text); why != "" {
		return why
	}
	switch {
	case k.IsOpenCode():
		return openCodeTextProblem(text)
	case k.IsGrok():
		return grokTextProblem(text)
	}
	return ""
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

// ErrBoxHoldsPaste is the refusal, before anything is typed, when Claude's
// input box already shows a "[Pasted text #N ...]" stand-in: a paste of
// Arbor's would join it, and the look before Enter could not tell the two
// apart.
var ErrBoxHoldsPaste = errors.New("the agent's input box already holds a pasted text; open the agent and send or clear it")

// ErrLeftInBox is a reply that was pasted into the agent's input box but not
// sent: the look after the paste did not show it (or the read or Enter
// failed), so Enter was not pressed and the text sits in the agent's box. An
// error that is ErrLeftInBox is also its cause (ErrScreenChanged when the
// screen was not the message), so callers that take ErrScreenChanged as
// "text may be in the box" still do. Every other error of a reply means
// nothing was typed.
var ErrLeftInBox = errors.New("the text is in the agent's input box, unsent")

// leftInBox is ErrLeftInBox with its cause. It is also ErrPasteTried.
type leftInBox struct{ cause error }

func (e leftInBox) Error() string   { return ErrLeftInBox.Error() + ": " + whyOnly(e.cause) }
func (e leftInBox) Unwrap() []error { return []error{ErrLeftInBox, ErrPasteTried, e.cause} }

// ErrPasteTried is every error of a reply that came once the paste had been
// tried: the text may be in the agent's input box (a paste cut short by a
// timeout or by Arbor quitting may have reached tmux). Every other error of a
// reply came before the paste and typed nothing. ErrLeftInBox is one.
var ErrPasteTried = errors.New("the paste was tried; the text may be in the agent's input box")

// pasteTried is a failed paste step, with its cause.
type pasteTried struct{ cause error }

func (e pasteTried) Error() string   { return e.cause.Error() }
func (e pasteTried) Unwrap() []error { return []error{ErrPasteTried, e.cause} }

var ErrSendTried = errors.New("the key send was tried; the key may have reached the agent")

var ErrEnterPressed = errors.New("Enter was pressed, and the screen did not show whether it ran")

type enterTried struct{ cause error }

func (e enterTried) Error() string   { return ErrEnterPressed.Error() + ": " + whyOnly(e.cause) }
func (e enterTried) Unwrap() []error { return []error{ErrEnterPressed, e.cause} }

var ErrPaneEnded = errors.New("the agent ended while the text went in, and its pane is gone")

type paneEnded struct{ cause error }

func (e paneEnded) Error() string   { return e.cause.Error() }
func (e paneEnded) Unwrap() []error { return []error{ErrPaneEnded, e.cause} }

func (d *Desk) paneEndedOr(ctx context.Context, pane string, err error) error {
	if !errors.Is(err, ErrPasteTried) {
		return err
	}
	if _, gone := d.PaneSession(ctx, pane); PaneGone(gone) {
		return paneEnded{err}
	}
	return err
}

type sendTried struct{ cause error }

func (e sendTried) Error() string   { return e.cause.Error() }
func (e sendTried) Unwrap() []error { return []error{ErrSendTried, e.cause} }

var ErrArrowSent = errors.New("an arrow key went in, but Enter was not pressed")

type arrowSent struct{ cause error }

func (e arrowSent) Error() string { return ErrArrowSent.Error() + ": " + whyOnly(e.cause) }
func (e arrowSent) Unwrap() error { return ErrArrowSent }

func whyOnly(refusal error) string {
	why, _, _ := strings.Cut(refusal.Error(), "; nothing was typed")
	return why
}

func (d *Desk) moveThenEnter(ctx context.Context, t Target, g agentGuard, steps int, chosen func(screen string) bool) error {
	key := "Down"
	if steps < 0 {
		key, steps = "Up", -steps
	}
	sent := 0
	for ; sent < steps; sent++ {
		if err := d.answerKey(ctx, t, g, key); err != nil {
			return afterArrows(sent, err)
		}
	}
	if !sleepCtx(ctx, d.EnterDelay) { // let the cursor move before looking
		return afterArrows(sent, ctx.Err())
	}
	after, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return afterArrows(sent, err)
	}
	if !chosen(after) {
		return ErrScreenChanged
	}
	return afterArrows(sent, d.answerKey(ctx, t, g, "Enter"))
}

func afterArrows(sent int, err error) error {
	if err == nil || sent == 0 || errors.Is(err, ErrSendTried) {
		return err
	}
	return arrowSent{err}
}

func (d *Desk) answerKey(ctx context.Context, t Target, g agentGuard, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	refused, err := d.press(ctx, g, key, keyRefused+key)
	switch {
	case err != nil:
		return sendTried{err}
	case refused:
		return d.whyRefused(ctx, t, programs.ByProgram(ProgramClaude))
	}
	return nil
}

const keyRefused = "arbor-key-refused-"

func (d *Desk) whyRefused(ctx context.Context, t Target, k programs.Kind) error {
	if in, err := d.PaneInMode(ctx, t.PaneID); err == nil && in {
		return ErrPaneInMode
	}
	if err := d.checkTarget(ctx, t, k); err != nil {
		return err
	}
	return ErrProcessUnread
}

// beforePasteKey is the context key of WithBeforePaste's function.
type beforePasteKey struct{}

type afterPasteKey struct{}

func WithAfterPaste(ctx context.Context, f func()) context.Context {
	return context.WithValue(ctx, afterPasteKey{}, f)
}

// WithBeforePaste gives a reply a function to call right before its paste
// step, after every check: an error from it refuses the reply there, with
// nothing typed. (A held message stamps its "being sent" mark again there.)
func WithBeforePaste(ctx context.Context, f func() error) context.Context {
	return context.WithValue(ctx, beforePasteKey{}, f)
}

// ErrPaneInMode is the refusal, before anything is typed, when the agent's
// pane is in a tmux mode (copy mode, say): tmux gives a paste to the program
// but keeps Enter for the mode, so a reply would sit unsent while Arbor said
// it was sent (checked on tmux 3.6b).
var ErrPaneInMode = errors.New("the agent" + inModeWhy + " (" + inModeFirst + "); nothing was typed")

// PaneInMode reports whether the pane is in a tmux mode (#{pane_in_mode}).
func (d *Desk) PaneInMode(ctx context.Context, paneID string) (bool, error) {
	if !paneIDPattern.MatchString(paneID) {
		return false, errors.New("not a pane Arbor can read")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", paneID, "#{pane_id}\t#{pane_in_mode}")
	if err != nil {
		return false, err
	}
	id, mode, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if id != paneID {
		return false, ErrNotAgent
	}
	return mode != "0", nil
}

// ErrBoxNotEmpty is the refusal, before anything is typed, when Claude's or
// Antigravity's input box already holds typed text (a draft of the owner's, or another
// window's reply left there): a paste would join it.
var ErrBoxNotEmpty = errors.New("the agent's input box already holds text; open the agent and send or clear it")

// ErrNotAgent is the refusal when the pane does not run the agent any more.
var ErrNotAgent = errors.New("that pane is not running the agent any more")

var ErrTypedAtShell = errors.New("the agent ended as the text was pasted; the text is on the shell's line in its pane")

var ErrEndedWhilePasting = errors.New("the agent ended as the text was pasted; the shell in its pane may have it")

type closerCause struct {
	text string
	kind error
}

func (e closerCause) Error() string { return e.text }
func (e closerCause) Unwrap() error { return e.kind }

var ErrEndedInBox error = closerCause{"the agent ended with the text in its input box", ErrEndedWhilePasting}

const (
	stoppedWhy   = " was stopped"
	stoppedFirst = "continue it first (fg in its pane)"
	inModeWhy    = "'s pane is in copy mode"
	inModeFirst  = "press q there"
)

var ErrStoppedInBox error = closerCause{"the agent" + stoppedWhy + "; " + stoppedFirst, ErrScreenChanged}

func WhyInBox(who string, err error) (why, first string) {
	switch {
	case errors.Is(err, ErrStoppedInBox):
		return who + stoppedWhy, stoppedFirst
	case errors.Is(err, ErrPaneInMode):
		return who + inModeWhy, inModeFirst
	}
	return "", ""
}

var ErrStoppedAtShell error = closerCause{"the agent was stopped as the text was typed; the text is on the shell's line in its pane", ErrTypedAtShell}

var ErrStoppedWhileTyping error = closerCause{"the agent was stopped as the text was typed; the shell in its pane may have it", ErrEndedWhilePasting}

var ErrProcessUnread = errors.New("Arbor could not check the agent's process just now; nothing was typed, try again in a moment")

// Target is a pane Arbor may type into: the pane's id, the tmux session it is
// in, and the agent's process id (Claude Code; 0 for the other programs, which
// are found by the program tmux runs in the pane or, when a shell is in front
// there, by their own process below it). The caller got them from the poll that
// identified the agent (the process followed up through its parents to the
// pane). Cards and Conversation, for a target that is the pane's shell, are
// the session card folder and the conversation the claude below must be in.
type Target struct {
	PaneID       string
	Session      string
	PID          int
	Start        string
	Cards        string
	Conversation string
	RecordPID    int
	RecordStart  string
}

func (t Target) SameAgent(o Target) bool {
	return t.PaneID == o.PaneID && t.Session == o.Session && t.PID == o.PID
}

// shells are the programs a pane runs when the agent is gone, or while a
// wrapper script runs it as a child. Arbor types into a pane with one in front
// only once it has found the agent's own process below it.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true, "tcsh": true, "csh": true, "nu": true, "pwsh": true, "login": true}

// checkTarget refuses anything that is not the agent in a plain pane: a bad
// id, Arbor's own pane (or, only when tmux does not say which pane Arbor is
// in, Arbor's whole session), a pane that is in
// another session than the poll said, a pane whose program is a shell (unless
// the agent runs below that shell, in the foreground process group on the
// pane's terminal: for Claude Code the agent process, or the one claude below
// the shell when the target is the shell itself, still running claude,
// runsClaude and holdsTerminal; for every other program its one process there,
// readerIn), an agent process that is stopped, gone or no longer inside that
// pane, or (every program but Claude Code) a pane that does not run that
// program. A process that can't be read below a shell is ErrProcessUnread.
//
// One pane in another session passes: an agent shown beside Arbor. Showing it
// moves its pane into Arbor's own session, so tmux names Arbor's session, but
// the pane carries the @arbor-origin mark naming the session it came from.
// Such a pane is accepted when it sits in Arbor's own session and its mark is
// well formed and names t.Session (shownFrom), or when another Arbor window
// shows it: its mark names t.Session and the stand-in tagged with its id sits
// in t.Session (shownAway, shown.go). Every other check still applies.
func (d *Desk) checkTarget(ctx context.Context, t Target, k programs.Kind) error {
	_, _, err := d.checkedAgent(ctx, t, k)
	return err
}

func (d *Desk) checkedAgent(ctx context.Context, t Target, k programs.Kind) (pid int, current string, err error) {
	if pid, current, err = d.agentIn(ctx, t, k); err == nil {
		_, err = d.readsKeys(ctx, t, k, pid)
	}
	if err != nil {
		return 0, "", err
	}
	return pid, current, nil
}

func (d *Desk) agentIn(ctx context.Context, t Target, k programs.Kind) (pid int, current string, err error) {
	if !k.Allows(programs.Reply) || !k.IsClaudeCode() && !k.IsCodex() && !k.IsAntigravity() && !k.IsOpenCode() && !k.IsGrok() && !k.IsMuse() {
		return 0, "", ErrNotAgent
	}
	if !paneIDPattern.MatchString(t.PaneID) || !ValidName(t.Session) {
		return 0, "", errors.New("not a pane Arbor can type into")
	}
	ownPane := d.Getenv("TMUX_PANE")
	if ownPane != "" && ownPane == t.PaneID {
		return 0, "", errors.New("that is Arbor's own pane")
	}
	// Arbor is its pane, not its session: an agent the owner started in
	// another window of the session Arbor runs in is typed into like any
	// other. Only when tmux does not name Arbor's pane is the whole session
	// refused, since any pane of it could then be Arbor's.
	ownSession, inOwn, err := d.OwnSession(ctx)
	if err != nil {
		return 0, "", err
	} else if inOwn && ownPane == "" && ownSession == t.Session {
		return 0, "", errors.New("that is Arbor's own session, and tmux does not say which pane Arbor is")
	}
	// The answer starts with the pane's own id: for a pane that is gone tmux
	// answers about some other pane, and nothing may be typed into that.
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", t.PaneID,
		"#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_start_command}")
	if err != nil {
		return 0, "", err
	}
	id, rest, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != t.PaneID {
		return 0, "", ErrNotAgent
	}
	f := strings.SplitN(rest, "\t", 4)
	if len(f) != 4 {
		return 0, "", ErrNotAgent
	}
	if f[0] != t.Session && !(inOwn && f[0] == ownSession && d.shownFrom(ctx, t.PaneID, ownSession, t.Session)) {
		// Shown beside another Arbor window: its marks still name t.Session.
		if _, ok := d.shownAway(ctx, t.PaneID, t.Session); !ok {
			return 0, "", ErrNotAgent
		}
	}
	current = f[1]
	start := f[3]
	isShell := shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(current), "-"))]
	panePID, _ := strconv.Atoi(f[2])
	if !k.IsClaudeCode() {
		if isShell {
			switch at := d.readerIn(ctx, t.PaneID, k); {
			case at.stopped:
				return 0, "", ErrStoppedInFront
			case at.pid > 1 && !at.wrapper:
				return at.pid, current, nil
			case at.unread:
				return 0, "", ErrProcessUnread
			}
			return 0, "", ErrNotAgent
		}
		if !IsProgramCommand(k.Program, current, start) {
			return 0, "", ErrNotAgent
		}
		return 0, current, nil
	}
	if t.PID <= 1 {
		return 0, "", ErrNotAgent
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return 0, "", err
	}
	if _, alive := parents[t.PID]; !alive {
		return 0, "", ErrNotAgent
	}
	if t.Start != "" {
		if d.ReadStart == nil {
			return 0, "", ErrProcessUnread
		}
		got, err := d.ReadStart(t.PID)
		switch {
		case err != nil:
			return 0, "", ErrProcessUnread
		case !claudecode.SameProcess(t.PID, t.Start, claudecode.FromTable(map[int]string{t.PID: got})):
			return 0, "", ErrNotAgent
		}
	}
	if _, ok := walkToPane(parents, t.PID, func(p int) bool { return p == panePID }); !ok {
		return 0, "", ErrNotAgent
	}
	pid = t.PID
	if isShell && pid == panePID {
		if pid, err = d.onlyClaudeBelow(ctx, parents, panePID, t); err != nil {
			return 0, "", err
		}
	}
	// Never an Arbor window, this one's or another's: a claude Arbor runs as
	// its own child (a headless claude -p, say) sits under Arbor's pane, and
	// Arbor's pane is never typed into. The pane's program is Arbor, or a
	// process between the agent and the pane is.
	if d.arborPane(ctx, parents, pid, panePID, current) {
		return 0, "", errArborPane
	}
	// Below a shell, the agent (the one claude below it, when the target is
	// the shell) is never the shell itself, its command line is still
	// claude's, and it is in the terminal's foreground process group.
	if isShell {
		if pid == panePID || !d.runsClaude(ctx, pid) {
			return 0, "", ErrNotAgent
		}
		if holds, _, err := d.holdsTerminal(ctx, pid, t.PaneID); err != nil || !holds {
			return 0, "", ErrNotAgent
		}
	}
	if err := d.showsParked(ctx, t.PaneID, pid); err != nil {
		return 0, "", err
	}
	return pid, current, nil
}

func (d *Desk) onlyClaudeBelow(ctx context.Context, parents map[int]int, panePID int, t Target) (int, error) {
	if d.ReadArgs == nil || d.ReadStart == nil || t.Cards == "" {
		return 0, ErrNotAgent
	}
	pane := map[int]bool{panePID: true}
	var below []int
	for p := range parents {
		if p != panePID && HasAncestor(parents, p, pane) {
			below = append(below, p)
		}
	}
	args, err := d.ProcessArgs(ctx, below)
	if err != nil {
		return 0, ErrProcessUnread
	}
	found, conversation := 0, ""
	for _, p := range below {
		if !isClaudeArgs(args[p]) {
			continue
		}
		card, err := claudecode.ReadCard(t.Cards, p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return 0, ErrProcessUnread
		}
		start, err := d.ReadStart(p)
		if err != nil {
			return 0, ErrProcessUnread
		}
		if !card.Interactive() || !card.IsLive(claudecode.FromTable(map[int]string{p: start})) {
			continue
		}
		if found != 0 {
			return 0, ErrNotAgent
		}
		found, conversation = p, card.SessionID
	}
	if found == 0 || t.Conversation != "" && conversation != t.Conversation {
		return 0, ErrNotAgent
	}
	return found, nil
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
func isClaudeArgs(line string) bool { return ClaudeAt(strings.Fields(line)) >= 0 }

// foregroundIn reports whether process pid is in the foreground process group
// of the terminal of pane: its process group is the terminal's foreground
// process group, its terminal is the pane's, and it is not stopped: a stopped
// program can keep the terminal and reads no key. It is the proof checkTarget asks for
// when tmux names a shell as the pane's program but the agent runs below it,
// as when a script ("zsh launch.sh") runs claude without exec: tmux names the
// leader of the foreground group, the script's shell, while claude is in that
// same group and reads the keys. A claude started in the background with &
// behind an interactive shell is in a group of its own that is not the
// terminal's foreground group (the shell's is), so keys typed into the pane go
// to the shell and it is refused.
func (d *Desk) foregroundIn(ctx context.Context, pid int, pane string) bool {
	front, err := d.frontIn(ctx, pid, pane)
	return err == nil && front
}

func (d *Desk) frontIn(ctx context.Context, pid int, pane string) (bool, error) {
	holds, stopped, err := d.holdsTerminal(ctx, pid, pane)
	if err == nil && holds && stopped {
		return false, ErrStoppedInFront
	}
	return holds, err
}

func (d *Desk) holdsTerminal(ctx context.Context, pid int, pane string) (holds, stopped bool, err error) {
	if d.ReadJob == nil {
		return false, false, ErrProcessUnread
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_tty}")
	if err != nil {
		return false, false, err
	}
	id, tty, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != pane || !strings.HasPrefix(tty, "/dev/") {
		return false, false, ErrProcessUnread
	}
	job, err := d.ReadJob(ctx, pid)
	if err != nil {
		return false, false, err
	}
	holds = job.PGID > 1 && job.PGID == job.TPGID && job.TTY != "" && "/dev/"+strings.TrimPrefix(job.TTY, "/dev/") == tty
	return holds, job.Stopped, nil
}

// Job is how a process stands on its terminal: its process group, the
// terminal's foreground process group (0 or less when it has no terminal),
// the terminal's name as ps prints it ("ttys012", "pts/3"), and whether the
// process is stopped (SIGSTOP, Ctrl-Z).
type Job struct {
	PGID, TPGID int
	TTY         string
	Stopped     bool
}

// psJob reads one process's Job with ps.
func (d *Desk) psJob(ctx context.Context, pid int) (Job, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	ps := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "ps", args...)
		cmd.Env = cleanEnv()
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("ps: %w", err)
		}
		return string(out), nil
	}
	out, err := ps("-o", "stat=,pgid=,tpgid=,tty=", "-p", strconv.Itoa(pid))
	if err != nil {
		return Job{}, err
	}
	state, rest, _ := strings.Cut(strings.TrimSpace(out), " ")
	job, err := parseJob(rest)
	if err != nil {
		return Job{}, err
	}
	job.Stopped = strings.HasPrefix(state, "T")
	if strings.HasPrefix(state, "D") && job.PGID > 1 && job.PGID == job.TPGID {
		if group, err := ps("-ww", "-o", "pid=,ppid=,pgid=,stat=,args=", "-t", job.TTY); err == nil {
			job.Stopped = stoppedStartingChild(group, pid)
		}
	}
	return job, nil
}

func stoppedStartingChild(out string, pid int) bool {
	type process struct{ parent, group, state, args string }
	all := map[string]process{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 4 {
			all[f[0]] = process{f[1], f[2], f[3], strings.Join(f[4:], " ")}
		}
	}
	own := strconv.Itoa(pid)
	self, listed := all[own]
	if !listed || !strings.HasPrefix(self.state, "D") {
		return false
	}
	for _, p := range all {
		if p.parent == own && p.group == self.group && p.args == self.args && strings.HasPrefix(p.state, "T") {
			return true
		}
	}
	return false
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
// (send-keys -l), with no Enter: all three programs take the digit alone. It goes
// through the same guard inside tmux as a reply's paste (agentGuard): the
// pane must be as it was when the prompt was read, and the agent must still
// run in it, at the moment tmux types the digit. It returns the short label
// of the option that was chosen. A prompt that has changed, or a pane the
// guard refuses, is ErrScreenChanged (ErrNotAgent when the agent ended) and
// nothing is typed.
func (d *Desk) AnswerChoice(ctx context.Context, t Target, want Prompt, n int) (string, error) {
	label := want.ShortLabel(n)
	if !want.Answerable() || label == "" || n < 1 || n > 9 {
		return "", errors.New("there is no such option")
	}
	if want.PaneID != t.PaneID {
		return "", ErrScreenChanged // the prompt was read from another pane
	}
	if in, err := d.PaneInMode(ctx, t.PaneID); err != nil {
		return "", err
	} else if in {
		return "", ErrPaneInMode
	}
	if want.Kind == PromptClaudeStartup {
		return d.answerStartup(ctx, t, want, n, label)
	}
	if want.Kind == PromptClaudeTrust {
		return d.answerTrust(ctx, t, want, n, label)
	}
	pid, name, err := d.checkedAgent(ctx, t, want.Kind.program())
	if err != nil {
		return "", err
	}
	tries := 1
	if want.Kind == PromptGrokApproval {
		tries = grokAnswerTries
	}
	for ; ; tries-- {
		refused, err := d.pressDigit(ctx, t, want, n, pid, name)
		switch {
		case errors.Is(err, ErrSendTried):
			return label, err
		case err != nil:
			return "", err
		case !refused:
			return label, nil
		}
		if gone, err := d.agentGone(ctx, t, pid, name); err == nil && gone {
			return "", ErrNotAgent
		}
		if tries <= 1 {
			return "", ErrScreenChanged
		}
	}
}

func (d *Desk) pressDigit(ctx context.Context, t Target, want Prompt, n, pid int, name string) (refused bool, err error) {
	token := replyToken()
	screen, err := d.captureForPaste(ctx, t.PaneID, false, token)
	if err != nil {
		return false, err
	}
	if got := ParsePromptFor(want.Program().Program, screen); got.Kind != want.Kind || got.Block != want.Block || want.Whole && !got.Whole {
		return false, ErrScreenChanged
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	g := agentGuard{pane: t.PaneID, token: token, pid: pid, name: name}
	if refused, err = d.press(ctx, g, "-l -- "+strconv.Itoa(n), digitRefused); err != nil {
		return false, sendTried{err}
	}
	return refused, nil
}

const digitRefused = "arbor-digit-refused"

// replyCounter makes the paste buffer names different.
var replyCounter int64

// ReplyMessage is Reply for a message typed in the reply box. For a Claude
// agent its line breaks stay (CleanMessage), it may be up to MaxMessageRunes
// characters, and the look after the paste wants the box to show exactly that
// message, in one of the three shapes Claude Code draws (messageShown). An
// OpenCode agent keeps its line breaks too, and the look after wants the
// message or OpenCode's own stand-in for it (openCodePasted). For a Codex
// agent it is Reply: nobody has looked at how Codex shows a paste of several
// lines, so the message goes as one line. A message longer than the program's
// limit (MessageLimit) is refused whole, before anything is typed
// (TooLongError): it is never cut.
func (d *Desk) ReplyMessage(ctx context.Context, t Target, program, text string) (cut bool, err error) {
	if e := TooLong(program, text); e != nil {
		return false, e
	}
	if !keepsMessageLines(program) {
		return d.Reply(ctx, t, program, text)
	}
	text, cut = CleanMessage(text)
	return cut, d.paneEndedOr(ctx, t.PaneID, d.pasteReply(ctx, t, program, text, programs.ByProgram(program).IsClaudeCode()))
}

// Reply types text into the target pane and presses Enter, as one pasted
// message. Before pasting it checks the target (checkTarget) and that the
// agent is idle at its input line (ReplyReady). After pasting it reads the
// screen again and presses Enter only if the input line still shows the start
// of the pasted text and is still ready; otherwise the text is left in the
// agent's box and the error is ErrLeftInBox (also ErrScreenChanged). The text is cleaned
// (CleanReply: one line, at most MaxReplyRunes characters) and goes through
// tmux as arguments, never through a shell, in a bracketed paste
// (paste-buffer -p). cut says the text was shortened.
func (d *Desk) Reply(ctx context.Context, t Target, program, text string) (cut bool, err error) {
	text, cut = CleanReply(text)
	return cut, d.paneEndedOr(ctx, t.PaneID, d.pasteReply(ctx, t, program, text, false))
}

// pasteReply is the one way a reply is typed: the checks before, the paste,
// the look after and Enter. text is already cleaned. message is true for a
// message of the reply box to a Claude agent (ReplyMessage): the look after
// wants the whole message in the box (messageShown); for a one-line reply it
// wants the start of the text on the input line, as it always has. A Claude
// box that already shows a "[Pasted text" stand-in is refused before anything
// is typed (ErrBoxHoldsPaste); a box that scrolled (scrolledPaste) is taken
// only when it was empty before the paste. The look after is repeated for
// about 2 s (lookAgain) before the text is left in the box.
func (d *Desk) pasteReply(ctx context.Context, t Target, program, text string, message bool) error {
	if text == "" {
		return errors.New("nothing to send")
	}
	k := programs.ByProgram(program)
	if why := textProblem(k, text); why != "" {
		return errors.New("the reply " + why)
	}
	pid, name, err := d.checkedAgent(ctx, t, k)
	if err != nil {
		return err
	}
	// A pane in copy mode takes the paste for the program but Enter for
	// itself: refused, nothing typed.
	if in, err := d.PaneInMode(ctx, t.PaneID); err != nil {
		return err
	} else if in {
		return ErrPaneInMode
	}
	token := replyToken()
	// Claude's screen is read with its styles, to tell typed text in its box
	// from the dim placeholder; the rest of the checks read it plain.
	var screen, styled string
	var look openCodeLook
	if k.IsOpenCode() {
		var out string
		out, err = d.captureWith(ctx, t.PaneID, true, true, token)
		look = readOpenCodeLook(out)
		screen = look.plain()
	} else if k.IsClaudeCode() || k.IsAntigravity() || k.IsCodex() {
		styled, err = d.captureForPaste(ctx, t.PaneID, true, token)
		screen = plainOf(styled)
	} else {
		screen, err = d.captureForPaste(ctx, t.PaneID, false, token)
	}
	if err != nil {
		return err
	}
	if ok, _ := ReplyReady(screen, program); !ok {
		if k.IsOpenCode() {
			return openCodeRefusal(look)
		}
		return ErrScreenChanged
	}
	// Claude's box before the paste must be empty: a paste would join text
	// already there, an older stand-in would pass for this paste's, and a box
	// that held text cannot be told from the message once it scrolls. When
	// the box can't be read (no closed box at the bottom), only a stand-in
	// refuses, and a scrolled box is not taken after the paste.
	emptyBefore := false
	if k.IsClaudeCode() {
		typed, found := ClaudeInputText(styled)
		box, _ := claudeBox(screen)
		switch {
		case strings.Contains(noSpace(typed), "[Pastedtext") || strings.Contains(box, "[Pastedtext"):
			return ErrBoxHoldsPaste
		case found && typed != "":
			return ErrBoxNotEmpty
		}
		emptyBefore = found
	}
	if k.IsAntigravity() {
		if typed, found := AntigravityInputText(styled); !found {
			return ErrScreenChanged
		} else if typed != "" {
			return ErrBoxNotEmpty
		}
	}
	// Codex's placeholder is told from typed text only by its dim style, so a
	// capture without any style says nothing about the box, except that a
	// stand-in for a long paste is never the placeholder.
	if k.IsCodex() {
		typed, _ := CodexInputText(styled)
		if strings.Contains(noSpace(typed), codexStandInHead) {
			return ErrBoxHoldsPaste
		}
		if typed != "" && strings.Contains(styled, "\x1b[") {
			return ErrBoxNotEmpty
		}
	}
	if k.IsMuse() {
		if typed, found := MuseInputText(screen); !found {
			return ErrScreenChanged
		} else if typed != "" {
			return ErrBoxNotEmpty
		}
	}
	if k.IsOpenCode() {
		if box, r, _ := look.atBox(); r != Ready {
			return openCodeRefusal(look)
		} else if typed, found := look.typed(box); !found {
			return openCodeRefusal(look)
		} else if typed != "" {
			return ErrBoxNotEmpty
		}
		if r, _ := openCodeReady(look); r != Ready {
			return openCodeRefusal(look)
		}
	}
	if k.IsGrok() {
		if box, r, _ := grokAtBox(cleanLines(screen)); r != Ready {
			return ErrScreenChanged
		} else if box.typed() != "" {
			return ErrBoxNotEmpty
		}
	}
	if pid, err = d.readsKeys(ctx, t, k, pid); err != nil {
		return err
	}
	if f, ok := ctx.Value(beforePasteKey{}).(func() error); ok && f != nil {
		if err := f(); err != nil {
			return err // nothing typed
		}
	}
	guard := agentGuard{pane: t.PaneID, token: token, pid: pid, name: name, load: k.IsAntigravity() || k.IsOpenCode() || k.IsGrok() || k.IsMuse(), look: k.IsOpenCode()}
	if err := d.paste(ctx, guard, text); errors.Is(err, errPasteRefused) {
		if gone, err := d.agentGone(ctx, t, pid, name); err == nil && gone {
			return ErrNotAgent
		}
		return ErrScreenChanged
	} else if err != nil {
		return pasteTried{err} // a paste cut short may have reached the box
	}
	if f, ok := ctx.Value(afterPasteKey{}).(func()); ok && f != nil {
		f()
	}
	shown := func(after string) bool {
		scrolled := k.IsClaudeCode() && emptyBefore && scrolledPaste(after, text)
		if message {
			return messageShown(after, text) || scrolled
		}
		if k.IsAntigravity() {
			return antigravityPasted(after, text)
		}
		if k.IsMuse() {
			return musePasted(after, text)
		}
		if k.IsOpenCode() {
			return openCodePasted(readOpenCodeLook(after), text)
		}
		if k.IsGrok() {
			return grokPasted(after, text)
		}
		if k.IsCodex() {
			return codexPasted(after, text)
		}
		return pastedReady(after, program, text) && pastedStart(after, text) || scrolled
	}
	return d.enterOnceShown(ctx, t, k, guard, text, shown, ErrScreenChanged)
}

func (d *Desk) enterOnceShown(ctx context.Context, t Target, k programs.Kind, g agentGuard, text string, shown func(string) bool, unseen error) error {
	// Looking again is worth it only while the agent is still at rest at its
	// input line: one that works or asks something is not waited for.
	atRest := func(after string) bool {
		return pastedReady(after, k.Program, text)
	}
	g.token += "-enter"
	ok, last, err := d.lookAgain(ctx, g, shown, atRest)
	if err != nil {
		return pasteTried{fmt.Errorf("%w (%v)", ErrPasteUnknown, err)}
	}
	if k.IsOpenCode() {
		last = readOpenCodeLook(last).plain()
	}
	if !ok {
		return d.notTaken(ctx, t, g, last, text, false, unseen)
	}
	if err := d.enter(ctx, g); errors.Is(err, errEnterRefused) {
		return d.notTaken(ctx, t, g, lastRow(last), text, true, ErrScreenChanged)
	} else if err != nil {
		return leftInBox{err}
	}
	return nil
}

func (d *Desk) notTaken(ctx context.Context, t Target, g agentGuard, last, text string, seen bool, why error) error {
	now, err := d.agentNow(ctx, t, g.pid, g.name)
	atShell := onShellLine(last, text)
	switch {
	case err != nil:
		return pasteTried{fmt.Errorf("%w (%v)", ErrPasteUnknown, err)}
	case !now.runs && atShell:
		return pasteTried{ErrTypedAtShell}
	case !now.runs && seen:
		return pasteTried{ErrEndedInBox}
	case !now.runs:
		return pasteTried{ErrEndedWhilePasting}
	case now.shell && atShell:
		return pasteTried{ErrStoppedAtShell}
	case now.shell && !seen:
		return pasteTried{ErrStoppedWhileTyping}
	case now.shell:
		return leftInBox{ErrStoppedInBox}
	case why != ErrScreenChanged:
		return why
	case seen:
		if in, err := d.PaneInMode(ctx, t.PaneID); err == nil && in {
			return leftInBox{ErrPaneInMode}
		}
	}
	return leftInBox{why}
}

func (d *Desk) agentGone(ctx context.Context, t Target, pid int, name string) (bool, error) {
	now, err := d.agentNow(ctx, t, pid, name)
	return err == nil && (!now.runs || now.shell || now.front != name), err
}

type agentState struct {
	runs, shell bool
	front       string
}

func (d *Desk) agentNow(ctx context.Context, t Target, pid int, name string) (agentState, error) {
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", t.PaneID,
		"#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_dead}")
	if err != nil {
		return agentState{}, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) < 4 || f[0] != t.PaneID || len(f) > 4 && f[4] == "1" {
		return agentState{}, nil
	}
	now := agentState{front: f[2]}
	if pid <= 1 {
		now.runs = now.front == name
		return now, nil
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return agentState{}, err
	}
	if _, now.runs = parents[pid]; !now.runs || !shells[shellName(now.front)] {
		return now, nil
	}
	holds, _, err := d.holdsTerminal(ctx, pid, t.PaneID)
	if err != nil && now.front == name {
		return agentState{}, err
	}
	now.shell = err != nil || !holds
	return now, nil
}

// lookAgainTimes is how many times the screen is read after a paste before
// Arbor gives up on seeing it: the first read EnterDelay after the paste, the
// others half that apart (600 ms, then every 300 ms: about 2 s in all), so a
// slow redraw of a big paste is waited for.
const lookAgainTimes = 5

// lookAgain reads the pane after a paste until shown says the screen is the
// one Enter may go to, at most lookAgainTimes times: true on the first read
// that is, false when none was, or as soon as a read is not atRest (the
// agent works or asks: no later read may send). last is the last screen read.
func (d *Desk) lookAgain(ctx context.Context, g agentGuard, shown, atRest func(string) bool) (ok bool, last string, err error) {
	return d.lookUntil(ctx, func() (string, error) { return d.captureWith(ctx, g.pane, g.look, g.look, g.token) }, shown, atRest)
}

func (d *Desk) lookUntil(ctx context.Context, read func() (string, error), shown, atRest func(string) bool) (ok bool, last string, err error) {
	if !sleepCtx(ctx, d.EnterDelay) { // let the paste land before looking
		return false, "", ctx.Err()
	}
	for i := 1; ; i++ {
		after, err := read()
		if err != nil {
			return false, last, err
		}
		last = after
		if shown(after) {
			return true, last, nil
		}
		if i == lookAgainTimes || !atRest(after) {
			return false, last, nil
		}
		if !sleepCtx(ctx, d.EnterDelay/2) {
			return false, last, ctx.Err()
		}
	}
}

func onShellLine(screen, text string) bool {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	want := []rune(noSpace(lines[len(lines)-1]))
	if len(want) < 4 {
		return false
	}
	want = want[max(0, len(want)-40):]
	rows := strings.Split(screen, "\n")
	var tail []string
	for i := len(rows) - 1; i >= 0 && len(tail) < 2; i-- {
		if strings.TrimSpace(rows[i]) != "" {
			tail = append([]string{rows[i]}, tail...)
		}
	}
	return strings.Contains(noSpace(strings.Join(tail, "")), string(want))
}

// ClaudeInputText reads Claude's input box from a styled capture
// (capture-pane -e): the text typed in it, "" when it is empty. found is false
// when the screen shows no input line (a "❯" line with a rule line above it).
// Claude draws its placeholder (and prompt
// suggestions) dimmed, with the cursor as an inverse first letter, so those
// letters are not typed text. tmux carries a style from one line to the next,
// so the whole capture is read in order and a wrapped dim placeholder stays
// dim on its next row.
func ClaudeInputText(styled string) (typed string, found bool) {
	lines := strings.Split(strings.TrimRight(styled, "\n"), "\n")
	plain := make([]string, len(lines))
	rows := make([][]styledCell, len(lines))
	var sgr sgrState
	for i, l := range lines {
		rows[i] = sgr.cells(l)
		var b strings.Builder
		for _, c := range rows[i] {
			b.WriteRune(c.r)
		}
		plain[i] = strings.TrimSpace(b.String())
	}
	at := -1
	for i := 1; i < len(lines); i++ { // the last one: the box is at the bottom
		if strings.HasPrefix(plain[i], "❯") && strings.HasPrefix(plain[i-1], "─") {
			at = i
		}
	}
	if at < 0 {
		return "", false
	}
	var cells []styledCell
	for i := at; i < len(lines) && (i == at || !strings.HasPrefix(plain[i], "─")); i++ {
		row := rows[i]
		if i == at {
			for j, c := range row {
				if c.r == '❯' {
					row = row[j+1:]
					break
				}
			}
		}
		cells = append(cells, row...)
		cells = append(cells, styledCell{r: ' '})
	}
	var visible []styledCell
	for _, c := range cells {
		if c.r != ' ' {
			visible = append(visible, c)
		}
	}
	placeholder := len(visible) > 0
	for i, c := range visible {
		switch {
		case c.dim:
		case i == 0 && c.inverse && len(visible) > 1: // the cursor on the placeholder's first letter
		default:
			placeholder = false
		}
	}
	if placeholder {
		return "", true
	}
	var b strings.Builder
	for _, c := range cells {
		if !c.dim {
			b.WriteRune(c.r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " "), true
}

// plainOf is a styled capture with its escape sequences taken out: what
// capture-pane without -e prints.
func plainOf(styled string) string {
	lines := strings.Split(styled, "\n")
	var sgr sgrState
	for i, l := range lines {
		var b strings.Builder
		for _, c := range sgr.cells(l) {
			b.WriteRune(c.r)
		}
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// styledCell is one character of a styled capture and how it is drawn.
type styledCell struct {
	r            rune
	dim, inverse bool
}

// sgrState is the drawing style while a styled capture is read, carried from
// one line to the next as tmux does.
type sgrState struct{ dim, inverse bool }

// cells reads one line of a styled capture. SGR sequences set dim (2, off
// with 22 or 0) and inverse (7, off with 27 or 0); the arguments of a colour
// (38, 48 or 58 with ;5;N or ;2;R;G;B, and any colon form) are skipped, so a
// colour number is never read as a style. Any other escape sequence is
// skipped; a no-break space is a space.
func (st *sgrState) cells(line string) []styledCell {
	var out []styledCell
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == 0x1b {
			if i+1 < len(rs) && rs[i+1] == '[' {
				j := i + 2
				for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
					j++
				}
				if j < len(rs) && rs[j] == 'm' {
					st.apply(string(rs[i+2 : j]))
				}
				i = j
				continue
			}
			// Another escape (OSC and the like): skip to its end.
			for i+1 < len(rs) && rs[i+1] != 0x07 && rs[i+1] != '\\' {
				i++
			}
			i++
			continue
		}
		if r == 0xa0 {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		out = append(out, styledCell{r: r, dim: st.dim, inverse: st.inverse})
	}
	return out
}

// apply takes in one SGR sequence's parameters.
func (st *sgrState) apply(params string) {
	if params == "" {
		params = "0"
	}
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		p := ps[k]
		if strings.Contains(p, ":") {
			continue // a colon form (38:2::R:G:B, 4:3): its arguments are inside it
		}
		switch p {
		case "0", "":
			st.dim, st.inverse = false, false
		case "2":
			st.dim = true
		case "22":
			st.dim = false
		case "7":
			st.inverse = true
		case "27":
			st.inverse = false
		case "38", "48", "58":
			if k+1 < len(ps) {
				switch ps[k+1] {
				case "5":
					k += 2
				case "2":
					k += 4
				}
			}
		}
	}
}

// claudeBox is the text in Claude's input box, white space left out: the
// last "❯" line with a rule right above it, down to the next rule. found is
// false when there is no such closed box (one that scrolled has no "❯" line).
func claudeBox(screen string) (text string, found bool) {
	lines := cleanLines(screen)
	start := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if (t == "❯" || strings.HasPrefix(t, "❯ ")) && i > 0 && isRule(lines[i-1]) {
			start = i
		}
	}
	if start < 0 {
		return "", false
	}
	var box strings.Builder
	box.WriteString(strings.TrimPrefix(strings.TrimSpace(lines[start]), "❯"))
	for _, line := range lines[start+1:] {
		if isRule(line) {
			return noSpace(box.String()), true
		}
		box.WriteString(line)
	}
	return "", false
}

const pasteCheck = "@arbor-paste-check"

const pasteState = "#{pane_pid}:#{pane_current_command}:#{pane_dead}:#{cursor_x}:#{cursor_y}:#{history_size}:#{alternate_on}:#{bracket_paste_flag}:#{pane_key_mode}"

func (d *Desk) captureForPaste(ctx context.Context, pane string, styled bool, token string) (string, error) {
	return d.captureWith(ctx, pane, styled, false, token)
}

func (d *Desk) captureWith(ctx context.Context, pane string, styled, cursor bool, token string) (string, error) {
	if !paneIDPattern.MatchString(pane) {
		return "", errors.New("not a pane id Arbor can read: " + pane)
	}
	args := []string{"capture-pane", "-p"}
	if styled {
		args = append(args, "-e")
	}
	args = append(args, "-t", pane, "-S", "-"+strconv.Itoa(answerLines))
	if cursor {
		args = append(args, ";", "display-message", "-p", "-t", pane, openCodeCursorFormat())
	}
	args = append(args, markState(pane, token)...)
	out, err := d.tmux(ctx, d.Timeout, args...)
	if err != nil {
		return "", err
	}
	if cursor {
		body, mark, _ := strings.Cut(out, "\n"+openCodeCursorMark+" ")
		return tailBytes(body, MaxCaptureBytes) + "\n" + openCodeCursorMark + " " + mark, nil
	}
	return tailBytes(out, MaxCaptureBytes), nil
}

func markState(pane, token string) []string {
	return []string{";", "set-option", "-p", "-t", pane, "-F", pasteCheck, token + "|" + pasteState}
}

const pasteRefused = "arbor-paste-refused"

var errPasteRefused = errors.New("the pane changed before the paste; nothing was typed")

const enterRefused = "arbor-enter-refused"

var errEnterRefused = errors.New("the pane changed before Enter; Enter was not pressed")

var ErrPasteUnknown = errors.New("Arbor could not tell whether the agent was still running after the paste; the text may be in its box or on the shell's line in its pane")

type agentGuard struct {
	pane, token, name, also  string
	pid                      int
	load, look, front, still bool
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)

func replyToken() string {
	return fmt.Sprintf("arbor-reply-%d-%d", time.Now().UnixNano(), atomic.AddInt64(&replyCounter, 1))
}

func (g agentGuard) asSeen() string {
	return "#{==:#{" + pasteCheck + "}," + g.token + "|" + pasteState + "}"
}

func (g agentGuard) args(then, refused string, lines bool) []string {
	cond, alive := "#{==:#{pane_in_mode},0}", "kill -0 "+strconv.Itoa(g.pid)
	if g.front {
		alive = "set -- $(ps -o stat= -p " + strconv.Itoa(g.pid) + "); case \"$1\" in [TZ]*) false ;; *+*) ;; *) false ;; esac"
	}
	if !g.front || g.still {
		cond = "#{&&:" + g.asSeen() + "," + cond + "}"
	}
	if g.also != "" {
		cond = "#{&&:" + cond + "," + g.also + "}"
	}
	if safeName.MatchString(g.name) {
		cond = "#{&&:" + cond + ",#{==:#{pane_current_command}," + g.name + "}}"
	}
	if lines {
		cond = "#{&&:" + cond + ",#{!=:#{bracket_paste_flag},0}}"
	}
	if g.pid <= 1 {
		return []string{"if-shell", "-F", "-t", g.pane, cond, then, refused}
	}
	inner := "if-shell -F -t " + g.pane + " '" + cond + "' '" + then + "' '" + refused + "'"
	return []string{"if-shell", "-t", g.pane, alive, inner, refused}
}

func (d *Desk) press(ctx context.Context, g agentGuard, keys, refusal string) (refused bool, err error) {
	out, err := d.pressSaying(ctx, g, keys, refusal)
	return err == nil && strings.Contains(out, refusal), err
}

func (d *Desk) pressSaying(ctx context.Context, g agentGuard, keys, refusal string) (string, error) {
	return d.tmux(ctx, d.Timeout, g.args("send-keys -t "+g.pane+" "+keys, "display-message -p "+refusal, false)...)
}

// paste puts text into a paste buffer and pastes it into the pane in one
// tmux call, only when the guard passes (errPasteRefused otherwise). Text
// that fits in MaxSendBytes goes as an argument of set-buffer, longer text,
// and every text of a guard that loads (an Antigravity agent's), on
// load-buffer's standard input. A failed call deletes the buffer.
func (d *Desk) paste(ctx context.Context, g agentGuard, text string) error {
	buffer := g.token
	guarded := g.args("paste-buffer -p -d -b "+buffer+" -t "+g.pane, "delete-buffer -b "+buffer+" ; display-message -p "+pasteRefused, strings.Contains(text, "\n"))
	var out string
	var err error
	if len(text) < MaxSendBytes && !g.load {
		arg := text
		// tmux reads a trailing ";" as the end of a command, so it is sent as "\;".
		if strings.HasSuffix(arg, ";") {
			arg = strings.TrimSuffix(arg, ";") + `\;`
		}
		out, err = d.tmux(ctx, d.Timeout, append([]string{"set-buffer", "-b", buffer, "--", arg, ";"}, guarded...)...)
	} else {
		out, err = d.tmuxInputOut(ctx, d.Timeout, text, append([]string{"load-buffer", "-b", buffer, "-", ";"}, guarded...)...)
	}
	if err != nil {
		// Nothing may stay behind, also when ctx was cancelled during the
		// load: the cleanup gets a short context of its own.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		_, _ = d.tmux(cctx, cleanupTimeout, "delete-buffer", "-b", buffer)
		cancel()
		return err
	}
	if strings.Contains(out, pasteRefused) {
		return errPasteRefused
	}
	return nil
}

func (d *Desk) enter(ctx context.Context, g agentGuard) error {
	refused, err := d.press(ctx, g, "Enter", enterRefused)
	if refused {
		return errEnterRefused
	}
	return err
}

// cleanupTimeout is how long the delete-buffer after a failed paste may take.
const cleanupTimeout = 2 * time.Second

// tmuxInput is tmux (desk.go) with input on the command's standard input,
// for load-buffer's "-": the text is not an argument, so the length of a tmux
// command does not limit it. It is refused on a read-only desk, as every
// command that is not a read is.
func (d *Desk) tmuxInput(ctx context.Context, timeout time.Duration, input string, args ...string) error {
	_, err := d.tmuxInputOut(ctx, timeout, input, args...)
	return err
}

func (d *Desk) tmuxInputOut(ctx context.Context, timeout time.Duration, input string, args ...string) (string, error) {
	if !d.Available() {
		return "", ErrNotInstalled
	}
	if d.ReadOnly {
		return "", ErrReadOnly
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.TmuxBin, d.withSocket(append([]string{"-u"}, args...))...)
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), callError(ctx, args[0], &stderr, err)
	}
	return stdout.String(), nil
}

// pastedStandIn matches what Claude Code shows in its box in place of a long
// paste, with the white space taken out: "[Pasted text #3 +24 lines]" from 4
// lines on (the number is the lines after the first), "[Pasted text #11]"
// for one line of more than about 800 characters.
var pastedStandIn = regexp.MustCompile(`^\[Pastedtext#\d+(?:\+(\d+)lines?)?\]$`)

// messageShown reports whether Claude's input box shows exactly the message
// text, in one of the two shapes it uses when the box is not scrolled (seen
// on Claude Code 2.1.337): up to 3 lines (and up to about 800 characters) as
// typed, the lines after the first under the "❯" line; from 4 lines, or one
// line of more than about 800 characters, "[Pasted text #N +K lines]" alone in
// the box, where K must be the number of line breaks in text (and absent for
// one line). The box is the "❯" line with a rule right above it, down to the
// next rule; white space is left out of the comparison, since the box wraps
// lines anywhere. Nothing on the screen may ask or work. A box that scrolled
// (a narrow pane) is scrolledPaste.
func messageShown(screen, text string) bool {
	if ParsePrompt(screen).Kind != PromptNone {
		return false
	}
	lines := cleanLines(screen)
	tail := lines[max(0, len(lines)-pastedWindow(text)):]
	start := -1
	for i, line := range tail {
		t := strings.TrimSpace(line)
		if strings.Contains(t, workingMark) || strings.Contains(t, "Esc to cancel") || strings.Contains(t, "Enter to confirm") || strings.Contains(t, "Enter to select") {
			return false
		}
		if (t == "❯" || strings.HasPrefix(t, "❯ ")) && i > 0 && isRule(tail[i-1]) {
			start = i // the last one: the box is at the bottom
		}
	}
	if start < 0 {
		return false
	}
	var box strings.Builder
	box.WriteString(strings.TrimPrefix(strings.TrimSpace(tail[start]), "❯"))
	closed := false
	for _, line := range tail[start+1:] {
		if isRule(line) {
			closed = true
			break
		}
		box.WriteString(line)
	}
	if !closed {
		return false
	}
	got := noSpace(box.String())
	if got == noSpace(text) {
		return got != ""
	}
	m := pastedStandIn.FindStringSubmatch(got)
	if m == nil {
		return false
	}
	breaks := strings.Count(text, "\n")
	if breaks == 0 {
		return m[1] == ""
	}
	return m[1] == strconv.Itoa(breaks)
}

// noSpace is s with every white space character taken out.
func noSpace(s string) string { return strings.Join(strings.Fields(s), "") }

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
// command is typed as keys (send-keys -l), the way a person types it, so
// Claude opens its command menu over the box. The command and each Enter go
// through a guard inside tmux (agentGuard with front): tmux sends them only
// while the agent's process runs, is not stopped and is in front of the pane.
// The guard does not ask for a screen that stands still. A refused command is
// an error with nothing typed. Then the screen is read again, and Enter is pressed only if the
// input line shows exactly the command, no question with numbered options
// came up, the agent is not working and the menu's highlighted row is the
// command itself (with another row highlighted, Enter would pick that one).
// With the menu open, that Enter only completes the command (Claude Code
// 2.1 then shows the line as "/close  [mode]", the skill's argument hint, and
// the menu closes), so the screen is read again: while the input line
// still holds the command alone, with no menu and no work going on, a second
// Enter runs it; an agent at work or an empty box by then (the first Enter
// ran it) gets no more keys. Both looks are repeated for about 2 s
// (lookUntil), as the look after a paste is, while the screen shows neither;
// an agent that asks something is not waited for. Otherwise the error is
// ErrLeftInBox (also ErrScreenChanged) when no Enter was pressed,
// ErrCommandMenu for a menu that highlights something else, and
// ErrEnterPressed for everything that goes wrong from the first Enter on, a
// failed send of it too (tmux may have delivered it): the command may have
// run. A cancelled ctx stops it before each Enter. Every
// error once the command's keys were sent is also ErrPasteTried: it may have
// been typed.
func (d *Desk) SlashCommand(ctx context.Context, t Target, command string) error {
	if !slashCommands[command] {
		return errors.New(strconv.Quote(command) + " is not a command Arbor types")
	}
	pid, name, err := d.checkedAgent(ctx, t, programs.ByProgram(ProgramClaude))
	if err != nil {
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
	g := agentGuard{pane: t.PaneID, pid: pid, name: name, front: true}
	refused, err := d.press(ctx, g, "-l -- "+command, keyRefused+command)
	if refused {
		return d.whyRefused(ctx, t, programs.ByProgram(ProgramClaude))
	}
	if err == nil {
		err = d.runTyped(ctx, t, g, command)
	}
	if err != nil {
		return d.paneEndedOr(ctx, t.PaneID, pasteTried{err})
	}
	return nil
}

func (d *Desk) runTyped(ctx context.Context, t Target, g agentGuard, command string) error {
	box, err := d.commandLook(ctx, t.PaneID, command, func(b commandScreen) bool { return b.shown })
	switch {
	case err != nil:
		return err
	case !box.shown:
		return d.commandLeft(ctx, t, g, command, false, ErrScreenChanged)
	case !box.menuOK:
		return d.commandLeft(ctx, t, g, command, true, ErrCommandMenu)
	}
	if err := d.commandEnter(ctx, g); errors.Is(err, errEnterRefused) {
		return d.commandLeft(ctx, t, g, command, true, ErrScreenChanged)
	} else if err != nil || !box.menu {
		return err
	}
	ran := func(b commandScreen) bool { return b.working || b.empty }
	box, err = d.commandLook(ctx, t.PaneID, command, func(b commandScreen) bool { return ran(b) || b.shown && !b.menu })
	switch {
	case err != nil:
		return enterTried{err}
	case ran(box):
		return nil
	case !box.shown || box.menu:
		return d.afterEnter(ctx, t, g, command)
	}
	if err := d.commandEnter(ctx, g); errors.Is(err, errEnterRefused) {
		return d.afterEnter(ctx, t, g, command)
	} else if err != nil {
		return enterTried{err}
	}
	return nil
}

func (d *Desk) commandLeft(ctx context.Context, t Target, g agentGuard, command string, seen bool, why error) error {
	screen, _ := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	return d.notTaken(ctx, t, g, lastRow(screen), command, seen, why)
}

func lastRow(screen string) string {
	rows := strings.Split(strings.TrimRight(screen, " \n"), "\n")
	return rows[len(rows)-1]
}

func (d *Desk) afterEnter(ctx context.Context, t Target, g agentGuard, command string) error {
	err := d.commandLeft(ctx, t, g, command, true, ErrScreenChanged)
	if left := (leftInBox{}); errors.As(err, &left) {
		err = left.cause
	}
	return enterTried{err}
}

func (d *Desk) commandLook(ctx context.Context, pane, command string, done func(commandScreen) bool) (commandScreen, error) {
	var box commandScreen
	_, _, err := d.lookUntil(ctx, func() (string, error) { return d.CapturePaneStyled(ctx, pane, answerLines) },
		func(styled string) bool {
			box = commandBox(plainOf(styled), command)
			if typed, found := ClaudeInputText(styled); found && typed == "" && !box.working && !box.asks {
				box.empty, box.shown = true, false
			}
			return done(box)
		},
		func(string) bool { return !box.working && !box.asks })
	return box, err
}

func (d *Desk) commandEnter(ctx context.Context, g agentGuard) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	refused, err := d.press(ctx, g, "Enter", keyRefused+"Enter")
	switch {
	case err != nil:
		return enterTried{err}
	case refused:
		return errEnterRefused
	}
	return nil
}

// commandScreen is what commandBox read of Claude's input box.
type commandScreen struct {
	shown   bool // the input line holds exactly the command (and maybe its argument hint), nothing asks, nothing works
	empty   bool // the input line is empty
	working bool // the agent works
	asks    bool // a question is on screen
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
	case PromptRefused, PromptClaudePermission, PromptCodexApproval, PromptClaudeStartup, PromptClaudeTrust, PromptClaudeChoice:
		out.asks = true
		return out
	case PromptNone, PromptGrokApproval:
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
	pid, name, err := d.checkedAgent(ctx, t, programs.ByProgram(ProgramClaude))
	if err != nil {
		return "", err
	}
	g := agentGuard{pane: t.PaneID, pid: pid, name: name, front: true}
	screen, err := d.CapturePaneByID(ctx, t.PaneID, answerLines)
	if err != nil {
		return "", err
	}
	got := ParsePrompt(screen)
	if got.Kind != PromptClaudeStartup || got.Block != want.Block {
		return "", ErrScreenChanged
	}
	return label, d.moveThenEnter(ctx, t, g, n-startupCursor(cleanLines(screen)), func(after string) bool {
		p := ParsePrompt(after)
		return p.Kind == PromptClaudeStartup && p.Block == want.Block && startupCursor(cleanLines(after)) == n
	})
}

// answerTrust chooses option n of the trust question (1 trust, 2 exit). As
// for the Code Mode question, the cursor is moved with Up or Down and Enter
// is pressed only after a second look shows the cursor on the chosen line and
// the question otherwise the same (the block: the dialog itself, nothing
// above it). Otherwise nothing more is typed.
func (d *Desk) answerTrust(ctx context.Context, t Target, want Prompt, n int, label string) (string, error) {
	pid, name, err := d.checkedAgent(ctx, t, programs.ByProgram(ProgramClaude))
	if err != nil {
		return "", err
	}
	g := agentGuard{pane: t.PaneID, pid: pid, name: name, front: true}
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
	return label, d.moveThenEnter(ctx, t, g, at[n]-at[cur], func(after string) bool {
		_, now, _, ok := trustScreen(cleanLines(after))
		p := ParsePrompt(after)
		return ok && p.Kind == PromptClaudeTrust && p.Block == want.Block && now == n
	})
}
