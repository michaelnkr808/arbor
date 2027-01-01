package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	quitShowWait  = 3 * time.Second
	quitEndWait   = 6 * time.Second
	quitRetryWait = 2 * time.Second
)

type QuitTry struct {
	Entered   bool
	Quit      bool
	Why       string
	notAtRest bool
	undone    string
	untyped   bool
	around    bool
}

type quitAtRestKey struct{}

func WithQuitOnlyAtRest(ctx context.Context) context.Context {
	return context.WithValue(ctx, quitAtRestKey{}, true)
}

func quitOnlyAtRest(ctx context.Context) bool {
	only, _ := ctx.Value(quitAtRestKey{}).(bool)
	return only
}

type quitKeepsTextKey struct{}

func WithQuitKeepingText(ctx context.Context) context.Context {
	return context.WithValue(ctx, quitKeepsTextKey{}, true)
}

func quitKeepsText(ctx context.Context) bool {
	keeps, _ := ctx.Value(quitKeepsTextKey{}).(bool)
	return keeps || quitOnlyAtRest(ctx)
}

func (d *Desk) QuitStarted(ctx context.Context, name, pane string, pid int, q programs.Quit) (StopOutcome, QuitTry, error) {
	aim := quitAim{name: name, pane: pane, pid: pid}
	try := d.tryQuitAt(ctx, aim, q)
	if quitOnlyAtRest(ctx) && !try.Entered {
		if try.undone != "" {
			if why := d.takenBackInto(ctx, aim, q); why != "" {
				try.Why, try.notAtRest = try.undone+": "+why, true
				if typed, _ := d.quitTyped(ctx, pane, q); strings.Contains(typed, q.Typed) {
					try.Why = boxNow(q, typed) + clearQuit(q, typed)
				}
			}
		}
		if try.notAtRest {
			return 0, try, errors.New(try.Why)
		}
	}
	if try.around && quitKeepsText(ctx) {
		return 0, try, errors.New(try.Why)
	}
	out, err := d.StopStarted(ctx, name, pane, pid)
	return out, try, err
}

func (d *Desk) takenBackInto(ctx context.Context, aim quitAim, q programs.Quit) string {
	for deadline := time.Now().Add(d.quitShowFor()); ; {
		why := d.quitPane(ctx, aim.name, aim.pane, aim.pid)
		if why != "" && why != quitInMode {
			return ""
		}
		if why == "" {
			var ok bool
			if why, ok = d.quitCheck(ctx, aim.pane, q); !ok {
				why = quitUnread
			}
		}
		if why == "" || time.Now().After(deadline) || !sleepCtx(ctx, d.quitEvery()) {
			return why
		}
	}
}

type quitAim struct {
	name  string
	pane  string
	pid   int
	found FoundAgent
	kind  programs.Kind
}

func clearQuit(q programs.Quit, typed string) string {
	if !strings.Contains(typed, q.Typed) {
		return ""
	}
	return "; clear the " + q.Typed + " in its box"
}

func boxNow(q programs.Quit, typed string) string {
	switch {
	case typed == q.Typed:
		return "Arbor typed " + q.Typed + ", and it is still in its box"
	case strings.Contains(typed, q.Typed):
		return "Arbor typed " + q.Typed + ", but its box holds other text too"
	}
	return "Arbor typed " + q.Typed + ", but its box holds something else now"
}

func (d *Desk) tryQuit(ctx context.Context, name, pane string, pid int, q programs.Quit) QuitTry {
	return d.tryQuitAt(ctx, quitAim{name: name, pane: pane, pid: pid}, q)
}

func (d *Desk) tryQuitAt(ctx context.Context, aim quitAim, q programs.Quit) QuitTry {
	name, pane, pid := aim.name, aim.pane, aim.pid
	notTyped := func(why string) QuitTry { return QuitTry{Why: "Arbor did not type " + q.Typed + ": " + why} }
	switch {
	case q.Typed == "":
		return QuitTry{}
	case q.NotYet != "":
		return notTyped(q.NotYet)
	case !q.Set():
		return notTyped("it can't tell when it is safe to type into it")
	case !ValidName(name) || !paneIDRe.MatchString(pane) || pid <= 0:
		return notTyped("it has no record of its pane")
	}
	tries := 1
	if programs.ByID(q.ID).IsMuse() {
		tries = 2
	}
	var try QuitTry
	for n := range tries {
		if n > 0 && !sleepCtx(ctx, d.quitRetryWait()) {
			break
		}
		next, done := d.quitOnce(ctx, aim, q)
		if n > 0 && next.untyped {
			return try
		}
		if try = next; done {
			return try
		}
	}
	return try
}

