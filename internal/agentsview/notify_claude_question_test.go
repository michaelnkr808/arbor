package agentsview

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const claudeRule = "────────────────────────────────────────────────────────────"

func claudeAsk(rows ...string) string {
	return "⏺ Running · 3s\n" + claudeRule + "\n Bash command\n Run shell command\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n │ " + strings.Join(rows, "\n │ ") +
		"\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
}

func claudeTabs(tabs, asks string) string {
	return "⏺ Working…\n" + claudeRule + "\n" + tabs + "\n\n" + asks + "\n\n❯ 1. Red\n  2. Blue\n  3. Type something.\n" + claudeRule +
		"\n  4. Chat about this\n\nEnter to select · Tab/Arrow keys to navigate · Esc to cancel\n"
}

type claudeWait struct {
	*shownWait
	t *testing.T
}

func newClaudeWait(t *testing.T) *claudeWait {
	t.Helper()
	socket, own, run := arborWindow(t)
	return &claudeWait{shownWait: newShownWait(t, programs.ByID(programs.IDClaudeCode), socket, own, run), t: t}
}

func (c *claudeWait) see(screen string) int {
	c.t.Helper()
	c.draw(screen)
	return c.poll(claudecode.StateNeedsYou)
}

func (c *claudeWait) poll(state claudecode.State) int {
	c.t.Helper()
	before := c.m.agents.Sessions
	c.state(state, "")
	c.m.agents.Polling = false
	msg, ok := pollMsgOf(c.m.pollNow())
	if !ok {
		c.t.Fatal("no poll")
	}
	c.m.agents.Sessions = before
	c.m.handlePoll(msg)
	rings := len(c.m.notify.Pending)
	c.m.notify.Pending = nil
	return rings
}

func (c *claudeWait) rings(screens ...string) []int {
	c.t.Helper()
	c.poll(claudecode.StateWorking)
	var out []int
	for _, screen := range screens {
		out = append(out, c.see(screen))
	}
	return out
}

func TestAClaudeCodeAgentsNextQuestionAlertsOnce(t *testing.T) {
	c := newClaudeWait(t)
	first, second, third := claudeAsk("go test ./..."), claudeAsk("rm -r build"), claudeAsk("git push")
	wantRings(t, "next to each other", c.rings(first, second, second, second), 1, 0, 1, 0)
	wantRings(t, "each seen for a while", c.rings(first, first, second, second, second), 1, 0, 0, 1, 0)
	wantRings(t, "three in a row", c.rings(first, second, second, third, third, third), 1, 0, 1, 0, 1, 0)
	wantRings(t, "a permission, then a choice", c.rings(first, claudeTabs(" ☐ Color", "Which color?"), claudeTabs(" ☐ Color", "Which color?")), 1, 0, 1)
	wantRings(t, "two edits of one shape", c.rings(claudeAsk("cd web", "npm run build"), claudeAsk("cd web", "rm -r dist"), claudeAsk("cd web", "rm -r dist")), 1, 0, 1)
	wantRings(t, "a longer version first", c.rings(claudeAsk("cd web"), claudeAsk("cd web", "npm run build"), claudeAsk("cd web", "npm run build"), claudeAsk("cd web", "rm -r dist"), claudeAsk("cd web", "rm -r dist")), 1, 0, 0, 0, 1)
}

func TestOneClaudeCodeQuestionNeverAlertsTwice(t *testing.T) {
	c := newClaudeWait(t)
	first, second := claudeAsk("go test ./one ./two"), claudeAsk("rm -r build")
	wantRings(t, "its clock and its cursor move", c.rings(first, strings.Replace(first, "3s", "9s", 1), strings.Replace(strings.Replace(first, "❯ 1", "  1", 1), "  2. No", "❯ 2. No", 1), first), 1, 0, 0, 0)
	wantRings(t, "wrapped another way", c.rings(first, claudeAsk("go test ./one", "./two"), claudeAsk("go test ./one", "./two")), 1, 0, 0)
	wantRings(t, "one bad read", c.rings(first, claudeAsk("go test ./o"), first, first, claudeAsk("go test ./o"), first), 1, 0, 0, 0, 0, 0)
	wantRings(t, "one bad read, then another", c.rings(first, claudeAsk("go te"), claudeAsk("go test ./o"), first), 1, 0, 0, 0)
	cut := first[strings.Index(first, " │"):]
	wantRings(t, "its top cut off by a short pane", c.rings(first, cut, cut, first, first), 1, 0, 0, 0, 0)
	wantRings(t, "no question on the screen", c.rings(first, "nothing here", "nothing here", first, first), 1, 0, 0, 0, 0)
	wantRings(t, "the first one comes back", c.rings(first, second, second, first, first, second, second), 1, 0, 1, 0, 0, 0, 0)
	one, two := claudeTabs("←  ☐ Color  ☐ Fruit  ✔ Submit  →", "Which color?"), claudeTabs("←  ☒ Color  ☐ Fruit  ✔ Submit  →", "Which fruit?")
	wantRings(t, "the tabs of one dialog", c.rings(one, two, two, one, one), 1, 0, 0, 0, 0)
	wantRings(t, "the same question after work", append(c.rings(first, first), c.rings(first, first)...), 1, 0, 1, 0)
}

