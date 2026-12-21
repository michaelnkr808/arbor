package workspace

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestMailWaitsBesideTheHeldMessagesAndKeepsTheFileUntilBothAreGone(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now().UTC()
	m := MailMessage{ID: NewHeldID(), Project: "p1", To: "cx", From: "boss", Text: "run the tests", At: now, Pane: "%3", PanePID: 4242}
	if err := w.PostMail(m); err != nil {
		t.Fatal(err)
	}
	held := HeldMessage{ID: NewHeldID(), State: HeldWaiting, Project: "p1", Agent: "ag", Program: "claude", Pane: "%7", PID: 4242, Text: "mine", At: now}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { all[HeldKey("p1", "ag")] = held }); err != nil {
		t.Fatal(err)
	}
	all, mail, problem := w.LoadHeldMail()
	if problem != "" || len(all) != 1 || len(mail) != 1 || mail[0] != m {
		t.Fatalf("held %+v mail %+v problem %q", all, mail, problem)
	}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { clear(all) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.HeldPath()); err != nil {
		t.Fatalf("the file went with mail still in it: %v", err)
	}
	if _, err := w.ChangeHeldMail(func(_ map[string]HeldMessage, mail *[]MailMessage) { *mail = nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.HeldPath()); !os.IsNotExist(err) {
		t.Errorf("the file stayed with nothing in it: %v", err)
	}
}

func TestMailThatDoesNotLookLikeArborsIsRefusedOrLeftOut(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now().UTC()
	for _, m := range []MailMessage{
		{ID: "x", Project: "p1", To: "cx", From: "boss", Text: "hi", At: now, Pane: "%3", PanePID: 4242},
		{ID: NewHeldID(), Project: "p1", To: "c/x", From: "boss", Text: "hi", At: now, Pane: "%3", PanePID: 4242},
		{ID: NewHeldID(), Project: "p1", To: "cx", From: "", Text: "hi", At: now, Pane: "%3", PanePID: 4242},
		{ID: NewHeldID(), Project: "p1", To: "cx", From: "boss", Text: "  ", At: now, Pane: "%3", PanePID: 4242},
		{ID: NewHeldID(), Project: "p1", To: "cx", From: "bo\x1bss", Text: "hi", At: now, Pane: "%3", PanePID: 4242},
		{ID: NewHeldID(), Project: "p1", To: "cx", From: "boss", Text: "hi", At: now.Add(time.Hour), Pane: "%3", PanePID: 4242},
	} {
		if err := w.PostMail(m); err == nil {
			t.Errorf("kept %+v", m)
		}
	}
	text := `{"held":{},"mail":[{"id":"0123456789abcdef","project":"p1","to":"cx","from":"boss","text":"ok","pane":"%3","pane_pid":4242,"at":"` + now.Format(time.RFC3339Nano) + `"},{"id":"bad","project":"p1","to":"cx","from":"boss","text":"no","at":"` + now.Format(time.RFC3339Nano) + `"}]}`
	if err := os.WriteFile(w.HeldPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_, mail, problem := w.LoadHeldMail()
	if problem != "" || len(mail) != 1 || mail[0].Text != "ok" {
		t.Errorf("mail %+v problem %q", mail, problem)
	}
}

func TestTeamLineOfAnAgentReachedByArborSend(t *testing.T) {
	members := []TeamMember{{Name: "cx", Line: "Runs the tests.", Position: PositionSpecialist, Send: true}, {Name: "boss", Message: "boss-1", Line: "Leads.", Position: PositionLead}}
	text := RenderTeam("web", members)
	if !strings.Contains(text, "- cx [specialist] (arbor send cx): Runs the tests.\n") || !strings.Contains(text, "- boss [lead] (message it as boss-1): Leads.\n") {
		t.Errorf("team file:\n%s", text)
	}
	if got := ParseTeamEdit(strings.Replace(text, "(arbor send cx): Runs the tests.", "(arbor send cx): Mine now.", 1), members); got["cx"] != "Mine now." || got["boss"] != "Leads." {
		t.Errorf("parsed %q", got)
	}
	if lines := TeamLines("/t.md", "cx"); !strings.Contains(lines, "arbor send NAME") {
		t.Errorf("team lines %q", lines)
	}
}

func TestMailFullOfEscapedCharactersNeverPushesTheHeldFileOverItsCap(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now().UTC()
	mine := HeldMessage{ID: NewHeldID(), State: HeldWaiting, Project: "p1", Agent: "ag", Program: "claude", Pane: "%7", PID: 4242, Text: "mine", At: now}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { all[HeldKey("p1", "ag")] = mine }); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("<", 9800)
	refused := 0
	for i := 0; i < 20; i++ {
		to := []string{"a", "b"}[i%2]
		err := w.PostMail(MailMessage{ID: NewHeldID(), Project: "p1", To: to, From: "boss", Text: text, At: now, Pane: "%3", PanePID: 4242})
		if err != nil {
			refused++
			if !strings.Contains(err.Error(), "mailbox") {
				t.Errorf("send %d refused with %q", i, err)
			}
		}
	}
	all, mail, problem := w.LoadHeldMail()
	if problem != "" || all[HeldKey("p1", "ag")].Text != "mine" || len(mail)+refused != 20 {
		t.Fatalf("problem %q, held %d, mail %d, refused %d", problem, len(all), len(mail), refused)
	}
	if info, err := os.Stat(w.HeldPath()); err != nil || info.Size() > maxHeldFile {
		t.Errorf("file %v %v", info, err)
	}
	if data, _ := os.ReadFile(w.HeldPath()); strings.Contains(string(data), "\\u003c") {
		t.Error("the file escapes <")
	}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { delete(all, HeldKey("p1", "ag")) }); err != nil {
		t.Errorf("the person's own held message can't be changed: %v", err)
	}
}
