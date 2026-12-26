package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const twoKinds = `[
 {"kind":"interactive","pid":11,"sessionId":"aaaa","name":"mine","status":"idle"},
 {"kind":"background","id":"a1b2c3d4","pid":22,"sessionId":"a1b2c3d4-1","name":"moved","status":"busy","state":"working"},
 {"kind":"background","id":"0badcafe","sessionId":"0badcafe-1","name":"over","state":"done"}
]`

func TestBackgroundSessionsAreGivenApartAndStayOffTheList(t *testing.T) {
	f := newFake(t)
	f.set("agents.json", twoKinds)
	list, err := f.List(context.Background(), ListOptions{})
	if err != nil || len(list) != 1 || list[0].Name != "mine" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	sessions, background, err := f.ListWithBackground(context.Background(), ListOptions{})
	if err != nil || len(sessions) != 1 || len(background) != 2 {
		t.Fatalf("ListWithBackground = %+v, %+v, %v", sessions, background, err)
	}
	if b := background[0]; b.ID != "a1b2c3d4" || b.PID != 22 || b.SessionID != "a1b2c3d4-1" || b.State != StateWorking {
		t.Errorf("the moved session = %+v", b)
	}
}

func stopClient(t *testing.T, before, after string, exit int) (*Client, func() string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"list": before, "after": after} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\ncd '" + dir + "' || exit 9\necho \"$*\" >> calls\ncase \"$1\" in\nagents) cat list ;;\nstop) if [ " + string(rune('0'+exit)) + " = 0 ]; then cp after list; else echo no >&2; exit 1; fi ;;\nesac\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := New()
	c.Bin, c.Timeout = bin, 5*time.Second
	t.Cleanup(SetBackgroundEndWait(400*time.Millisecond, 10*time.Millisecond))
	return c, func() string { b, _ := os.ReadFile(filepath.Join(dir, "calls")); return string(b) }
}

func gone(int) (string, error) { return "", errors.New("no such process") }

func TestStopBackgroundEndsOneSessionByItsExactID(t *testing.T) {
	runs := `[{"kind":"background","id":"a1b2c3d4","pid":22,"sessionId":"x","state":"working"},{"kind":"background","id":"a1b2c3d4e","pid":23,"sessionId":"y","state":"working"}]`
	over := `[{"kind":"background","id":"a1b2c3d4","sessionId":"x","state":"stopped"}]`
	c, calls := stopClient(t, runs, over, 0)
	if err := c.StopBackground(context.Background(), "a1b2c3d4", gone); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls(), "stop a1b2c3d4\n") {
		t.Errorf("calls:\n%s", calls())
	}

	for name, tc := range map[string]struct {
		before, after string
		exit          int
		ps            ProcStartFunc
	}{
		"claude refuses":        {runs, over, 1, func(int) (string, error) { return "then", nil }},
		"the process lives on":  {runs, over, 0, func(int) (string, error) { return "then", nil }},
		"claude lists it still": {runs, runs, 0, gone},
		"two with the same id":  {`[{"kind":"background","id":"a1b2c3d4","pid":22,"state":"working"},{"kind":"background","id":"a1b2c3d4","pid":23,"state":"working"}]`, "[]", 0, gone},
		"no list":               {"not json", "[]", 0, gone},
	} {
		c, _ := stopClient(t, tc.before, tc.after, tc.exit)
		if err := c.StopBackground(context.Background(), "a1b2c3d4", tc.ps); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	c, calls = stopClient(t, over, over, 0)
	if err := c.StopBackground(context.Background(), "a1b2c3d4", gone); err != nil || strings.Contains(calls(), "stop") {
		t.Errorf("one that is over already: %v, calls:\n%s", err, calls())
	}
	if err := c.StopBackground(context.Background(), "--all", gone); err == nil {
		t.Error("a flag was taken for an id")
	}
}

func TestWentOnReadsWhereAConversationWentOn(t *testing.T) {
	said := `{"type":"user","message":{"content":"hi"}}`
	moved := `{"type":"continued-in","sessionId":"old","continuedInSessionId":"new-1"}`
	for name, tc := range map[string]struct {
		lines []string
		next  string
		here  bool
	}{
		"never moved":              {[]string{said}, "", false},
		"moved":                    {[]string{said, moved, `{"type":"custom-title"}`}, "new-1", false},
		"moved and back":           {[]string{said, moved, said}, "", true},
		"back, then a lot":         {[]string{said, moved, said, strings.Repeat(`{"type":"system","content":"more"}`+"\n", 40000)}, "", true},
		"only its own notes after": {[]string{said, moved, `{"type":"user","isMeta":true}`, `{"type":"assistant","isSidechain":true}`}, "new-1", false},
		"written late":             {[]string{said, `{"type":"continued-in","timestamp":"2026-12-25T10:00:05Z","continuedInSessionId":"new-1"}`, `{"type":"assistant","timestamp":"2026-12-25T10:00:04Z"}`}, "new-1", false},
		"back with a long message": {[]string{said, moved, `{"type":"user","message":{"content":"` + strings.Repeat("a", 2<<20) + `"}}`}, "", true},
		"a long note of its own":   {[]string{said, moved, `{"isSidechain":true,"type":"user","message":{"content":"` + strings.Repeat("a", 2<<20) + `"}}`}, "new-1", false},
		"moved again":              {[]string{said, moved, said, `{"type":"continued-in","continuedInSessionId":"new-2"}`}, "new-2", false},
		"not a file name":          {[]string{said, `{"type":"continued-in","continuedInSessionId":"../x"}`}, "", false},
		"after a long one":         {[]string{`{"type":"user","message":{"content":"` + strings.Repeat("a", 2<<20) + `"}}`, moved}, "new-1", false},
	} {
		path := filepath.Join(t.TempDir(), "old.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if next, here := WentOn(path); next != tc.next || here != tc.here {
			t.Errorf("%s: %q, %v", name, next, here)
		}
	}
}