func (d *Desk) quitRetryWait() time.Duration {
	if d.quitRetry > 0 {
		return d.quitRetry
	}
	return quitRetryWait
}

func (d *Desk) quitOnce(ctx context.Context, aim quitAim, q programs.Quit) (QuitTry, bool) {
	name, pane, pid := aim.name, aim.pane, aim.pid
	notTyped := func(why string) (QuitTry, bool) {
		return QuitTry{Why: "Arbor did not type " + q.Typed + ": " + why, notAtRest: why == quitInMode, untyped: true}, true
	}
	notAtRest := func(why string) (QuitTry, bool) {
		try, done := notTyped(why)
		try.notAtRest = true
		return try, done
	}
	if why := d.quitPane(ctx, name, pane, pid); why != "" {
		return notTyped(why)
	}
	if aim.found.PID > 0 {
		if now, why, err := d.FindAgent(ctx, name, pane, aim.kind); err != nil || why != "" || now != aim.found {
			return notTyped("it can't confirm its program is what runs in its pane")
		}
	}
	g := d.quitGuard(ctx, aim, q)
	why, ok := d.quitPastCard(ctx, aim, g, q)
	if !ok {
		if why := d.quitPane(ctx, name, pane, pid); why != "" {
			return notTyped(why)
		}
		return notAtRest(quitUnread)
	}
	if why != "" {
		return notAtRest(why)
	}
	switch why, err := d.pressQuit(ctx, aim, g, "-l -- "+q.Typed, q.Typed, ""); {
	case err != nil:
		return notTyped("tmux did not take the keys")
	case why != "":
		return notTyped(why)
	}
	keeps := quitKeepsText(ctx)
	around := func(typed string) (QuitTry, bool) {
		try := QuitTry{Why: boxNow(q, typed), notAtRest: true, around: true}
		if keeps {
			try.Why += clearQuit(q, typed)
		}
		return try, true
	}
	left := func(said, why string) (QuitTry, bool) {
		typed, _ := d.quitTyped(ctx, pane, q)
		if keeps && typed != "" && typed != q.Typed && why != quitInMode && why != quitEnded {
			return around(typed)
		}
		try := QuitTry{Why: said + ": " + why, notAtRest: why == quitInMode || why == quitTwice, around: why == quitTwice}
		if try.notAtRest && (quitOnlyAtRest(ctx) || keeps && try.around) {
			try.Why += clearQuit(q, typed)
		}
		return try, true
	}
	pressed, why, err := d.pressSeen(ctx, aim, g, q, "Enter", "Enter", func(r quitReader, s quitSeen) (quitRow, bool) {
		row, _ := findQuitRow(r, s, q)
		return row, quitShowsPicked(r, s, q)
	})
	switch {
	case err != nil:
		return QuitTry{Why: "Arbor typed " + q.Typed + " but tmux did not take its Enter"}, true
	case pressed:
		return QuitTry{Entered: true, Quit: d.waitQuit(ctx, aim)}, true
	case why != "":
		return left("Arbor typed "+q.Typed+" but pressed no Enter", why)
	}
	typed, read := d.quitTyped(ctx, pane, q)
	switch {
	case !read || strings.HasSuffix(typed, q.Typed):
	case typed == "" && keeps:
		never := "Arbor typed " + q.Typed + ", but it never showed in its box"
		return QuitTry{Why: never, undone: never}, false
	case typed != "" && (keeps || !strings.HasPrefix(q.Typed, typed)):
		return around(typed)
	}
	back := strings.TrimSpace(strings.Repeat("BSpace ", len([]rune(q.Typed))))
	if keeps {
		pressed, why, err = d.pressSeen(ctx, aim, g, q, back, "BSpace", func(r quitReader, s quitSeen) (quitRow, bool) { return findQuitRow(r, s, q) })
	} else {
		why, err = d.pressQuit(ctx, aim, g, back, "BSpace", "")
		pressed = err == nil && why == ""
	}
	took := "Arbor took back the " + q.Typed + " it typed"
	switch {
	case err != nil:
		return QuitTry{Why: "Arbor typed " + q.Typed + " and could not take it back: tmux did not take the keys"}, true
	case pressed:
		return QuitTry{Why: took + ", as its list of commands did not have it picked", undone: took}, false
	case why == "":
		why = d.quitPane(ctx, name, pane, pid)
	}
	if why != "" {
		return left("Arbor typed "+q.Typed+" and could not take it back", why)
	}
	if typed, read = d.quitTyped(ctx, pane, q); read {
		return around(typed)
	}
	return QuitTry{Why: "Arbor typed " + q.Typed + " and can't read its box now; " + q.Typed + " may still be in it", notAtRest: true}, true
}

