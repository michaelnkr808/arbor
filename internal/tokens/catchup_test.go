package tokens

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Catch-up reader: small invented transcripts.

func recapLine(ago time.Duration, text string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"away_summary","content":%q,"timestamp":"%s","uuid":"r-%d"}`, text, ts(ago), ago)
}

func promptLine(ago time.Duration, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"%s","uuid":"p-%d","message":{"role":"user","content":%q}}`, ts(ago), ago, text)
}

func toolResultLine(ago time.Duration) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"ok"}]}}`, ts(ago))
}

func inLine(ago time.Duration, id, from, body string) string {
	text := fmt.Sprintf("Another Claude session sent a message:\n<cross-session-message from=\"uds:/tmp/cc-socks/1.sock\" from-name=%q from-mode=\"prompting\">\n%s\n</cross-session-message>\n\nThis came from another session.", from, body)
	return fmt.Sprintf(`{"type":"user","isMeta":true,"timestamp":"%s","uuid":%q,"message":{"role":"user","content":%q}}`, ts(ago), id, text)
}

func sendLine(ago time.Duration, id, to, summary, message string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","uuid":%q,"message":{"id":"m-%s","content":[{"type":"tool_use","id":"t","name":"SendMessage","input":{"to":%q,"summary":%q,"message":%q}}]}}`, ts(ago), id, id, to, summary, message)
}

func TestCatchUpRecapShown(t *testing.T) {
	p := write(t, promptLine(time.Hour, "do it")+"\n"+recapLine(10*time.Minute, "Fixing the picker; next is the tests.")+"\n"+housekeeping)
	c, ok := ReadCatchUp(p)
	if !ok || c.Recap != "Fixing the picker; next is the tests." || c.RecapStale || c.RecapAt.IsZero() {
		t.Fatalf("got %+v %v", c, ok)
	}
	// The note on how to turn recaps off is not part of the recap.
	p = write(t, recapLine(time.Minute, "Fixing the picker. (disable recaps in /config)")+"\n")
	if c, _ := ReadCatchUp(p); c.Recap != "Fixing the picker." {
		t.Fatalf("got %q", c.Recap)
	}
}

func TestCatchUpRecapStaleAfterARealPrompt(t *testing.T) {
	p := write(t, recapLine(10*time.Minute, "Fixing the picker.")+"\n"+promptLine(5*time.Minute, "now do the tests")+"\n")
	if c, ok := ReadCatchUp(p); !ok || !c.RecapStale {
		t.Fatalf("a prompt after the recap left it fresh: %+v %v", c, ok)
	}
	// None of these is a prompt of the owner's, so the recap stays fresh.
	p = write(t, recapLine(10*time.Minute, "Fixing the picker.")+"\n"+toolResultLine(5*time.Minute)+"\n"+
		promptLine(4*time.Minute, "<command-name>/clear</command-name>")+"\n"+
		promptLine(3*time.Minute, "<local-command-stdout>x</local-command-stdout>")+"\n"+
		inLine(2*time.Minute, "i1", "other", "hello")+"\n")
	if c, ok := ReadCatchUp(p); !ok || c.RecapStale {
		t.Fatalf("a tool result, command echo or message from another agent made the recap stale: %+v %v", c, ok)
	}
}

func TestCatchUpHandoffIn(t *testing.T) {
	p := write(t, inLine(5*time.Minute, "in-1", "lab-a-planning [ab12]", "Please run the sweep.\nSecond line that is not shown.")+"\n")
	c, ok := ReadCatchUp(p)
	if !ok || len(c.Handoffs) != 1 {
		t.Fatalf("got %+v %v", c, ok)
	}
	h := c.Handoffs[0]
	if h.Out || h.Other != "lab-a-planning" || h.Text != "Please run the sweep." || h.ID != "in-1" || h.At.IsZero() {
		t.Fatalf("got %+v", h)
	}
}

func TestCatchUpHandoffOut(t *testing.T) {
	p := write(t, sendLine(2*time.Minute, "out-1", "lab-b-experiment [743ec4]", "Run the 3 seed sweep", "full body that must not be the text")+"\n")
	c, ok := ReadCatchUp(p)
	if !ok || len(c.Handoffs) != 1 {
		t.Fatalf("got %+v %v", c, ok)
	}
	h := c.Handoffs[0]
	if !h.Out || h.Other != "lab-b-experiment" || h.Text != "Run the 3 seed sweep" || h.ID != "out-1" {
		t.Fatalf("got %+v", h)
	}
	// With no summary, the first line of the message stands in.
	p = write(t, sendLine(time.Minute, "out-2", "peer", "", "First line.\nSecond.")+"\n")
	if c, _ := ReadCatchUp(p); len(c.Handoffs) != 1 || c.Handoffs[0].Text != "First line." {
		t.Fatalf("got %+v", c)
	}
}

func TestCatchUpIgnoresSubagentMessages(t *testing.T) {
	p := write(t, sendLine(3*time.Minute, "s1", "a951f827bf014fc9a", "Go with B", "x")+"\n"+sendLine(2*time.Minute, "s2", "main", "Done", "x")+"\n"+sendLine(time.Minute, "s3", "*", "All", "x")+"\n")
	if c, ok := ReadCatchUp(p); ok {
		t.Fatalf("a message to a subagent counted: %+v", c)
	}
}

func TestCatchUpNamesASocketFromAMessageThatCameFromIt(t *testing.T) {
	p := write(t, inLine(10*time.Minute, "in-1", "worker-a", "hi")+"\n"+sendLine(time.Minute, "out-1", "uds:/tmp/cc-socks/1.sock", "Answer", "x")+"\n"+
		sendLine(30*time.Second, "out-2", "uds:/tmp/cc-socks/999.sock", "Nobody known", "x")+"\n")
	c, _ := ReadCatchUp(p)
	var outs []string
	for _, h := range c.Handoffs {
		if h.Out {
			outs = append(outs, h.Other)
		}
	}
	if len(outs) != 1 || outs[0] != "worker-a" {
		t.Fatalf("got %v", outs)
	}
}

func TestCatchUpKeepsTheNewestFirstAndAFewOfEach(t *testing.T) {
	var b strings.Builder
	for i := 5; i >= 1; i-- {
		b.WriteString(sendLine(time.Duration(i)*time.Minute, fmt.Sprintf("o%d", i), "peer", fmt.Sprintf("send %d", i), "x") + "\n")
	}
	c, _ := ReadCatchUp(write(t, b.String()))
	if len(c.Handoffs) != maxHandoffs || c.Handoffs[0].ID != "o1" {
		t.Fatalf("got %+v", c.Handoffs)
	}
}

func TestCatchUpReadsOnlyTheTailOfAHugeFile(t *testing.T) {
	var b strings.Builder
	b.WriteString(recapLine(5*time.Hour, "ancient recap") + "\n" + sendLine(5*time.Hour, "old", "peer", "ancient handoff", "x") + "\n")
	pad := promptLine(time.Hour, strings.Repeat("x", 900)) + "\n"
	for b.Len() < 3*catchUpWindow {
		b.WriteString(pad)
	}
	// Both are far outside the window: nothing is read from the head.
	if c, ok := ReadCatchUp(write(t, b.String())); ok {
		t.Fatalf("read past the window: %+v", c)
	}
	b.WriteString(sendLine(time.Minute, "new", "peer", "fresh handoff", "x") + "\n")
	c, ok := ReadCatchUp(write(t, b.String()))
	if !ok || len(c.Handoffs) != 1 || c.Handoffs[0].Text != "fresh handoff" || c.Recap != "" {
		t.Fatalf("got %+v %v", c, ok)
	}
}
