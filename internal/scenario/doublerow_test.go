package scenario

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestRestartResumeAndRestoreShowTheAgentOnceWhileItStartsAgain(t *testing.T) {
	d, pane := open(t)
	arb := startNamed(d, pane, "arb-97")
	reply(d, pane, arb, "first message for "+arb)
	sage := startNamed(d, pane, "sage")
	reply(d, pane, sage, "first message for "+sage)
	old, _, _ := agentIn(d, arb)

	var mu sync.Mutex
	var twice []string
	watched := pane
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			mu.Lock()
			p := watched
			mu.Unlock()
			if p != "" {
				out, err := d.TmuxErr("capture-pane", "-p", "-t", p)
				if err == nil {
					if rows := rowsOf(out, arb); len(rows) > 1 {
						mu.Lock()
						if len(twice) < 5 {
							twice = append(twice, time.Now().Format("15:04:05.000")+" "+strings.Join(rows, " | ")+" / bottom: "+bottomLine(out))
						}
						mu.Unlock()
					}
				}
			}
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	pollsPass := func() {
		time.Sleep(2 * keys.DefaultPollSeconds * time.Second)
	}

	selectRow(d, pane, arb)
	commandUntil(d, pane, "restart "+arb, "y/n")
	confirm(d, pane, "y/n")
	d.WaitText(pane, "Restarted 1 agent")
	back := waitSameConversation(d, arb, old)
	waitRow(d, pane, arb, "idle")
	d.Wait("the process the restart replaced to end", Timeout, func() bool {
		for _, a := range d.Agents() {
			if a.PID == old.PID {
				return false
			}
		}
		return true
	})
	pollsPass()

	selectRow(d, pane, arb)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+arb+"?")
	d.Wait(arb+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, arb); return !ok })
	waitRow(d, pane, arb, "paused")
	selectRow(d, pane, arb)
	d.Keys(pane, "w")
	resumed := waitSameConversation(d, arb, back)
	d.WaitText(pane, "Resumed "+arb)
	waitRow(d, pane, arb, "idle")
	pollsPass()

	mu.Lock()
	watched = ""
	mu.Unlock()
	reboot(d)
	pane = d.StartArbor("main")
	mu.Lock()
	watched = pane
	mu.Unlock()
	toList(d, pane)
	waitRow(d, pane, arb, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitSameConversation(d, arb, resumed)
	waitRow(d, pane, arb, "idle")
	pollsPass()

	close(stop)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(twice) > 0 {
		t.Errorf("the list showed %s twice:\n%s", arb, strings.Join(twice, "\n"))
	}
}