func TestACardNamesTheBackgroundSessionItsConversationMovedTo(t *testing.T) {
	pane, err := ParseCard([]byte(`{"pid":5001,"procStart":"Fri Dec 25 10:00:00 2026","sessionId":"old","kind":"interactive","parkedJobId":"a1b2c3d4"}`))
	if err != nil || pane.ParkedJob != "a1b2c3d4" || pane.Background() || pane.Runs("a1b2c3d4") {
		t.Errorf("the pane's card = %+v, %v", pane, err)
	}
	moved, err := ParseCard([]byte(`{"pid":5002,"procStart":"Fri Dec 25 10:00:28 2026","sessionId":"new","kind":"bg","jobId":"a1b2c3d4","name":"long-experiment","status":"busy"}`))
	if err != nil || !moved.Runs("a1b2c3d4") || moved.Runs("") || moved.Interactive() || moved.Name != "long-experiment" {
		t.Errorf("the background card = %+v, %v", moved, err)
	}
}

func TestWentReadsOnlyWhatWasAdded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.jsonl")
	add := func(text string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	add(`{"type":"user"}` + "\n" + `{"type":"continued-in","continued`)
	w := Went{}.Read(path)
	if w.Next != "" || w.Here {
		t.Fatalf("half a line = %+v", w)
	}
	add(`InSessionId":"new-1"}` + "\n")
	if w = w.Read(path); w.Next != "new-1" {
		t.Fatalf("moved = %+v", w)
	}
	add(`{"type":"user"}` + "\n")
	if w = w.Read(path); !w.Here || w.Next != "" {
		t.Fatalf("back = %+v", w)
	}
	add(strings.Repeat("x", 600<<10) + "\n")
	if w = w.Read(path); !w.Here || w.Next != "" {
		t.Fatalf("back, and a lot said since = %+v", w)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w = w.Read(path); w.Here || w.Next != "" {
		t.Fatalf("a new file = %+v", w)
	}
}

func TestABackgroundSessionAsksOnlyWithAQuestionOnItsScreen(t *testing.T) {
	for _, tc := range []struct {
		state, status, waiting string
		want                   State
		reason                 string
	}{
		{"blocked", "idle", "", StateIdle, ""},
		{"blocked", "", "", StateIdle, ""},
		{"blocked", "waiting", "permission prompt", StateNeedsYou, "waiting for your permission"},
		{"blocked", "waiting", "input needed", StateNeedsYou, "waiting for your answer"},
		{"blocked", "busy", "", StateWorking, ""},
		{"done", "busy", "", StateWorking, ""},
		{"done", "idle", "", StateDone, ""},
		{"working", "busy", "", StateWorking, ""},
		{"stopped", "", "", StateStopped, ""},
	} {
		if state, reason := backgroundState(tc.state, tc.status, tc.waiting); state != tc.want || reason != tc.reason {
			t.Errorf("%+v: %s, %q", tc, state, reason)
		}
	}
}

const sharedService = `
  10     1    10    01:00 claude --session-id a
  20    10    20    50:00 /opt/bin/claude daemon run --origin transient
  21    20    21    50:00 claude bg-pty-host --bg-pty-host /tmp/s
  22    21    22    50:00 claude --session-id b
  30     1    30    01:00 claude --session-id c
  31    30    30    50:00 claude daemon run
  32    31    32    50:00 claude --session-id d
  40    10    40    50:00 npm run dev
`

func TestTheBackgroundServiceIsNoCommandOfTheAgentThatStartedIt(t *testing.T) {
	service := func(command string) bool { return strings.Contains(command, "daemon run") }
	defer SetProcessTable(func() (string, error) { return sharedService, nil })()
	if names, err := BackgroundCommandsWithout(10, service); err != nil || strings.Join(names, ",") != "npm" {
		t.Errorf("BackgroundCommands = %v, %v", names, err)
	}
	if got, err := EndWith(10, []int{22, 32}, service); err != nil || len(got) != 0 {
		t.Errorf("a service of its own group ends with the agent: %v, %v", got, err)
	}
	if got, err := EndWith(30, []int{22, 32}, service); err != nil || len(got) != 1 || got[0] != 32 {
		t.Errorf("a service in the agent's own group: %v, %v", got, err)
	}
}
