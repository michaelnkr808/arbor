package tmuxdesk

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	quitShowWait  = 3 * time.Second
	quitEndWait   = 6 * time.Second
	quitRetryWait = 2 * time.Second
)

type QuitTry struct {
	Entered bool
	Quit    bool
	Why     string
}

func (d *Desk) QuitStarted(ctx context.Context, name, pane string, pid int, q programs.Quit) (StopOutcome, QuitTry, error) {
	try := d.tryQuit(ctx, name, pane, pid, q)
	out, err := d.StopStarted(ctx, name, pane, pid)
	return out, try, err
}

type quitAim struct {
	name  string
	pane  string
	pid   int
	found FoundAgent
	kind  programs.Kind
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
		var done bool
		if try, done = d.quitOnce(ctx, aim, q); done {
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
		return QuitTry{Why: "Arbor did not type " + q.Typed + ": " + why}, true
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
	why, ok := d.quitCheck(ctx, pane, q)
	if !ok {
		return notTyped("it could not read its screen")
	}
	if why != "" {
		return notTyped(why)
	}
	switch refused, err := d.press(ctx, g, "-l -- "+q.Typed, keyRefused+q.Typed); {
	case err != nil:
		return notTyped("tmux did not take the keys")
	case refused:
		return notTyped(d.whyQuitRefused(ctx, aim, g))
	}
	if d.waitPicked(ctx, pane, q) {
		switch refused, err := d.press(ctx, g, "Enter", keyRefused+"Enter"); {
		case err != nil:
			return QuitTry{Why: "Arbor typed " + q.Typed + " but tmux did not take its Enter"}, true
		case refused:
			return QuitTry{Why: "Arbor typed " + q.Typed + " but pressed no Enter: " + d.whyQuitRefused(ctx, aim, g)}, true
		}
		return QuitTry{Entered: true, Quit: d.waitQuit(ctx, aim)}, true
	}
	back := strings.TrimSpace(strings.Repeat("BSpace ", len([]rune(q.Typed))))
	switch refused, err := d.press(ctx, g, back, keyRefused+"BSpace"); {
	case err != nil:
		return QuitTry{Why: "Arbor typed " + q.Typed + " and could not take it back: tmux did not take the keys"}, true
	case refused:
		return QuitTry{Why: "Arbor typed " + q.Typed + " and could not take it back: " + d.whyQuitRefused(ctx, aim, g)}, true
	}
	return QuitTry{Why: "Arbor took back the " + q.Typed + " it typed, as its list of commands did not have it picked"}, false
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
			return "its pane is in copy mode"
		}
		return ""
	}
	return "its pane is gone"
}

func (d *Desk) quitCheck(ctx context.Context, pane string, q programs.Quit) (string, bool) {
	if programs.ByID(q.ID).IsOpenCode() {
		look, ok := d.quitLook(ctx, pane)
		if !ok {
			return "", false
		}
		return openCodeQuitReady(look), true
	}
	screen, ok := d.quitScreen(ctx, pane)
	if !ok {
		return "", false
	}
	if programs.ByID(q.ID).IsMuse() {
		return museQuitReady(screen), true
	}
	return quitReady(screen, q), true
}

func (d *Desk) quitLook(ctx context.Context, pane string) (openCodeLook, bool) {
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-e", "-t", pane, ";", "display-message", "-p", "-t", pane, openCodeCursorFormat())
	if err != nil {
		return openCodeLook{}, false
	}
	return readOpenCodeLook(out), true
}

func (d *Desk) quitShowsPicked(ctx context.Context, pane string, q programs.Quit) bool {
	if q.PickedByColour && programs.ByID(q.ID).IsOpenCode() {
		look, ok := d.quitLook(ctx, pane)
		return ok && openCodeQuitPicked(look, q.Typed, q.Shows)
	}
	screen, ok := d.quitScreen(ctx, pane)
	if ok && programs.ByID(q.ID).IsMuse() {
		return museQuitPicked(screen, q.Typed, q.Shows)
	}
	return ok && quitPicked(screen, q)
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
		return "it is working"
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
	for _, line := range cleanLines(screen) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), q.Picked+q.Typed)
		if ok && strings.HasPrefix(rest, " ") && strings.HasPrefix(strings.TrimSpace(rest), q.Shows) {
			return true
		}
	}
	return false
}

const (
	quitNotInFront = "its program was not running in front in its pane at that moment"
	quitEnded      = "its program has already ended"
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
		return quitNotInFront
	case stopped:
		return "it" + stoppedWhy
	case !holds || g.name == "":
		return quitNotInFront
	}
	front, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", aim.pane, "#{pane_current_command}")
	if front = strings.TrimSpace(front); err != nil || front == g.name || !safeName.MatchString(front) {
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

func (d *Desk) quitScreen(ctx context.Context, pane string) (string, bool) {
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-t", pane)
	return out, err == nil
}

func (d *Desk) waitPicked(ctx context.Context, pane string, q programs.Quit) bool {
	wait := d.quitShow
	if wait == 0 {
		wait = quitShowWait
	}
	deadline := time.Now().Add(wait)
	for sleepCtx(ctx, d.quitEvery()) {
		if d.quitShowsPicked(ctx, pane, q) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
	return false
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
	return openCodeStopWords(openCodeQuitReady(look))
}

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
	}
	return OpenCodeUnreadWhy + " (" + why + ")"
}
