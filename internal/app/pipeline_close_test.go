package app

import (
	"strings"
	"testing"
)

func pipeCloseScene(t *testing.T, name string) *closeEnv {
	t.Helper()
	r := newCloseEnv(t)
	m := r.m
	feed(m, command(m, "pipeline"))
	m.View()
	if m.one.overlay != ovPipeline {
		t.Fatalf(":pipeline did not open the page (notice %q)", m.notice)
	}
	diaChoose(t, m, name)
	command(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf(":close on the Pipeline did not ask: %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting || m.one.overlay != ovPipeline || !strings.Contains(m.notice, "Esc or :close off cancels") {
		t.Fatalf("after y: phase %v overlay %q notice %q", m.closing.phase, m.one.overlay.name(), m.notice)
	}
	return r
}

func pipeReadNow(m *Model) {
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	m.View()
}

func TestPipelineEscCancelsACloseAndThePageStays(t *testing.T) {
	r := pipeCloseScene(t, "solo")
	m := r.m
	sel := m.pipe.box
	closeStep(m, pressCmd(m, "esc"))
	if m.closing.phase != closeNone || m.notice != "Close of solo cancelled; nothing was restarted" {
		t.Errorf("Esc did not cancel the close: phase %v notice %q", m.closing.phase, m.notice)
	}
	if m.one.overlay != ovPipeline || !m.pageOpen() || m.pipe.box != sel {
		t.Errorf("Esc left the page: overlay %q page %v box %q", m.one.overlay.name(), m.pageOpen(), m.pipe.box)
	}
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if r.stops != 0 || len(r.starts) != 0 {
		t.Errorf("the cancelled close went on: stops %d starts %v", r.stops, r.starts)
	}
	press(m, "esc")
	if m.one.overlay == ovPipeline {
		t.Error("Esc with no close under way did not leave the page")
	}
}

func TestPipelineKeepsTheAgentThroughItsClose(t *testing.T) {
	r := pipeCloseScene(t, "solo")
	m := r.m
	r.set(t, "solo", "working")
	pipeReadNow(m)
	r.finish(t, "solo")
	if len(r.starts) != 1 {
		t.Fatalf("the close did not start solo again: %v (%q)", r.starts, m.notice)
	}
	check := func(when string) {
		t.Helper()
		if m.pipe.left != "" || strings.Contains(m.notice, "not on the diagram") || strings.Contains(m.notice, "keys go to") {
			t.Errorf("%s: the page says solo left: left %q notice %q", when, m.pipe.left, m.notice)
		}
		if aim, ok := m.pipelineAim(); ok && aim.name != "solo" {
			t.Errorf("%s: the keys go to %q", when, aim.name)
		}
	}
	r.list(map[string]string{"solo": "gone"})
	r.poll(t)
	r.afterPoll()
	pipeReadNow(m)
	check("while it starts")
	r.list(nil, "solo")
	r.poll(t)
	r.afterPoll()
	pipeReadNow(m)
	check("once it is back")
	if aim, ok := m.pipelineAim(); !ok || aim.name != "solo" || aim.key != "claude:"+closeNewID || m.pipe.box != aim.key {
		t.Fatalf("once solo is back the page is on %q (keys to %q, %v)", m.pipe.box, aim.key, ok)
	}
	feed(m, pressCmd(m, "r"))
	if row, ok := m.agents.CursorRow(); !ok || row.Key != "claude:"+closeNewID || m.one.overlay != ovPipeline || strings.Contains(m.notice, "pick an agent") {
		t.Errorf("r after the close went to %q (overlay %q, notice %q)", row.Key, m.one.overlay.name(), m.notice)
	}
}

func TestPipelineAgentThatEndsWithoutACloseLeaves(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	feed(m, command(m, "pipeline"))
	m.View()
	diaChoose(t, m, "solo")
	press(m, ".")
	if m.pipe.listOn != m.pipe.box {
		t.Fatalf("the list does not follow the chosen agent: list %q box %q", m.pipe.listOn, m.pipe.box)
	}
	r.list(map[string]string{"solo": "gone"})
	r.poll(t)
	r.afterPoll()
	for i := 0; i < 3; i++ {
		pipeReadNow(m)
		if strings.Contains(m.notice, "starting again") || m.pipe.away || m.pipe.left != "solo" {
			t.Fatalf("read %d: an agent that ended with no close: left %q notice %q", i, m.pipe.left, m.notice)
		}
		if i == 0 && !strings.Contains(m.notice, "solo is not on the diagram any more: pick an agent with j, k or Tab") {
			t.Errorf("the first read after solo ended says %q", m.notice)
		}
	}
	m.notice = ""
	press(m, "r")
	if m.notice != "solo left; pick an agent with j, k or Tab first" {
		t.Errorf("r after solo ended: notice %q", m.notice)
	}
}

func TestPipelineStaysOnScreenThroughACloseAfterAnAction(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	feed(m, command(m, "pipeline"))
	m.View()
	diaChoose(t, m, "solo")
	feed(m, pressCmd(m, "r"))
	if !m.pipe.over {
		t.Fatalf("r did not hand the key to the list (notice %q)", m.notice)
	}
	command(m, "close")
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v notice %q", m.closing.phase, m.notice)
	}
	if !m.pageOpen() || !m.oneOverlayOpen() || m.one.overlay != ovPipeline {
		t.Fatalf("while the close waits the list shows: page %v overlay %q", m.pageOpen(), m.one.overlay.name())
	}
	press(m, "d")
	if !m.pipe.doneOpen || strings.Contains(m.notice, "did nothing") {
		t.Errorf("d while the close waits: done %v notice %q", m.pipe.doneOpen, m.notice)
	}
}

func TestPipelineEscStopsAProjectCloseAndThePageStays(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	feed(m, command(m, "pipeline"))
	m.View()
	p := r.a.ID
	m.closeAll = &closeBatch{projectID: p, project: "proj", items: []*closeItem{fakeItem(p, "a", false, closeWaiting), fakeItem(p, "d", false, closeNone)}}
	m.closeAllStep()
	m.View()
	closeStep(m, pressCmd(m, "esc"))
	if m.closeAll == nil || !m.closeAll.stopped {
		t.Errorf("Esc did not stop the project's close: notice %q", m.notice)
	}
	if m.one.overlay != ovPipeline || !m.pageOpen() {
		t.Errorf("Esc left the page: overlay %q", m.one.overlay.name())
	}
}