func TestTheCapturedClaudeCodeScreensAlertOncePerQuestion(t *testing.T) {
	c := newClaudeWait(t)
	screen := func(name string) string { return readAsk(t, "../tmuxdesk/testdata/claude-"+name+".txt") }
	wantRings(t, "one command while its clock runs", c.rings(screen("2.1.333-permission-timer-12s"), screen("2.1.333-permission-timer-17s"), screen("2.1.333-permission-timer-17s")), 1, 0, 0)
	wantRings(t, "a command, a question, a plugin", c.rings(screen("2.1.323-permission"), screen("2.1.337-named-question"), screen("2.1.337-named-question"), screen("plugin-choice-named"), screen("plugin-choice-named")), 1, 0, 1, 0, 1)
	wantRings(t, "two tabs, then their review", c.rings(screen("2.1.337-two-questions"), screen("2.1.337-review-answers"), screen("2.1.337-review-answers"), screen("2.1.337-two-questions"), screen("2.1.337-two-questions")), 1, 0, 0, 0, 0)
	ask, plan, list := screen("2.1.323-permission"), screen("2.1.337-plan-approval"), screen("2.1.337-multiselect")
	wantRings(t, "a command, a plan, a tick-box list", c.rings(ask, plan, plan, plan, list, list, list), 1, 0, 1, 0, 0, 1, 0)
	wantRings(t, "a command behind a tick-box list", c.rings(list, ask, ask, ask), 1, 0, 1, 0)
	wantRings(t, "a command behind a plan", c.rings(plan, ask, ask, ask), 1, 0, 1, 0)
	wantRings(t, "a tick-box list being ticked", c.rings(list, strings.Replace(list, "1. [ ]", "1. [✔]", 1), strings.Replace(list, "1. [ ]", "1. [✔]", 1)), 1, 0, 0)
}

func TestShowingOrResizingAWaitingClaudeCodeAgentDoesNotAlert(t *testing.T) {
	c := newClaudeWait(t)
	first, narrow, second := claudeAsk("go test ./one ./two"), strings.Replace(claudeAsk("go test ./on", "e ./two"), "Run shell command", "Run shell\n command", 1), claudeAsk("rm -r build")
	wantRings(t, "the question", c.rings(first, first), 1, 0)
	for range 2 {
		c.toggle("desk")
		wantRings(t, "shown beside Arbor", []int{c.see(first), c.see(narrow), c.see(narrow), c.see(narrow)}, 0, 0, 0, 0)
		c.toggle(c.k.ID)
		wantRings(t, "put away", []int{c.see(narrow), c.see(first), c.see(first), c.see(first)}, 0, 0, 0, 0)
	}
	c.toggle("desk")
	wantRings(t, "a new question while shown", []int{c.see(first), c.see(first), c.see(second), c.see(second), c.see(second)}, 0, 0, 0, 1, 0)
	c.reopen()
	wantRings(t, "Arbor opened again", []int{c.see(second), c.see(second), c.see(second)}, 0, 0, 0)
}

func (c *claudeWait) resize(cols int) {
	c.t.Helper()
	c.run("resize-window", "-t", "="+c.k.ID+":", "-x", strconv.Itoa(cols), "-y", "40")
}

func claudeAskAt(cols int, command string) string {
	var rows []string
	for text := []rune(command); len(text) > 0; {
		n := min(cols-4, len(text))
		rows, text = append(rows, string(text[:n])), text[n:]
	}
	return strings.Replace(claudeAsk(rows...), claudeRule, strings.Repeat("─", cols), 1)
}

func TestTheNextClaudeCodeQuestionAlertsAfterItsPaneIsPutAway(t *testing.T) {
	c := newClaudeWait(t)
	first, second, third := claudeAsk("go test ./..."), claudeAsk("rm -r build"), claudeAsk("git push")
	wantRings(t, "the question", c.rings(first, first), 1, 0)
	c.toggle("desk")
	wantRings(t, "answered in its pane", []int{c.see(first)}, 0)
	c.toggle(c.k.ID)
	wantRings(t, "another one once it is put away", []int{c.see(second), c.see(second), c.see(second)}, 0, 1, 0)
	c.toggle("desk")
	wantRings(t, "another one the moment it is shown", []int{c.see(third)}, 0)
	c.toggle(c.k.ID)
	wantRings(t, "and put away at once", []int{c.see(third), c.see(third), c.see(third)}, 0, 1, 0)
}

