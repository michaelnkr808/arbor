package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestACommandRunOverADeleteQuestionCancelsItFirst(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	send(r.m, keyMsg("d"))
	r.m.View()
	if !r.m.tv.StopPending() {
		t.Fatalf("d asked nothing: notice %q", r.m.notice)
	}
	colon(r.m, "restart spec")
	if r.m.tv.StopPending() {
		t.Fatalf("the delete question still waits under :restart's pane: notice %q", r.m.notice)
	}
	if !strings.Contains(r.m.notice, "Not deleted") || !r.m.tv.ConfirmOpen() {
		t.Fatalf("after :restart spec: notice %q, restart pane %v", r.m.notice, r.m.tv.ConfirmOpen())
	}
	send(r.m, keyMsg("y"))
	r.m.View()
	if r.m.tv.StopPending() || r.m.questionOpen() {
		t.Errorf("after the y a question is still open: stop %v, hint %q, notice %q", r.m.tv.StopPending(), r.m.tv.ConfirmHint(), r.m.notice)
	}
}

func TestACloseQuestionDoesNotWaitUnderHome(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf(":close asked nothing: notice %q", r.m.notice)
	}
	colon(r.m, "home")
	if r.m.closing.phase == closeConfirm || r.m.one.overlay != ovHome || !strings.Contains(r.m.notice, "Not closed") {
		t.Fatalf("after :home: close phase %v, overlay %v, notice %q", r.m.closing.phase, r.m.one.overlay, r.m.notice)
	}
	phase := r.m.closing.phase
	send(r.m, keyMsg("y"))
	r.m.View()
	if r.m.closing.phase != phase || r.m.questionOpen() {
		t.Errorf("y on Home answered a question it does not show: close phase %v, notice %q", r.m.closing.phase, r.m.notice)
	}
}

func TestARestartPaneDoesNotWaitUnderHome(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "restart spec")
	if !r.m.tv.ConfirmOpen() {
		t.Fatalf(":restart spec asked nothing: notice %q", r.m.notice)
	}
	colon(r.m, "home")
	if r.m.tv.ConfirmOpen() || r.m.one.overlay != ovHome {
		t.Fatalf("after :home: restart pane %v, overlay %v, notice %q", r.m.tv.ConfirmOpen(), r.m.one.overlay, r.m.notice)
	}
	colon(r.m, "restart solo")
	if !r.m.tv.ConfirmOpen() || r.m.pageOpen() {
		t.Fatalf(":restart solo on Home: pane %v, overlay %v, notice %q", r.m.tv.ConfirmOpen(), r.m.one.overlay, r.m.notice)
	}
	hint := r.m.tv.ConfirmHint()
	send(r.m, keyMsg("y"))
	r.m.View()
	if r.m.tv.ConfirmOpen() && r.m.tv.ConfirmHint() == hint {
		t.Errorf("y did not answer the pane on screen: notice %q", r.m.notice)
	}
}

func ownTwoEnv(t *testing.T) (*Model, string) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	writeCommands(t, e.m, `{"version": 1, "commands": [{"name": "sure", "run": "echo x >> made", "confirm": true, "needs_agent": false}, {"name": "other", "run": "touch other", "confirm": true, "needs_agent": false}]}`)
	command(e.m, "project "+e.b.Name)
	command(e.m, "sure")
	e.m.View()
	if e.m.line.ask == nil {
		t.Fatalf(":sure asked nothing: notice %q", e.m.notice)
	}
	return e.m, e.b.Path
}

func TestAnOwnCommandRunOverAnotherCancelsItForGood(t *testing.T) {
	m, _ := ownTwoEnv(t)
	command(m, "other")
	if m.line.ask == nil || m.line.ask.cmd.Name != "other" || !strings.Contains(m.notice, "sure: not run") {
		t.Fatalf("after :other: ask %v, notice %q", m.line.ask != nil, m.notice)
	}
	cmd := pressCmd(m, "y")
	feed(m, cmd)
	m.View()
	send(m, keyMsg("j"))
	command(m, "home")
	send(m, keyMsg("esc"))
	m.View()
	if m.line.ask != nil || m.line.under != nil || m.questionOpen() {
		t.Errorf("a question came back after the line closed: ask %v, notice %q", m.line.ask != nil, m.notice)
	}
}

func TestAnOwnCommandQuestionDoesNotWaitUnderHome(t *testing.T) {
	m, dir := ownTwoEnv(t)
	command(m, "home")
	if m.line.ask != nil || m.one.overlay != ovHome || !strings.Contains(m.notice, "sure: not run") {
		t.Fatalf("after :home: ask %v, overlay %v, notice %q", m.line.ask != nil, m.one.overlay, m.notice)
	}
	feed(m, pressCmd(m, "y"))
	m.View()
	if _, err := os.Stat(filepath.Join(dir, "made")); err == nil {
		t.Errorf("y on Home ran the command whose question it does not show")
	}
}

