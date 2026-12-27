package app

import (
	"strings"
	"testing"
)

const closeOffDone = "Close of spec cancelled; nothing was restarted"

func TestCloseOffStopsACloseOnEveryPageThatOffersIt(t *testing.T) {
	for _, far := range []bool{true, false} {
		for _, p := range readPages {
			if p.holds == holdHelp {
				continue
			}
			name := p.name + ", asked for here"
			if far {
				name = p.name + ", asked for elsewhere"
			}
			t.Run(name, func(t *testing.T) {
				r := newCloseEnv(t)
				m := r.m
				if far {
					p.opened(t, m)
					_, typing := farClose(t, r, "spec")
					closeStep(m, typing)
					if !strings.Contains(m.notice, "(:close off cancels)") {
						t.Fatalf("the line on the page: %q", m.notice)
					}
				} else {
					r.ask(t, "spec")
					p.opened(t, m)
				}
				for _, other := range []string{"close", "close solo"} {
					closeStep(m, command(m, other))
					if m.closing.phase != closeWaiting || m.closing.shown() != "spec" {
						t.Fatalf(":%s: phase %v on %s, notice %q", other, m.closing.phase, m.closing.shown(), m.notice)
					}
					if p.holds != holdPipeline && !strings.Contains(m.notice, "which this page hides") {
						t.Errorf(":%s was let through: %q", other, m.notice)
					}
				}
				closeStep(m, command(m, "close off"))
				if m.closing.phase != closeNone || m.notice != closeOffDone || !m.holds(p.holds) {
					t.Errorf("phase %v, still open %v, notice %q", m.closing.phase, m.holds(p.holds), m.notice)
				}
			})
		}
	}
}

func TestCloseOffOnAPageStopsAProjectsClose(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	pageOf(ovHome, holdHome).opened(t, m)
	m.closeAll = &closeBatch{projectID: r.a.ID, project: "proj", items: []*closeItem{fakeItem(r.a.ID, "a", false, closeWaiting), fakeItem(r.a.ID, "d", false, closeNone)}}
	command(m, "close off")
	if m.closeAll == nil || !m.closeAll.stopped || m.one.overlay != ovHome {
		t.Errorf("batch %+v, page %q, notice %q", m.closeAll, m.one.overlay.name(), m.notice)
	}
}

func TestABareCloseOnThePipelineSaysWhatEscDoesToTheCloseThatRuns(t *testing.T) {
	for _, far := range []bool{true, false} {
		r := newCloseEnv(t)
		m := r.m
		want := "A close of spec is under way (Esc or :close off cancels it while it waits)"
		if far {
			want = "A close of spec is under way (:close off cancels it while it waits)"
			_, typing := farClose(t, r, "spec")
			closeStep(m, typing)
		} else {
			r.ask(t, "spec")
		}
		overPipeline("the pipeline", holdPipeline, func(m *Model) bool { return m.one.overlay == ovPipeline }).open(t, m)
		command(m, "close")
		if m.notice != want {
			t.Errorf("asked for elsewhere %v: notice %q, want %q", far, m.notice, want)
		}
		closeStep(m, pressCmd(m, "esc"))
		if cancelled := m.closing.phase == closeNone; cancelled == far {
			t.Errorf("asked for elsewhere %v: after Esc phase %v, notice %q", far, m.closing.phase, m.notice)
		}
	}
}

func TestTheKeyListOffersOnlyWhatStopsACloseFromThere(t *testing.T) {
	for _, over := range []oneOverlayKind{ovNone, ovHome} {
		r := newCloseEnv(t)
		m := r.m
		if over != ovNone {
			pageOf(over, holdHome).opened(t, m)
		}
		pressAll(m, "?")
		m.View()
		_, typing := farClose(t, r, "spec")
		closeStep(m, typing)
		want := "(once the key list is closed, :close off cancels)"
		if !m.helpOpen || !strings.Contains(m.notice, want) {
			t.Fatalf("over %q: key list %v, notice %q", over.name(), m.helpOpen, m.notice)
		}
		if line := m.closeLine(); !strings.HasSuffix(line, "once the key list is closed, :close off cancels") {
			t.Errorf("over %q: the waiting line %q", over.name(), line)
		}
		closeStep(m, pressCmd(m, "esc"))
		if m.helpOpen || m.closing.phase != closeWaiting {
			t.Fatalf("over %q: key list %v, phase %v", over.name(), m.helpOpen, m.closing.phase)
		}
		closeStep(m, command(m, "close off"))
		if m.closing.phase != closeNone || m.notice != closeOffDone {
			t.Errorf("over %q: phase %v, notice %q", over.name(), m.closing.phase, m.notice)
		}
	}
}

func TestEscInTheInboxCancelsACloseAskedForElsewhere(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	pressAll(m, "tab")
	m.View()
	if !m.inboxShowing() {
		t.Fatalf("no inbox: %v, notice %q", holdersOf(m), m.notice)
	}
	_, typing := farClose(t, r, "spec")
	closeStep(m, typing)
	if !strings.Contains(m.notice, "(Esc or :close off cancels)") {
		t.Errorf("notice %q", m.notice)
	}
	closeStep(m, pressCmd(m, "esc"))
	if m.closing.phase != closeNone || m.notice != closeOffDone {
		t.Errorf("phase %v, notice %q", m.closing.phase, m.notice)
	}
}
