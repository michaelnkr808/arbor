package scenario

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

type backgroundJob struct {
	ID         string `json:"id"`
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Transcript string `json:"transcript"`
}

func backgroundJobs(d *Desk) []backgroundJob {
	files, _ := filepath.Glob(filepath.Join(d.Home, ".fakeclaude", "background", "*.json"))
	var out []backgroundJob
	for _, f := range files {
		var j backgroundJob
		if data, err := os.ReadFile(f); err == nil && json.Unmarshal(data, &j) == nil {
			out = append(out, j)
		}
	}
	return out
}

func (j backgroundJob) runs() bool { return j.PID > 1 && syscall.Kill(j.PID, 0) == nil }

func endBackground(d *Desk) {
	d.T.Cleanup(func() {
		for _, j := range backgroundJobs(d) {
			if j.runs() {
				_ = syscall.Kill(j.PID, syscall.SIGKILL)
			}
		}
	})
}

func fakeSwitch(d *Desk, name string, on bool) {
	d.T.Helper()
	path := filepath.Join(d.Home, ".fakeclaude", name)
	if !on {
		_ = os.Remove(path)
		return
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

func park(d *Desk, name string) (backgroundJob, Pane) {
	d.T.Helper()
	endBackground(d)
	_, p, ok := agentIn(d, name)
	if !ok {
		d.T.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	before := backgroundJobs(d)
	d.Keys(p.ID, "Left")
	var job backgroundJob
	d.Wait(name+" to move to the background", Timeout, func() bool {
		for _, j := range backgroundJobs(d) {
			if j.runs() && !slices.ContainsFunc(before, func(b backgroundJob) bool { return b.ID == j.ID }) {
				job = j
			}
		}
		return job.ID != ""
	})
	d.WaitText(p.ID, "describe a task for a new session")
	waitRecordConversation(d, name, job.SessionID)
	return job, p
}

func staysListed(d *Desk, pane, name, words string, within time.Duration) {
	d.T.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if row := rowOf(d.Screen(pane), name); !strings.Contains(row, words) {
			d.T.Fatalf("the row of %s is %q, want %q in it\n%s", name, row, words, d.Dump())
		}
	}
}

func resumes(d *Desk, name string, job backgroundJob, old Agent) {
	d.T.Helper()
	d.Wait(name+" to run in the conversation that went to the background", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != old.PID && a.SessionID == job.SessionID
	})
	if j := backgroundJobs(d); len(j) != 1 || j[0].runs() {
		d.T.Fatalf("the background session still runs beside the agent: %+v\n%s", j, d.Dump())
	}
	noCopies(d, name)
}

func pauseParked(d *Desk, pane, name string) {
	d.T.Helper()
	act(d, pane, name, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	confirm(d, pane, "Pause "+name+"?")
}

func TestAnAgentMovedToTheBackgroundKeepsItsRowAndPausesWhole(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, p := park(d, name)
	staysListed(d, pane, name, "idle", 8*time.Second)

	pauseParked(d, pane, name)
	waitRow(d, pane, name, "paused")
	if job.runs() {
		t.Fatalf("w left the background session %s running\n%s", job.ID, d.Dump())
	}
	for _, q := range d.Panes() {
		if q.ID == p.ID {
			t.Fatalf("w left the pane %s\n%s", p.ID, d.Dump())
		}
	}
	if !strings.Contains(d.Calls(), ":: stop "+job.ID) {
		t.Errorf("the background session was not ended with claude stop:\n%s", d.Calls())
	}

	selectRow(d, pane, name)
	d.Keys(pane, "w")
	resumes(d, name, job, old)
	waitRow(d, pane, name, "idle")
}

func TestAMovedAgentStaysListedWhenItsTerminalIsListedToo(t *testing.T) {
	d, pane := open(t)
	fakeSwitch(d, "parked-listed", true)
	name, old := ready(d, pane)
	job, _ := park(d, name)
	staysListed(d, pane, name, "idle", 5*time.Second)
	if n := strings.Count(listRows(d.Screen(pane)), "○ "+name); n != 1 {
		t.Errorf("%d rows name %s, want 1:\n%s", n, name, d.Screen(pane))
	}
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	resumes(d, name, job, old)
}

func TestNothingIsTypedIntoTheListOfAgents(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	job, p := park(d, name)

	selectRow(d, pane, name)
	d.Keys(pane, "r")
	time.Sleep(2 * time.Second)
	s := d.Screen(pane)
	if strings.Contains(s, "Reply to "+name) {
		d.Type(pane, "do not dispatch this")
		d.Keys(pane, "Enter")
		s = d.WaitText(pane, "nothing was typed")
	}
	if !strings.Contains(strings.Join(strings.Fields(s), " "), "list of agents; press Enter here") {
		t.Errorf("r does not say why it can't reach the conversation:\n%s", s)
	}
	if data, err := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "dispatched.log")); err == nil {
		t.Fatalf("a new background session was asked for: %s", data)
	}
	if strings.Contains(d.Screen(p.ID), "do not dispatch this") {
		t.Fatalf("the text went into the list of agents:\n%s", d.Screen(p.ID))
	}
	d.Keys(pane, "Escape")
	time.Sleep(time.Second)

	d.Keys(p.ID, "Enter")
	d.WaitScreen(p.ID, "the conversation in the pane", func(s string) bool { return !strings.Contains(s, "describe a task") })
	reply(d, pane, name, "back in the conversation")
	if data, _ := os.ReadFile(job.Transcript); !strings.Contains(string(data), "back in the conversation") {
		t.Errorf("the reply did not reach the background conversation:\n%s", data)
	}
}