func (d *Desk) pressSeen(ctx context.Context, aim quitAim, g agentGuard, q programs.Quit, keys, what string, fits func(quitReader, quitSeen) (row quitRow, ok bool)) (pressed bool, why string, err error) {
	r := quitReaderOf(q)
	deadline := time.Now().Add(d.quitShowFor())
	for sleepCtx(ctx, d.quitEvery()) {
		g.token = replyToken()
		seen, ok := d.quitSee(ctx, aim.pane, r, markState(aim.pane, g.token)...)
		late := time.Now().After(deadline)
		if ok {
			row, fit := fits(r, seen)
			if fit && late && row.same == "" {
				if row.twice {
					return false, quitTwice, nil
				}
				break
			}
			if fit {
				g.still = !late
				why, err = d.pressQuit(ctx, aim, g, keys, what, row.same)
				if err != nil || why != quitMoved {
					return err == nil && why == "", why, err
				}
			}
		}
		if late {
			break
		}
	}
	return false, "", nil
}

func (d *Desk) pressQuit(ctx context.Context, aim quitAim, g agentGuard, keys, what, row string) (why string, err error) {
	same := "1"
	if g.still {
		same = g.asSeen()
	}
	if row != "" {
		g.also = "#{&&:" + g.also + "," + row + "}"
		same = "#{&&:" + same + "," + row + "}"
	}
	refusal := keyRefused + what
	out, err := d.pressSaying(ctx, g, keys, "-t "+aim.pane+` "`+refusal+`#{pane_in_mode}:`+strings.ReplaceAll(same, "$", `\$`)+`"`)
	_, said, refused := strings.Cut(out, refusal)
	if err != nil || !refused {
		return "", err
	}
	if why = d.whyQuitRefused(ctx, aim, g); why != "" {
		return why, nil
	}
	switch mode, seen, _ := strings.Cut(strings.TrimSpace(said), ":"); {
	case mode != "0":
		return quitInMode, nil
	case seen == "0":
		return quitMoved, nil
	}
	return quitNotInFront, nil
}

type quitRow struct {
	same  string
	twice bool
}

func findQuitRow(r quitReader, s quitSeen, q programs.Quit) (quitRow, bool) {
	if typed, read := r.typed(s); !read || !strings.HasSuffix(typed, q.Typed) {
		return quitRow{}, false
	}
	line, at, open, ok := r.last(s, q)
	if !ok {
		return quitRow{}, false
	}
	looks := regexp.MustCompile(rowPattern(line, open))
	for _, above := range s.rows()[:at] {
		if looks.MatchString(strings.TrimRight(above, " \t")) {
			return quitRow{twice: true}, true
		}
	}
	return quitRow{same: sameRow(line, at, open)}, true
}

func rowPattern(line string, open bool) string {
	var b strings.Builder
	b.WriteByte('^')
	for _, c := range line {
		if c != ' ' && c != '/' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			c = '.'
		}
		b.WriteRune(c)
	}
	if !open {
		b.WriteByte('$')
	}
	return b.String()
}

func sameRow(line string, at int, open bool) string {
	return fmt.Sprintf("#{==:#{C/r:%s},%d}", rowPattern(line, open), at+1)
}

func (s quitSeen) rows() []string {
	if s.look.rows != nil {
		return s.look.rows
	}
	return strings.Split(s.screen, "\n")
}

