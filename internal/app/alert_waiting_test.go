package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func screenFile(t *testing.T, path ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{".."}, path...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type waitingProgram struct {
	id, asking, resting string
}

func waitingPrograms(t *testing.T) []waitingProgram {
	return []waitingProgram{
		{programs.IDClaudeCode, "", ""},
		{programs.IDCodex, approvalScreen, idleScreen},
		{programs.IDOpenCode, ocAppPermission, ocAppIdle},
		{programs.IDGrok, screenFile(t, "tmuxdesk", "testdata", "grok", "trust-question.txt"), screenFile(t, "tmuxdesk", "testdata", "grok", "idle-empty.txt")},
		{programs.IDAntigravity, screenFile(t, "agentsview", "testdata", "antigravity", "01-start.txt"), agyIdle},
		{programs.IDMuse, screenFile(t, "tmuxdesk", "testdata", "muse", "trust-120.txt"), museIdle},
	}
}

func (d *notifyDesk) showWaiting(t *testing.T, p waitingProgram, asking bool, created string) {
	t.Helper()
	k := programs.ByID(p.id)
	if k.IsClaudeCode() {
		d.hostInTmux("ag", 400, 500)
		if asking {
			d.listing(blockedInteractive("i0000001", d.a.Path, 500))
		} else {
			d.listing(interactive("i0000001", "x", d.a.Path, 500, "working", "busy"))
		}
		return
	}
	d.setSessions("ag")
	d.setPanes("ag\t%5\t" + k.Process() + "\t" + d.a.Path + "\t" + created + "\t/usr/bin/env -u A /opt/bin/" + k.Program)
	d.listing()
	setCapture(t, map[bool]string{true: p.asking, false: p.resting}[asking])
}

func reopened(t *testing.T, d *notifyDesk) {
	t.Helper()
	d.m.Shutdown()
	procgroup.ReopenForTest()
	d.m = openModel(t, d.ws, d.a, d.userHome)
	send(d.m, tea.WindowSizeMsg{Width: 140, Height: 30})
	d.m.EnableClaude(d.client())
	d.m.agents.Inner().PollEvery = time.Millisecond
	d.m.EnableDesk(d.desk)
	n, log, bell := fakeNotifier(t)
	d.log, d.bell = log, bell
	d.m.EnableNotify(n)
	d.m.agents.Notify().Now = func() time.Time { return d.now }
	d.m.agents.Notify().StartedAt = d.now.Add(-time.Hour)
}

func TestAnAgentAlreadyWaitingWhenFirstSeenAlertsOnce(t *testing.T) {
	for _, p := range waitingPrograms(t) {
		t.Run(p.id, func(t *testing.T) {
			d := newNotifyDesk(t)
			d.showWaiting(t, p, true, "1700000000")
			for i := 0; i < 5; i++ {
				d.pollAndSend(t)
			}
			want := []string{script("ag needs you")}
			if got := d.alerts(t); !reflect.DeepEqual(got, want) {
				t.Fatalf("alerts %v, want %v", got, want)
			}

			reopened(t, d)
			for i := 0; i < 3; i++ {
				d.pollAndSend(t)
			}
			if got := rowNames(d.m); !contains(got, "ag | needs you") {
				t.Fatalf("the reopened Arbor does not show it waiting: %v", got)
			}
			if got := d.alerts(t); len(got) != 0 {
				t.Errorf("a reopened Arbor told of the same wait again: %v", got)
			}

			d.showWaiting(t, p, false, "1700000000")
			for i := 0; i < 5; i++ {
				d.pollAndSend(t)
			}
			reopened(t, d)
			d.showWaiting(t, p, true, "1700000000")
			for i := 0; i < 3; i++ {
				d.pollAndSend(t)
			}
			if got := d.alerts(t); !reflect.DeepEqual(got, want) {
				t.Errorf("a new wait after an answered one: %v, want %v", got, want)
			}
		})
	}
}

func TestAnotherAgentInASessionOfTheSameNameAlertsForItself(t *testing.T) {
	for _, p := range waitingPrograms(t)[1:] {
		d := newNotifyDesk(t)
		d.showWaiting(t, p, true, "1700000000")
		d.pollAndSend(t)
		d.pollAndSend(t)
		reopened(t, d)
		d.showWaiting(t, p, true, "1700009999")
		d.pollAndSend(t)
		d.pollAndSend(t)
		if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("ag needs you")}) {
			t.Errorf("%s: %v", p.id, got)
		}
	}
}

func TestAWaitFromTheQuietStartIsToldOnceItEnds(t *testing.T) {
	d := newNotifyDesk(t)
	d.m.agents.Notify().StartedAt = d.now.Add(-9 * time.Second)
	d.showWaiting(t, waitingPrograms(t)[0], true, "")
	d.pollAndSend(t)
	if got := d.alerts(t); len(got) != 0 {
		t.Fatalf("noise in the first 10 seconds: %v", got)
	}
	d.now = d.now.Add(2 * time.Second)
	d.pollAndSend(t)
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("ag needs you")}) {
		t.Errorf("alerts %v", got)
	}
}

func TestAMutedAgentAlreadyWaitingStaysQuiet(t *testing.T) {
	d := newNotifyDesk(t)
	if _, err := d.m.ws.SetMuted("ag", true); err != nil {
		t.Fatal(err)
	}
	d.showWaiting(t, waitingPrograms(t)[0], true, "")
	d.pollAndSend(t)
	d.pollAndSend(t)
	if got := d.alerts(t); len(got) != 0 {
		t.Errorf("a muted agent alerted: %v", got)
	}
}

func TestWhatWasToldIsKeptPrivateAndNamesNoReason(t *testing.T) {
	d := newNotifyDesk(t)
	d.showWaiting(t, waitingPrograms(t)[0], true, "")
	d.pollAndSend(t)
	d.pollAndSend(t)
	info, err := os.Stat(filepath.Join(d.m.ws.Home(), workspace.AlertedFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v %v", info, err)
	}
	kept, err := d.m.ws.Alerted()
	if err != nil || len(kept) != 1 {
		t.Errorf("kept %v, %v", kept, err)
	}
}

func TestSeveralAgentsAlreadyWaitingAreToldInOneAlert(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"ada", "bo"}, "2 agents need you: ada, bo"},
		{[]string{"ada", "bo", "cy", "di", "eve"}, "5 agents need you: ada, bo and 3 more"},
	} {
		d := newNotifyDesk(t)
		if _, err := d.m.ws.SetMuted("zed", true); err != nil {
			t.Fatal(err)
		}
		var all []fakeSession
		for i, name := range append(c.names, "zed") {
			d.hostInTmux(name, 400+10*i, 500+10*i)
			all = append(all, blockedInteractive("i000000"+strconv.Itoa(i+1), d.a.Path, 500+10*i))
		}
		d.listing(all...)
		for i := 0; i < 4; i++ {
			d.pollAndSend(t)
		}
		if got := d.alerts(t); !reflect.DeepEqual(got, []string{script(c.want)}) {
			t.Errorf("alerts %v, want %q", got, c.want)
		}
	}
}