func TestAMovedAgentGetsItsHeldMessage(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	job, p := park(d, name)
	d.Keys(p.ID, "Enter")
	d.WaitScreen(p.ID, "the conversation in the pane", func(s string) bool { return !strings.Contains(s, "describe a task") })
	_, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "for after the job")
	release()
	d.WaitText(pane, "Sent the held message to "+name)
	d.Wait("the held message in the background conversation", Timeout, func() bool {
		data, _ := os.ReadFile(job.Transcript)
		return strings.Contains(string(data), "ok: for after the job")
	})
}

func TestAStopClaudeRefusesLeavesBothAsTheyWere(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, _ := park(d, name)
	fakeSwitch(d, "stop-refuses", true)
	pauseParked(d, pane, name)
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	d.WaitScreen(pane, "the refusal", func(s string) bool { return strings.Contains(flat(s), "claude stop "+job.ID) })
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID || !job.runs() {
		t.Fatalf("a refused stop stopped something: agent %+v %v, background runs %v\n%s", a, ok, job.runs(), d.Dump())
	}
	staysListed(d, pane, name, "idle", 4*time.Second)

	fakeSwitch(d, "stop-refuses", false)
	pauseParked(d, pane, name)
	waitRow(d, pane, name, "paused")
	if job.runs() {
		t.Errorf("the background session still runs")
	}
}

func TestAMovedAgentWithoutItsTerminalIsNeverStartedTwice(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, p := park(d, name)
	d.Tmux("kill-pane", "-t", p.ID)
	waitRow(d, pane, name, "away")
	if !job.runs() {
		t.Fatal("the stand-in's background session ended with its terminal")
	}
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	d.WaitScreen(pane, "why w starts nothing", func(s string) bool {
		return strings.Contains(strings.Join(strings.Fields(s), " "), "claude stop "+job.ID)
	})
	time.Sleep(3 * time.Second)
	if a := d.Agents(); len(a) != 0 || !job.runs() {
		t.Fatalf("w started a second copy (%+v), or ended the first (%v)\n%s", a, job.runs(), d.Dump())
	}

	if err := syscall.Kill(job.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	resumes(d, name, job, old)
}

func TestAConversationBroughtBackFromTheBackgroundIsFollowed(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, p := park(d, name)
	d.Keys(p.ID, "Escape")
	d.Wait("the background session to end", Timeout, func() bool { return !job.runs() })
	reply(d, pane, name, "here again")
	waitRecordConversation(d, name, old.SessionID)
	staysListed(d, pane, name, "idle", 4*time.Second)
}

func TestCloseTakesAMovedAgentWhole(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, p := park(d, name)
	d.Keys(p.ID, "Enter")
	d.WaitScreen(p.ID, "the conversation in the pane", func(s string) bool { return !strings.Contains(s, "describe a task") })
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	d.WaitText(pane, "Closed "+name)
	d.Wait(name+" to run a new conversation", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != old.PID && a.SessionID != old.SessionID && a.SessionID != job.SessionID
	})
	if job.runs() {
		t.Errorf(":close left the background session %s running\n%s", job.ID, d.Dump())
	}
	if data, _ := os.ReadFile(job.Transcript); !strings.Contains(string(data), "/close") {
		t.Errorf("/close did not reach the conversation in the background:\n%s", data)
	}
	noCopies(d, name)
}