func TestACommandRunFromTheLineLeavesNoQuestion(t *testing.T) {
	for _, q := range openQuestions {
		if q.takesPaste {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			m, _ := q.open(t)
			asked := m.questionOpen()
			m.letterHold = true
			move := walkClock(m)
			for _, k := range []tea.KeyMsg{keyMsg(":"), keyMsg("h"), keyMsg("o"), keyMsg("m"), keyMsg("e"), {Type: tea.KeyEnter}} {
				move(time.Second)
				runReads(m, [][]tea.KeyMsg{{k}})
				m.View()
				walkReset(m)
			}
			if strings.Contains(m.notice, "does not run while a review is open") {
				if !m.questionOpen() {
					t.Fatalf("a command the review refused put its question away: %q", m.notice)
				}
				return
			}
			if m.questionOpen() || m.line.open() {
				t.Fatalf(":home run over the question left one open: line %v, notice %q", m.line.open(), m.notice)
			}
			if asked && m.notice == "" {
				t.Errorf("nothing says the question was put away")
			}
		})
	}
}

func deleteAsked(t *testing.T) *closeEnv {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	send(r.m, keyMsg("d"))
	r.m.View()
	if !r.m.tv.StopPending() {
		t.Fatalf("d asked nothing: notice %q", r.m.notice)
	}
	r.m.letterHold = true
	return r
}

func TestFastTypingOnTheLineOverAQuestionKeepsEveryLetter(t *testing.T) {
	r := deleteAsked(t)
	move := walkClock(r.m)
	move(time.Second)
	for _, k := range []string{":", "c", "l", "o", "s", "e"} {
		runReads(r.m, [][]tea.KeyMsg{{keyMsg(k)}})
		r.m.View()
		walkReset(r.m)
		move(15 * time.Millisecond)
	}
	if !r.m.line.open() || r.m.line.text != "close" || strings.Contains(r.m.notice, "not taken") {
		t.Fatalf("typed 15 ms apart: line %v, text %q, notice %q", r.m.line.open(), r.m.line.text, r.m.notice)
	}
	if !r.m.tv.StopPending() {
		t.Errorf("typing on the line put the delete question away")
	}
}

func TestAPastedCommandAndEnterOnTheLineOverAQuestionRunNothing(t *testing.T) {
	r := deleteAsked(t)
	move := walkClock(r.m)
	move(time.Second)
	runReads(r.m, [][]tea.KeyMsg{{keyMsg(":")}})
	r.m.View()
	walkReset(r.m)
	move(time.Second)
	runReads(r.m, [][]tea.KeyMsg{{{Type: tea.KeyRunes, Runes: []rune("quit\r"), Paste: true}}})
	r.m.View()
	if !r.m.tv.StopPending() || !r.m.line.open() || !strings.HasPrefix(r.m.line.text, "quit") {
		t.Fatalf("a pasted quit and Enter: question %v, line %v, text %q, notice %q", r.m.tv.StopPending(), r.m.line.open(), r.m.line.text, r.m.notice)
	}
}

func TestAnOwnCommandsQuestionOnTheLineIsStillGated(t *testing.T) {
	m, dir := ownTwoEnv(t)
	m.letterHold = true
	move := walkClock(m)
	move(time.Second)
	runReadsApart(m, [][]tea.KeyMsg{{keyMsg("y")}, {keyMsg("y")}}, move, 10*time.Millisecond)
	m.View()
	if m.line.ask == nil || !strings.Contains(m.notice, "not taken") && !strings.Contains(m.notice, "none was taken") {
		t.Fatalf("a y 10 ms behind another key: ask %v, notice %q", m.line.ask != nil, m.notice)
	}
	if _, err := os.Stat(filepath.Join(dir, "made")); err == nil {
		t.Errorf("the y right behind another key ran the command")
	}
}

func TestTheLineOverEveryQuestionIsDrawnOnTheBottomRow(t *testing.T) {
	for _, q := range openQuestions {
		if q.takesPaste {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			m, asking := q.open(t)
			if !asking() {
				t.Fatalf("the question is not open: notice %q", m.notice)
			}
			move := walkClock(m)
			for _, k := range []string{":", "z", "q"} {
				walkReset(m)
				move(time.Second)
				runReads(m, [][]tea.KeyMsg{{keyMsg(k)}})
				m.View()
			}
			if !m.line.open() || m.line.text != "zq" {
				t.Fatalf("the line did not take the letters: line %v, text %q, notice %q", m.line.open(), m.line.text, m.notice)
			}
			rows := strings.Split(strings.TrimRight(ansi.Strip(m.View()), "\n"), "\n")
			if bottom := rows[len(rows)-1]; !strings.Contains(bottom, ":zq") {
				t.Errorf("the bottom row does not show the line: %q", bottom)
			}
		})
	}
}
