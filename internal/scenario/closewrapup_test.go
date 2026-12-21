package scenario

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// turnsAfter reads a transcript from offset on: the text of each message
// typed into the agent, and whether the agent has answered since.
func turnsAfter(path string, offset int) (typed []string, answered bool) {
	data, _ := os.ReadFile(path)
	if len(data) < offset {
		return nil, false
	}
	sc := bufio.NewScanner(bytes.NewReader(data[offset:]))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Type {
		case "user":
			var s string
			_ = json.Unmarshal(e.Message.Content, &s)
			typed = append(typed, s)
		case "assistant":
			answered = len(typed) > 0
		}
	}
	return typed, answered
}

// With no /close command, :close pastes Arbor's own wrap-up into the agent:
// the whole message, every step and the three labels asked for at its end,
// arrives as one submitted message, and nothing was submitted before it.
func TestCloseWithoutACloseCommandPastesTheWrapUpAsOneMessage(t *testing.T) {
	d, pane := open(t)
	d.NoCloseCommand()
	name, old := ready(d, pane)
	path := transcriptOf(d, old)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	selectRow(d, pane, name)
	commandUntil(d, pane, "close", "Close "+name+"?")
	if s := flatScreen(d, pane); !strings.Contains(s, "It runs Arbor's wrap-up") {
		t.Errorf("the question does not say Arbor's wrap-up:\n%s", d.Screen(pane))
	}
	confirm(d, pane, "Close "+name+"?")
	d.WaitText(pane, "Typed Arbor's wrap-up into "+name)
	d.Wait(name+" to answer the wrap-up", Timeout, func() bool {
		_, answered := turnsAfter(path, len(before))
		return answered
	})
	time.Sleep(2 * time.Second)
	typed, _ := turnsAfter(path, len(before))
	if len(typed) != 1 {
		t.Fatalf("%d messages went in, want one:\n%q", len(typed), typed)
	}
	for _, want := range []string{
		"Arbor's :close: wrap up this session so that a new conversation can pick it up.",
		"1. Look back over this session",
		"2. Save the state and notes",
		"3. Commit this session's work in progress on the current branch",
		"4. End with a last message of exactly three lines and nothing else",
		`Its first line starts with "Memory:" and says what you saved in step 2, and where.`,
		`Its second line starts with "Git:" and names the commit you made, or says there was nothing to commit.`,
		`Its third line starts with "Open loops:" and says what is left, or says none.`,
	} {
		if !strings.Contains(typed[0], want) {
			t.Errorf("the message lacks %q:\n%s", want, typed[0])
		}
	}
	command(d, pane, "close off")
	d.WaitText(pane, "cancelled")
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID || a.SessionID != old.SessionID {
		t.Errorf("the agent did not stay as it was: %+v (was %+v)", a, old)
	}
	noCopies(d, name)
}
