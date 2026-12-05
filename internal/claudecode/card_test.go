package claudecode

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

const goodCard = `{"pid":4242,"sessionId":"sid-1","cwd":"/work/repo","startedAt":1794500032000,
"procStart":"Fri Nov  6 04:21:51 2026","kind":"interactive","tmux":"proj:@12.%35","status":"idle",
"messagingSocketPath":"/tmp/never-used.sock","name":"x"}`

func TestParseCardReadsWhatArborNeeds(t *testing.T) {
	c, err := ParseCard([]byte(goodCard))
	if err != nil {
		t.Fatal(err)
	}
	if c.PID != 4242 || c.SessionID != "sid-1" || c.Cwd != "/work/repo" || !c.Idle() || !c.Interactive() {
		t.Fatalf("card = %+v", c)
	}
	if c.PaneID() != "%35" {
		t.Fatalf("pane id = %q", c.PaneID())
	}
	if c.ProcStart != "Fri Nov 6 04:21:51 2026" {
		t.Fatalf("the start time must be normalised to single spaces, got %q", c.ProcStart)
	}
}

func TestParseCardRefusesWhatIsMissing(t *testing.T) {
	for name, text := range map[string]string{
		"not json":      `nope`,
		"null":          `null`,
		"no pid":        `{"sessionId":"a","procStart":"x"}`,
		"pid 1":         `{"pid":1,"sessionId":"a","procStart":"x"}`,
		"no session id": `{"pid":5,"procStart":"x"}`,
		"no start":      `{"pid":5,"sessionId":"a"}`,
	} {
		if _, err := ParseCard([]byte(text)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if c, _ := ParseCard([]byte(`{"pid":5,"sessionId":"a","procStart":"x","tmux":"s:@1.notapane"}`)); c.PaneID() != "" {
		t.Errorf("a pane id that is not %%N must read as none, got %q", c.PaneID())
	}
}

func TestReadCardsOnlyOpensPidJSONFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("4242.json", goodCard)
	write("4242.0123456789abcdef.key", "SECRET-must-never-be-read") // the messaging secret
	write("9999.json", goodCard)                                    // pid does not match its file name
	write("notes.json", goodCard)
	write("7.json", `garbage`)
	cards := ReadCards(dir)
	if len(cards) != 1 || cards[0].PID != 4242 {
		t.Fatalf("cards = %+v, want only 4242", cards)
	}
	if _, err := ReadCard(dir, 9999); err == nil {
		t.Fatal("a card for another pid must be refused")
	}
	if c, err := ReadCard(dir, 4242); err != nil || c.SessionID != "sid-1" {
		t.Fatalf("ReadCard = %+v, %v", c, err)
	}
	if got := ReadCards(filepath.Join(dir, "missing")); got != nil {
		t.Fatalf("a missing folder gives nothing, got %+v", got)
	}
}

func psFake(starts map[int]string) ProcStartFunc {
	return func(pid int) (string, error) {
		if s, ok := starts[pid]; ok {
			return normalizeStart(s), nil
		}
		return "", errors.New("gone")
	}
}

func TestCardIsLiveOnlyForTheSameProcess(t *testing.T) {
	c, _ := ParseCard([]byte(goodCard))
	if !c.IsLive(psFake(map[int]string{4242: "Fri Nov  6 04:21:51 2026"})) {
		t.Fatal("same pid and same start time is live (padding of the day must not matter)")
	}
	if c.IsLive(psFake(map[int]string{4242: "Sat Nov  7 09:00:00 2026"})) {
		t.Fatal("a reused pid has another start time: the card is stale")
	}
	if c.IsLive(psFake(nil)) {
		t.Fatal("a card left by kill -9 has no process: stale")
	}
	if c.IsLive(nil) {
		t.Fatal("with no way to ask, nothing is live")
	}
}

func TestTerminateSignalsOnlyAfterTheStartTimeCheck(t *testing.T) {
	var got []int
	var sigs []syscall.Signal
	signal := func(pid int, sig syscall.Signal) error { got, sigs = append(got, pid), append(sigs, sig); return nil }
	ps := psFake(map[int]string{4242: "Fri Nov  6 04:21:51 2026"})
	if err := Terminate(4242, "Fri Nov 6 04:21:51 2026", ps, signal); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != 4242 || sigs[0] != syscall.SIGTERM {
		t.Fatalf("signalled %v with %v, want SIGTERM to 4242 only", got, sigs)
	}
	// the pid now belongs to another process
	got, sigs = nil, nil
	err := Terminate(4242, "Fri Nov 6 04:21:51 2026", psFake(map[int]string{4242: "Sun Nov  8 01:02:03 2026"}), signal)
	if !errors.Is(err, ErrNotSameProcess) || len(got) != 0 {
		t.Fatalf("a reused pid must not be signalled: err %v, signalled %v", err, got)
	}
	if err := Terminate(1, "x", ps, signal); err == nil || len(got) != 0 {
		t.Fatal("pid 1 must never be signalled")
	}
}

func TestPSStartOfThisProcessIsReadable(t *testing.T) {
	got, err := PSStart(os.Getpid())
	if err != nil || got == "" {
		t.Fatalf("PSStart(self) = %q, %v", got, err)
	}
	if !SameProcess(os.Getpid(), got, PSStart) {
		t.Fatal("this process must be the same process as itself")
	}
}

func TestParseCardReadsWhoNamedTheSession(t *testing.T) {
	for source, want := range map[string]bool{"user": true, "derived": false, "auto": false, "": false} {
		c, err := ParseCard([]byte(`{"pid":5,"sessionId":"s","procStart":"x","name":"n","nameSource":"` + source + `"}`))
		if err != nil || c.NamedByUser() != want {
			t.Errorf("nameSource %q: named by user = %v (err %v), want %v", source, c.NamedByUser(), err, want)
		}
	}
}