func lastQuitRow(boxEnd func(lines []string) int) func(quitSeen, programs.Quit) (string, int, bool, bool) {
	return func(s quitSeen, q programs.Quit) (line string, at int, open, ok bool) {
		left := boxEnd(cleanLines(s.screen))
		for i, row := range s.rows() {
			if len(cleanLines(row)) == 0 {
				continue
			}
			if left == 0 {
				line = strings.TrimRight(row, " ")
				return line, i, false, strings.HasSuffix(strings.TrimRight(line, quitRowEnd), q.Typed)
			}
			left--
		}
		return "", 0, false, false
	}
}

func (d *Desk) quitPane(ctx context.Context, name, pane string, pid int) string {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t#{pane_pid}\t#{pane_dead}\t#{pane_in_mode}")
	if err != nil {
		return "tmux did not list its pane"
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 || f[1] != pane {
			continue
		}
		switch {
		case f[3] != "0":
			return quitEnded
		case f[0] != name:
			return "its pane is shown outside its own session"
		case f[2] != strconv.Itoa(pid):
			return "it can't confirm its program is what runs in its pane"
		case f[4] != "0":
			return quitInMode
		}
		return ""
	}
	return "its pane is gone"
}

type quitSeen struct {
	screen string
	look   openCodeLook
}

type quitReader struct {
	styled bool
	ready  func(quitSeen) string
	picked func(quitSeen, programs.Quit) bool
	typed  func(quitSeen) (string, bool)
	last   func(quitSeen, programs.Quit) (line string, at int, open, ok bool)
	card   quitCard
}

type quitCard struct {
	why, inWay, key string
	row             func(quitSeen) (quitRow, bool)
}

func quitReaderOf(q programs.Quit) quitReader {
	ready := func(s quitSeen) string { return quitReady(s.screen, q) }
	picked := func(s quitSeen, q programs.Quit) bool { return quitPicked(s.screen, q) }
	switch k := programs.ByID(q.ID); {
	case k.IsOpenCode():
		return quitReader{
			styled: true,
			ready:  func(s quitSeen) string { return openCodeQuitReady(s.look) },
			picked: func(s quitSeen, q programs.Quit) bool {
				return q.PickedByColour && openCodeQuitPicked(s.look, q.Typed, q.Shows)
			},
			typed: func(s quitSeen) (string, bool) { return s.look.notHint() },
			last:  func(s quitSeen, q programs.Quit) (string, int, bool, bool) { return s.look.lastRow(q.Typed) },
		}
	case k.IsMuse():
		return quitReader{
			ready:  func(s quitSeen) string { return museQuitReady(s.screen) },
			picked: func(s quitSeen, q programs.Quit) bool { return museQuitPicked(s.screen, q.Typed, q.Shows) },
			typed:  func(s quitSeen) (string, bool) { return museTypedOverList(s.screen) },
			last:   lastQuitRow(museBoxEnd),
		}
	case k.IsGrok():
		return quitReader{ready: ready, picked: picked, typed: func(s quitSeen) (string, bool) { return GrokInputText(s.screen) }, last: lastQuitRow(grokBoxEnd),
			card: quitCard{why: GrokLimitWhy, inWay: grokLimitInWay, key: grokLimitKey, row: grokLimitRow}}
	case k.IsAntigravity():
		return quitReader{ready: ready, picked: picked, last: lastQuitRow(antigravityBoxEnd), typed: func(s quitSeen) (string, bool) {
			if typed, ok := antigravityCommand(cleanLines(s.screen)); ok {
				return typed, true
			}
			return AntigravityInputText(s.screen)
		}}
	}
	return quitReader{ready: ready, picked: picked, typed: func(quitSeen) (string, bool) { return "", false }}
}

func (d *Desk) quitSee(ctx context.Context, pane string, r quitReader, mark ...string) (quitSeen, bool) {
	if r.styled {
		look, ok := d.quitLook(ctx, pane, mark...)
		return quitSeen{look: look}, ok
	}
	screen, ok := d.quitScreen(ctx, pane, mark...)
	return quitSeen{screen: screen}, ok
}

func (d *Desk) quitCheck(ctx context.Context, pane string, q programs.Quit) (string, bool) {
	r := quitReaderOf(q)
	seen, ok := d.quitSee(ctx, pane, r)
	if !ok {
		return "", false
	}
	return r.ready(seen), true
}