func claudeEdit(rows ...string) string {
	return claudeRule + "\n Edit file\n main.go\n╌╌╌╌╌╌╌╌╌╌╌╌\n " + strings.Join(rows, "\n ") + "\n╌╌╌╌╌╌╌╌╌╌╌╌\n Do you want to make this edit to main.go?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
}

func TestAClaudeCodeQuestionReadBeforeItsRedrawStaysSilent(t *testing.T) {
	c := newClaudeWait(t)
	command := "go test -race ./internal/one ./internal/two ./internal/three && git status"
	wide := strings.Replace(claudeAskAt(140, command), " Run shell command\n", "", 1)
	narrow := strings.Replace(claudeAskAt(60, command), " Run shell command\n", " the end of a tip\n", 1)
	first := claudeAsk("git status")
	for what, q := range map[string]struct{ narrow, wide string }{
		"a tip":   {narrow, wide},
		"an edit": {claudeEdit("12 - old words", "   - here", "12 + new words", "   + here"), claudeEdit("12 - old words here", "12 + new words here")},
	} {
		c.resize(60)
		wantRings(t, what, c.rings(q.narrow, q.narrow), 1, 0)
		c.resize(140)
		wantRings(t, what+", wider, one look before the redraw", []int{c.see(q.narrow), c.see(q.wide), c.see(q.wide), c.see(q.wide)}, 0, 0, 0, 0)
		c.resize(60)
		wantRings(t, what+", narrower, one look before the redraw", []int{c.see(q.wide), c.see(q.narrow), c.see(q.narrow), c.see(q.narrow)}, 0, 0, 0, 0)
		wantRings(t, what+", as the second question", c.rings(first, first, q.narrow), 1, 0, 0)
		c.resize(140)
		wantRings(t, what+", as the second question, before and after the redraw", []int{c.see(q.narrow), c.see(q.wide), c.see(q.wide), c.see(q.wide)}, 0, 0, 1, 0)
	}
	plus, minus := claudeAsk("chmod +x run.sh"), claudeAsk("chmod -x run.sh")
	wantRings(t, "a plus", c.rings(plus, plus), 1, 0)
	c.resize(100)
	wantRings(t, "a minus at another width", []int{c.see(minus), c.see(minus), c.see(minus)}, 0, 1, 0)
}

func TestOneClaudeCodeQuestionStaysSilentAtEveryWidth(t *testing.T) {
	c := newClaudeWait(t)
	long := "go test -race -count=1 ./internal/one ./internal/two --run 'TestThatHasAVeryLongName|AndAnother' && rm -rf build/one build/two && git commit -m done"
	wantRings(t, "the question", c.rings(claudeAskAt(140, long)), 1)
	for _, cols := range []int{100, 72, 61, 48, 80, 139, 53, 140} {
		c.resize(cols)
		screen := claudeAskAt(cols, long)
		wantRings(t, "at "+strconv.Itoa(cols)+" columns", []int{c.see(screen), c.see(screen), c.see(screen)}, 0, 0, 0)
	}
	next := claudeAskAt(140, strings.Replace(long, "build/two", "build/ten", 1))
	c.resize(120)
	wantRings(t, "one word of it changed", []int{c.see(next), c.see(next), c.see(next)}, 0, 1, 0)
	c.resize(140)
	wantRings(t, "an edit", c.rings(claudeEdit("12 - old words here", "12 + new words here")), 1)
	c.resize(60)
	narrow := claudeEdit("12 - old words", "   - here", "12 + new words", "   + here")
	wantRings(t, "the edit, wrapped", []int{c.see(narrow), c.see(narrow), c.see(narrow)}, 0, 0, 0)
	tip := strings.Replace(claudeAskAt(60, long), " Bash command\n", " Bash command\n the end of a tip\n", 1)
	c.resize(140)
	wantRings(t, "a long one again", c.rings(claudeAskAt(140, long)), 1)
	c.resize(60)
	wantRings(t, "a tip's last words above it", []int{c.see(tip), c.see(tip), c.see(tip)}, 0, 0, 0)
}

func TestAClaudeCodeQuestionInTheQuietStartIsToldOnceAfterIt(t *testing.T) {
	c := newClaudeWait(t)
	first, second := claudeAsk("go test ./..."), claudeAsk("rm -r build")
	now := time.Now()
	c.m.notify.StartedAt, c.m.notify.Now = now, func() time.Time { return now }
	wantRings(t, "the first ten seconds", c.rings(first, second, second), 0, 0, 0)
	now = now.Add(notifyQuiet)
	wantRings(t, "after them", []int{c.see(second), c.see(second), c.see(second)}, 0, 1, 0)
}

func TestAClaudeCodeAgentWithNoPaneAlertsOnlyForItsState(t *testing.T) {
	c := newClaudeWait(t)
	c.pid = 0
	wantRings(t, "no pane", c.rings(claudeAsk("go test ./..."), claudeAsk("rm -r build"), claudeAsk("rm -r build")), 1, 0, 0)
}
