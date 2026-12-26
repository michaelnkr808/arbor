package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	oldConv  = "11111111-0000-4000-8000-000000000001"
	bgConv   = "a1b2c3d4-0000-4000-8000-000000000002"
	parkedID = "a1b2c3d4"
)

func movedHome(t *testing.T, cwd string, after ...string) string {
	t.Helper()
	home := t.TempDir()
	dirs := claudeSessionDirs(home, cwd)
	if len(dirs) == 0 {
		t.Fatal("no session folder")
	}
	if err := os.MkdirAll(dirs[0], 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"type":"user"}` + "\n" + `{"type":"continued-in","continuedInSessionId":"` + bgConv + `"}` + "\n"
	for _, l := range after {
		old += l + "\n"
	}
	for conv, text := range map[string]string{oldConv: old, bgConv: `{"type":"user"}` + "\n"} {
		if err := os.WriteFile(filepath.Join(dirs[0], conv+".jsonl"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func movedCards(cwd string) map[int]claudecode.Card {
	return map[int]claudecode.Card{
		5001: {PID: 5001, SessionID: oldConv, Cwd: cwd, Kind: "interactive", Name: "moved", ParkedJob: parkedID, Status: "idle"},
		5002: {PID: 5002, SessionID: bgConv, Cwd: cwd, Kind: "bg", Name: "moved", JobID: parkedID, Status: "busy"},
	}
}

func TestAMovedConversationIsListedOnceUnderItsPanesProcess(t *testing.T) {
	const cwd = "/work/proj"
	listed := []claudecode.Session{{ID: parkedID, SessionID: bgConv, Name: "moved", Cwd: cwd, PID: 5002, State: claudecode.StateWorking}}
	pane := claudecode.Session{SessionID: oldConv, Name: "moved", Cwd: cwd, PID: 5001, Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	for name, tc := range map[string]struct {
		sessions, background []claudecode.Session
		ours                 map[int]bool
	}{
		"claude lists only the background one": {nil, listed, map[int]bool{5001: true}},
		"claude lists both":                    {[]claudecode.Session{pane}, listed, nil},
		"only the cards say so":                {nil, nil, map[int]bool{5001: true}},
	} {
		home, cards := movedHome(t, cwd), movedCards(cwd)
		got := followParked(home, tc.sessions, tc.background, cards, tc.ours, new(wentOnCache))
		if len(got) != 1 {
			t.Fatalf("%s: %+v", name, got)
		}
		s := got[0]
		if s.PID != 5001 || s.SessionID != bgConv || s.State != claudecode.StateWorking || s.Name != "moved" || s.Parked != (claudecode.Parked{Job: parkedID, PID: 5002}) {
			t.Errorf("%s: %+v", name, s)
		}
		if cards[5001].SessionID != bgConv {
			t.Errorf("%s: the pane's card still names %s", name, cards[5001].SessionID)
		}
		if _, there := cards[5002]; there {
			t.Errorf("%s: the background process is a second row", name)
		}
	}
}

func TestABackgroundSessionNobodyInArborStartedIsNotListed(t *testing.T) {
	const cwd = "/work/proj"
	if got := followParked(movedHome(t, cwd), nil, nil, movedCards(cwd), nil, new(wentOnCache)); len(got) != 0 {
		t.Errorf("listed: %+v", got)
	}
}

func TestAConversationThatWentOnInItsPaneIsNoLongerFollowed(t *testing.T) {
	const cwd = "/work/proj"
	pane := claudecode.Session{SessionID: oldConv, Name: "moved", Cwd: cwd, PID: 5001, Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	home := movedHome(t, cwd, `{"type":"user"}`)
	got := followParked(home, []claudecode.Session{pane}, nil, movedCards(cwd), nil, new(wentOnCache))
	if len(got) != 1 || got[0].SessionID != oldConv || got[0].Parked.Job != "" {
		t.Errorf("%+v", got)
	}
}

func TestARecordFindsItsBackgroundRunThroughTheOldConversation(t *testing.T) {
	const cwd = "/work/proj"
	runs := backgroundRuns(nil, movedCards(cwd), []recordedConv{{oldConv, cwd}, {"22222222-0000-4000-8000-000000000003", cwd}}, movedHome(t, cwd), new(wentOnCache))
	for _, conv := range []string{oldConv, bgConv} {
		if r := runs[conv]; r.Job != parkedID || r.Conv != bgConv || r.PID != 5002 || r.State != claudecode.StateWorking {
			t.Errorf("%s: %+v", conv, r)
		}
	}
	if len(runs) != 2 {
		t.Errorf("runs = %+v", runs)
	}
}

func TestAMessageHeldBeforeTheMoveIsStillForTheSameConversation(t *testing.T) {
	const cwd = "/work/proj"
	m, host, _, _ := newState(t)
	host.home = movedHome(t, cwd)
	row := Row{Session: &claudecode.Session{SessionID: bgConv, Cwd: cwd, PID: 5001, Parked: claudecode.Parked{Job: parkedID}}}
	if e := m.followHeld(workspace.HeldMessage{Conversation: oldConv}, row); e.Conversation != bgConv {
		t.Errorf("held for the conversation that moved: now for %s", e.Conversation)
	}
	other := "22222222-0000-4000-8000-000000000003"
	if e := m.followHeld(workspace.HeldMessage{Conversation: other}, row); e.Conversation != other {
		t.Errorf("held for another conversation: now for %s", e.Conversation)
	}
}

func TestAConversationBackInItsPaneStaysThereHoweverMuchWasSaidSince(t *testing.T) {
	const cwd = "/work/proj"
	home := movedHome(t, cwd, `{"type":"user"}`, `{"type":"system","content":"`+strings.Repeat("a", 600<<10)+`"}`)
	pane := claudecode.Session{SessionID: oldConv, Name: "moved", Cwd: cwd, PID: 5001, Kind: claudecode.KindInteractive, State: claudecode.StateWorking}
	ended := []claudecode.Session{{ID: parkedID, SessionID: bgConv, Name: "moved", Cwd: cwd, State: claudecode.StateStopped}}
	for name, sessions := range map[string][]claudecode.Session{"listed": {pane}, "not listed": nil} {
		cards := movedCards(cwd)
		delete(cards, 5002)
		card := cards[5001]
		card.Status = "busy"
		cards[5001] = card
		got := followParked(home, sessions, ended, cards, map[int]bool{5001: true}, new(wentOnCache))
		if len(got) != 1 || got[0].SessionID != oldConv || got[0].State != claudecode.StateWorking || got[0].Parked.Job != "" || got[0].AlsoRuns != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAConversationInBothPlacesSaysSo(t *testing.T) {
	const cwd = "/work/proj"
	pane := claudecode.Session{SessionID: oldConv, Name: "moved", Cwd: cwd, PID: 5001, Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	got := followParked(movedHome(t, cwd, `{"type":"user"}`), []claudecode.Session{pane}, nil, movedCards(cwd), nil, new(wentOnCache))
	if len(got) != 1 || got[0].SessionID != oldConv || got[0].State != claudecode.StateIdle || got[0].AlsoRuns != parkedID {
		t.Errorf("%+v", got)
	}
}

func TestTheStateOfAMovedConversation(t *testing.T) {
	const cwd = "/work/proj"
	for _, tc := range []struct {
		listed claudecode.State
		reason string
		card   string
		want   claudecode.State
		why    string
	}{
		{claudecode.StateDone, "", "busy", claudecode.StateWorking, ""},
		{claudecode.StateDone, "", "waiting", claudecode.StateNeedsYou, ""},
		{claudecode.StateDone, "", "idle", claudecode.StateIdle, ""},
		{claudecode.StateIdle, "", "idle", claudecode.StateIdle, ""},
		{claudecode.StateNeedsYou, "waiting for your permission", "waiting", claudecode.StateNeedsYou, "waiting for your permission"},
		{claudecode.StateNeedsYou, "waiting for your permission", "idle", claudecode.StateNeedsYou, "waiting for your permission"},
	} {
		cards := movedCards(cwd)
		card := cards[5002]
		card.Status = tc.card
		cards[5002] = card
		listed := []claudecode.Session{{ID: parkedID, SessionID: bgConv, Name: "moved", Cwd: cwd, PID: 5002, State: tc.listed, Reason: tc.reason}}
		if run := backgroundRuns(listed, cards, nil, "", new(wentOnCache))[bgConv]; run.State != tc.want {
			t.Errorf("%+v: without its terminal %s", tc, run.State)
		}
		got := followParked(movedHome(t, cwd), nil, listed, cards, map[int]bool{5001: true}, new(wentOnCache))
		if len(got) != 1 || got[0].State != tc.want || got[0].Reason != tc.why {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}

func TestAStopThatWouldEndTheConversationOfAnotherAgentIsRefused(t *testing.T) {
	m, _, _, _ := newState(t)
	dir := t.TempDir()
	m.agents.outside.set, m.agents.outside.cardsDir = true, dir
	m.agents.outside.ps = func(int) (string, error) { return "Fri Dec 25 10:00:00 2026", nil }
	for pid, more := range map[string]string{"5001": `"kind":"interactive"`, "5002": `"kind":"bg","jobId":"0badcafe","name":"another"`} {
		card := `{"pid":` + pid + `,"procStart":"Fri Dec 25 10:00:00 2026","sessionId":"` + pid + `","status":"idle",` + more + `}`
		if err := os.WriteFile(filepath.Join(dir, pid+".json"), []byte(card), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for group, refused := range map[string]bool{"5001": true, "5003": false} {
		table := "5001 1 5001 10:00 claude\n5003 5001 " + group + " 10:00 claude daemon run\n5002 5003 5002 10:00 claude --session-id x\n"
		restore := claudecode.SetProcessTable(func() (string, error) { return table, nil })
		err := parking{m}.End(t.Context(), 5001)
		restore()
		if refused != (err != nil) || refused && !strings.Contains(err.Error(), "another") {
			t.Errorf("the service in group %s: %v", group, err)
		}
	}
}

func TestAPaneInAnotherConversationIsHome(t *testing.T) {
	const cwd, now = "/work/proj", "33333333-0000-4000-8000-000000000003"
	ended := []claudecode.Session{{ID: parkedID, SessionID: bgConv, Name: "moved", Cwd: cwd, State: claudecode.StateStopped}}
	for name, tc := range map[string]struct {
		conv, status, text string
		runs, moved        bool
	}{
		"after /clear, nothing said yet": {now, "idle", "", false, false},
		"after /clear":                   {now, "idle", `{"type":"derived-from","sessions":[{"id":"` + oldConv + `","via":"clear"}]}` + "\n" + `{"type":"user"}` + "\n", false, false},
		"at work":                        {now, "busy", "", false, false},
		"at work in the one that moved":  {oldConv, "busy", "", false, false},
		"with the copy still running":    {now, "idle", "", true, false},
		"it moved to another job":        {now, "idle", `{"type":"continued-in","continuedInSessionId":"44444444-1"}` + "\n", false, false},
		"in the one that moved":          {oldConv, "idle", "", false, true},
	} {
		home, cards := movedHome(t, cwd), movedCards(cwd)
		if tc.text != "" {
			if err := os.WriteFile(filepath.Join(claudeSessionDirs(home, cwd)[0], tc.conv+".jsonl"), []byte(tc.text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		card := cards[5001]
		card.SessionID, card.Status = tc.conv, tc.status
		cards[5001] = card
		if !tc.runs {
			delete(cards, 5002)
		}
		state := claudecode.StateIdle
		if tc.status == "busy" {
			state = claudecode.StateWorking
		}
		pane := claudecode.Session{ID: "x", SessionID: tc.conv, Name: "moved", Cwd: cwd, PID: 5001, Kind: claudecode.KindInteractive, State: state}
		got := followParked(home, []claudecode.Session{pane}, ended, cards, nil, new(wentOnCache))
		want := pane
		if tc.runs {
			want.AlsoRuns = parkedID
		}
		if tc.moved {
			want.ID, want.SessionID, want.Parked.Job = "", bgConv, parkedID
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestACopyInTheBackgroundIsNotWhereAConversationWentOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), bgConv+".jsonl")
	for text, want := range map[string]int{
		`{"id":"` + oldConv + `","via":"compact"}`:                                       1,
		`{"id":"` + oldConv + `","via":"compact"},{"id":"` + oldConv + `","via":"fork"}`: 0,
	} {
		if err := os.WriteFile(path, []byte(`{"type":"derived-from","sessionId":"`+bgConv+`","sessions":[`+text+"]}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := transcriptOrigins(path, bgConv); len(got) != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}