func StopClears(k programs.Kind, notIdle string) bool {
	return notIdle != "" && notIdle == quitReaderOf(k.Quit()).card.why
}

func StopClearsWayOn(name string, toClose bool) string {
	restart := ":restart " + common.CleanLine(name, 30)
	if toClose {
		restart += " first"
	}
	return "if you changed your login or plan, " + restart + ", or wait until the limit resets"
}

func (d *Desk) quitPastCard(ctx context.Context, aim quitAim, g agentGuard, q programs.Quit) (string, bool) {
	card := quitReaderOf(q).card
	why, ok := d.quitCheck(ctx, aim.pane, q)
	if !ok || card.why == "" || why != card.why {
		return why, ok
	}
	pressed, why, err := d.pressSeen(ctx, aim, g, q, "-l -- "+card.key, card.key, func(_ quitReader, s quitSeen) (quitRow, bool) { return card.row(s) })
	switch {
	case err != nil:
		return "tmux did not take the keys", true
	case why != "":
		return why, true
	case !pressed:
		if why, ok = d.quitCheck(ctx, aim.pane, q); why == card.why {
			why = card.inWay
		}
		return why, ok
	}
	for deadline := time.Now().Add(d.quitShowFor()); ; {
		why, ok = d.quitCheck(ctx, aim.pane, q)
		if ok && (why == "" || why == HeldByDraft || why == HeldByQuestion || why == quitWorking) {
			return why, ok
		}
		if time.Now().After(deadline) || !sleepCtx(ctx, d.quitEvery()) {
			break
		}
	}
	if why == card.why {
		why = card.inWay
	}
	return why, ok
}

func (d *Desk) quitTyped(ctx context.Context, pane string, q programs.Quit) (string, bool) {
	r := quitReaderOf(q)
	seen, ok := d.quitSee(ctx, pane, r)
	if !ok {
		return "", false
	}
	typed, found := r.typed(seen)
	return noSpace(typed), found
}

func (d *Desk) quitLook(ctx context.Context, pane string, mark ...string) (openCodeLook, bool) {
	out, err := d.tmux(ctx, d.Timeout, append([]string{"capture-pane", "-p", "-e", "-t", pane, ";", "display-message", "-p", "-t", pane, openCodeCursorFormat()}, mark...)...)
	if err != nil {
		return openCodeLook{}, false
	}
	return readOpenCodeLook(out), true
}

func quitShowsPicked(r quitReader, s quitSeen, q programs.Quit) bool {
	typed, read := r.typed(s)
	return read && (typed == "" || typed == q.Typed) && r.picked(s, q)
}

func quitReady(screen string, q programs.Quit) string {
	if programs.ByID(q.ID).IsGrok() {
		return grokQuitReady(screen)
	}
	if !programs.ByID(q.ID).IsAntigravity() {
		return "it can't tell when it is safe to type into it"
	}
	switch r, _ := AntigravityReadiness(screen); r {
	case Ready:
	case NotReadyAsking:
		return "it is asking a question"
	case NotReadyWorking:
		return quitWorking
	default:
		return "its input box is not on screen"
	}
	if rows, _, _ := antigravityBox(cleanLines(screen)); antigravityTyped(rows) != "" {
		return "something is already typed in its input box"
	}
	return ""
}

func quitPicked(screen string, q programs.Quit) bool {
	if q.Picked == "" {
		return false
	}
	lines := cleanLines(screen)
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, q.Picked+"/") {
			rest, ok := strings.CutPrefix(line, q.Picked+q.Typed)
			return ok && strings.HasPrefix(rest, " ") && strings.HasPrefix(strings.TrimSpace(rest), q.Shows)
		}
	}
	return false
}

const (
	quitNotInFront = "its program was not running in front in its pane at that moment"
	quitEnded      = "its program has already ended"
	quitInMode     = "its pane is in copy mode"
	quitUnread     = "it could not read its screen"
	quitMoved      = "its screen changed at that moment"
	quitTwice      = "its screen keeps changing, and another line on it looks like its box"
	quitRowEnd     = " │"
	quitWorking    = "it is working"
)