func TestABackgroundSessionOfThePersonStaysOffTheList(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	endBackground(d)
	dir := filepath.Join(d.Home, ".fakeclaude", "background")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"id": "0badcafe", "sessionId": "0badcafe-0000-4000-8000-000000000000", "name": "my-own-job", "cwd": d.Project, "kind": "background", "status": "idle", "state": "done"})
	if err := os.WriteFile(filepath.Join(dir, "0badcafe.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(d.bins.Dir, "claude"), "--background-session", "0badcafe")
	cmd.Dir, cmd.Env = d.Project, d.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	d.Wait("the person's own background session to run", Timeout, func() bool { j := backgroundJobs(d); return len(j) == 1 && j[0].runs() })
	time.Sleep(6 * time.Second)
	if s := d.Screen(pane); strings.Contains(s, "my-own-job") || rowOf(s, name) == "" {
		t.Errorf("the person's own background session is on the list:\n%s", s)
	}
}

func restartParked(d *Desk, pane, name string) {
	d.T.Helper()
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
}

func openInPane(d *Desk, p Pane) {
	d.T.Helper()
	d.Keys(p.ID, "Enter")
	d.WaitScreen(p.ID, "the conversation in the pane", func(s string) bool { return !strings.Contains(s, "describe a task") })
}

func tell(d *Desk, p Pane, text string) {
	d.T.Helper()
	d.Tmux("send-keys", "-t", p.ID, "-l", text)
	d.Tmux("send-keys", "-t", p.ID, "Enter")
}

func TestAnAgentBackFromTheBackgroundRestartsAndPausesWhileTheServiceRuns(t *testing.T) {
	d, pane := open(t)
	fakeSwitch(d, "parked-id-stays", true)
	name, old := ready(d, pane)
	job, p := park(d, name)
	d.Keys(p.ID, "Escape")
	d.Wait("the background session to end", Timeout, func() bool { return !job.runs() })
	reply(d, pane, name, "here again")
	waitRecordConversation(d, name, old.SessionID)
	appendTo(t, transcriptOf(d, old), `{"type":"system","content":"`+strings.Repeat("a", 300<<10)+`"}`+"\n")
	staysListed(d, pane, name, "idle", 6*time.Second)

	restartParked(d, pane, name)
	var now Agent
	d.Wait(name+" to run again in the conversation of its pane", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		now = a
		return ok && a.PID != old.PID && a.SessionID == old.SessionID
	})
	waitRow(d, pane, name, "idle")
	_, p, _ = agentIn(d, name)
	job, _ = park(d, name)
	d.Keys(p.ID, "Escape")
	d.Wait("the second background session to end", Timeout, func() bool { return !job.runs() })
	reply(d, pane, name, "and again")
	waitRecordConversation(d, name, now.SessionID)
	pauseParked(d, pane, name)
	waitRow(d, pane, name, "paused")
	if a := d.Agents(); len(a) != 0 {
		t.Errorf("w left %+v", a)
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestStoppingTheAgentThatStartedTheServiceLeavesTheOthers(t *testing.T) {
	d, pane := open(t)
	first, _ := ready(d, pane)
	second, _ := ready(d, pane)
	mine, _ := park(d, first)
	other, _ := park(d, second)

	pauseParked(d, pane, first)
	waitRow(d, pane, first, "paused")
	if mine.runs() || !other.runs() {
		t.Fatalf("after the pause of %s its own runs: %v, that of %s: %v\n%s", first, mine.runs(), second, other.runs(), d.Dump())
	}
	staysListed(d, pane, second, "idle", 6*time.Second)
	if !other.runs() {
		t.Fatalf("the background session of %s ended with %s\n%s", second, first, d.Dump())
	}
}

func TestAQuestionInWordsInTheBackgroundIsNoRequestForYou(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	job, p := park(d, name)
	openInPane(d, p)
	tell(d, p, "needs a permission")
	waitRow(d, pane, name, "asks")
	d.Keys(p.ID, "Escape")
	waitRow(d, pane, name, "idle")
	tell(d, p, "shall we go on?")
	waitRow(d, pane, name, "asked?")
	restartParked(d, pane, name)
	resumes(d, name, job, old)

	now, _, _ := agentIn(d, name)
	waitRow(d, pane, name, "asked?")
	job, p = park(d, name)
	openInPane(d, p)
	tell(d, p, "and now?")
	d.WaitText(pane, "ok: and now?")
	waitRow(d, pane, name, "asked?")
	selectRow(d, pane, name)
	question := "Close " + name + " (it asked you something)?"
	commandUntil(d, pane, "close", question)
	confirm(d, pane, question)
	d.WaitText(pane, "Closed "+name)
	d.Wait(name+" to run a new conversation", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != now.PID && a.SessionID != now.SessionID && a.SessionID != job.SessionID
	})
	if job.runs() {
		t.Errorf(":close left the background session running")
	}
}

func TestAConversationRunningInBothPlacesIsShownAndNotStopped(t *testing.T) {
	d, pane := open(t)
	fakeSwitch(d, "parked-id-stays", true)
	fakeSwitch(d, "copy-stays", true)
	name, old := ready(d, pane)
	job, p := park(d, name)
	d.Keys(p.ID, "Escape")
	d.WaitScreen(p.ID, "the conversation in the pane", func(s string) bool { return !strings.Contains(s, "describe a task") })
	tell(d, p, "here again")
	waitRecordConversation(d, name, old.SessionID)
	selectRow(d, pane, name)
	d.WaitText(pane, "also in the background: claude stop "+job.ID)
	d.Keys(pane, "w")
	d.WaitScreen(pane, "why w stops nothing", func(s string) bool {
		return strings.Contains(strings.Join(strings.Fields(s), " "), "claude stop "+job.ID)
	})
	time.Sleep(2 * time.Second)
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID || !job.runs() {
		t.Fatalf("w stopped one of the two: agent %+v %v, background %v\n%s", a, ok, job.runs(), d.Dump())
	}
	if err := syscall.Kill(job.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.WaitScreen(pane, "the copy to be gone from the row", func(s string) bool { return !strings.Contains(listRows(s), "also in the background") })
	pauseParked(d, pane, name)
	waitRow(d, pane, name, "paused")
}

func TestAnAgentInAnotherConversationAfterItsReturnIsAtHome(t *testing.T) {
	for what, line := range map[string]string{"clear": "/clear", "compact": "/compact", "resume": "/resume 55555555-0000-4000-8000-000000000005"} {
		t.Run(what, func(t *testing.T) { atHomeAfter(t, line) })
	}
}

func atHomeAfter(t *testing.T, line string) {
	d, pane := open(t)
	fakeSwitch(d, "parked-id-stays", true)
	name, old := ready(d, pane)
	if _, to, resumed := strings.Cut(line, " "); resumed {
		path := filepath.Join(filepath.Dir(transcriptOf(d, old)), to+".jsonl")
		if err := os.WriteFile(path, []byte(`{"type":"user","sessionId":"`+to+`","message":{"role":"user","content":"an older one"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	job, p := park(d, name)
	d.Keys(p.ID, "Escape")
	d.Wait("the background session to end", Timeout, func() bool { return !job.runs() })
	reply(d, pane, name, "here again")
	tell(d, p, line)
	var now Agent
	d.Wait("another conversation in the pane", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		now = a
		return ok && a.SessionID != old.SessionID
	})
	if now.PID != old.PID || now.SessionID == job.SessionID {
		t.Fatalf("the pane runs %+v", now)
	}
	waitRecordConversation(d, name, now.SessionID)
	staysListed(d, pane, name, "idle", 3*time.Second)
	_, release := keepBusy(d, pane, name)
	staysListed(d, pane, name, "work", 5*time.Second)
	release()
	waitRow(d, pane, name, "idle")

	restartParked(d, pane, name)
	d.Wait(name+" to run again in the conversation of its pane", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != now.PID && a.SessionID == now.SessionID
	})
	waitRow(d, pane, name, "idle")
	now, _, _ = agentIn(d, name)

	job, _ = park(d, name)
	staysListed(d, pane, name, "idle", 3*time.Second)
	pauseParked(d, pane, name)
	waitRow(d, pane, name, "paused")
	if job.runs() {
		t.Fatalf("w left the second background session running\n%s", d.Dump())
	}
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	d.Wait(name+" to run in its second background conversation", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != now.PID && a.SessionID == job.SessionID
	})
	noCopies(d, name)
}