func (d *Desk) whyQuitRefused(ctx context.Context, aim quitAim, g agentGuard) string {
	if why := d.quitPane(ctx, aim.name, aim.pane, aim.pid); why != "" {
		return why
	}
	if d.processGone(ctx, g.pid) {
		return quitEnded
	}
	holds, stopped, err := d.holdsTerminal(ctx, g.pid, aim.pane)
	switch {
	case err != nil:
		return ""
	case stopped:
		return "it" + stoppedWhy
	case !holds:
		return quitNotInFront
	case g.name == "":
		return ""
	}
	front, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", aim.pane, "#{pane_current_command}")
	if front = strings.TrimSpace(front); err != nil || front == g.name {
		return ""
	} else if !safeName.MatchString(front) {
		return quitNotInFront
	}
	return "tmux names " + front + ", not " + aim.kind.Name + ", as the program in front in its pane"
}

func (d *Desk) quitGuard(ctx context.Context, aim quitAim, q programs.Quit) agentGuard {
	g := agentGuard{pane: aim.pane, pid: aim.pid, front: true, also: fmt.Sprintf("#{&&:#{==:%s,%d},#{==:#{session_name},%s}}", livePIDFormat, aim.pid, aim.name)}
	if aim.found.Shell {
		g.pid, g.name = aim.found.PID, aim.kind.Process()
	} else if at := d.readerIn(ctx, aim.pane, programs.ByID(q.ID)); at.pid > 1 {
		g.pid = at.pid
	}
	return g
}

func (d *Desk) quitScreen(ctx context.Context, pane string, mark ...string) (string, bool) {
	out, err := d.tmux(ctx, d.Timeout, append([]string{"capture-pane", "-p", "-t", pane}, mark...)...)
	return out, err == nil
}

func (d *Desk) quitShowFor() time.Duration {
	if d.quitShow > 0 {
		return d.quitShow
	}
	return quitShowWait
}

func (d *Desk) quitEvery() time.Duration {
	if d.PollEvery > 0 {
		return d.PollEvery
	}
	return 100 * time.Millisecond
}

func (d *Desk) waitQuit(ctx context.Context, aim quitAim) bool {
	pane, pid := aim.pane, aim.pid
	wait := d.quitEnd
	if wait == 0 {
		wait = quitEndWait
	}
	deadline := time.Now().Add(wait)
	for sleepCtx(ctx, d.quitEvery()) {
		if aim.found.Shell {
			if d.processGone(ctx, aim.found.PID) {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			continue
		}
		out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t#{pane_pid}\t#{pane_dead}")
		if err != nil && noServer(err) {
			return true
		}
		if err == nil {
			found := false
			for _, line := range strings.Split(out, "\n") {
				f := strings.Split(line, "\t")
				if len(f) == 3 && f[0] == pane {
					found = true
					if f[2] == "1" || f[1] != strconv.Itoa(pid) {
						return true
					}
				}
			}
			if !found {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
	}
	return false
}

func (d *Desk) QuitBlocked(ctx context.Context, name, pane string, pid int, q programs.Quit) string {
	k := programs.ByID(q.ID)
	if k.IsGrok() {
		return d.grokQuitBlocked(ctx, name, pane, pid)
	}
	if !k.IsOpenCode() && !k.IsMuse() {
		return ""
	}
	if why := d.quitPane(ctx, name, pane, pid); why != "" {
		return why
	}
	if k.IsMuse() {
		screen, ok := d.quitScreen(ctx, pane)
		if !ok {
			return "Arbor could not read Muse Code's screen"
		}
		return museQuitReady(screen)
	}
	look, ok := d.quitLook(ctx, pane)
	if !ok {
		return OpenCodeUnreadWhy
	}
	return look.stopBlocked()
}

const OnlyDEnds = "(d still ends it)"

func openCodeStopWords(why string) string {
	switch why {
	case "":
		return ""
	case "it is asking a question":
		return OpenCodeAsksWhy
	case "it is working":
		return why
	case openCodeTyped:
		return OpenCodeDraftWhy
	case openCodeOver, openCodeNotAtTop:
		return OpenCodeDialogWhy
	case openCodeHalfKey, openCodeHint:
		return openCodeHintWords(why) + " " + OnlyDEnds
	}
	return OpenCodeUnreadWhy + " (" + why + ")"
}
