package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
)

type remoteNotifyScene struct {
	*guardScene
	log    string
	sts    []machines.Status
	alerts func() []string
}

func newRemoteNotifyScene(t *testing.T) *remoteNotifyScene {
	t.Helper()
	g := newGuardScene(t, false)
	n, log, _ := fakeNotifier(t)
	g.m.EnableNotify(n)
	r := &remoteNotifyScene{guardScene: g, log: log}
	r.alerts = func() []string { return scriptsSeen(t, log) }
	r.set(r.studio(connectedPhase, "working"))
	g.m.remoteStatuses = func() []machines.Status { return r.sts }
	withStatuses(g.m, r.sts...)
	r.tick()
	return r
}

const connectedPhase = machines.Connected

func (r *remoteNotifyScene) studio(phase machines.Phase, alphaState string) machines.Status {
	rows := studioRows(r.a.Name)
	for i := range rows {
		if rows[i].ID == "claude:a" {
			rows[i].State, rows[i].Warn = alphaState, alphaState == "needs you"
		}
	}
	st := connectedTo("studio", rows...)
	st.Phase = phase
	return st
}

func (r *remoteNotifyScene) set(sts ...machines.Status) {
	r.sts = sts
	withStatuses(r.m, sts...)
}

func (r *remoteNotifyScene) tick() {
	_, cmd := r.m.Update(windowSize(140, 40))
	runAll(cmd)
}

func TestARemoteAgentThatStartsNeedingYouNotifiesNamingTheMachine(t *testing.T) {
	r := newRemoteNotifyScene(t)
	if len(r.alerts()) != 0 {
		t.Fatalf("the first report made noise: %v", r.alerts())
	}
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	want := []string{script("alpha needs you on studio")}
	if got := r.alerts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v, want %v", got, want)
	}
	for i := 0; i < 3; i++ {
		r.tick()
	}
	if got := r.alerts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("one transition fired more than once: %v", got)
	}
}

func TestARemoteAgentNotConnectedOrStaleFiresNothingAndNothingOldOnReconnect(t *testing.T) {
	r := newRemoteNotifyScene(t)
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	if len(r.alerts()) != 1 {
		t.Fatalf("setup: %v", r.alerts())
	}
	for _, phase := range []machines.Phase{machines.Stale, machines.Connecting, machines.Unreachable} {
		r.set(r.studio(phase, "needs you"))
		r.tick()
	}
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	r.tick()
	if got := r.alerts(); len(got) != 1 {
		t.Fatalf("a reconnect fired an old notification again: %v", got)
	}
}

func TestARemoteWaitThatBeganWhileStaleFiresOnceWhenItIsBack(t *testing.T) {
	r := newRemoteNotifyScene(t)
	r.set(r.studio(machines.Stale, "needs you"))
	r.tick()
	if len(r.alerts()) != 0 {
		t.Fatalf("a stale report fired: %v", r.alerts())
	}
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	r.tick()
	if got := r.alerts(); !reflect.DeepEqual(got, []string{script("alpha needs you on studio")}) {
		t.Fatalf("notifications = %v", got)
	}
}

func TestARemoteAgentFollowsTheMuteAndTheSwitch(t *testing.T) {
	r := newRemoteNotifyScene(t)
	if _, err := r.ws.SetMuted("alpha", true); err != nil {
		t.Fatal(err)
	}
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	if len(r.alerts()) != 0 {
		t.Fatalf("a muted agent notified: %v", r.alerts())
	}
	if _, err := r.ws.SetMuted("alpha", false); err != nil {
		t.Fatal(err)
	}
	r.set(r.studio(machines.Connected, "working"))
	r.tick()
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	if len(r.alerts()) != 1 {
		t.Fatalf("an unmuted agent did not notify: %v", r.alerts())
	}
}

func TestARemoteAgentNeedingYouIsInTheInboxMarkedWithItsMachine(t *testing.T) {
	r := newRemoteNotifyScene(t)
	r.set(r.studio(machines.Connected, "needs you"))
	items := r.m.inboxItems()
	var got []string
	for _, it := range items {
		if it.Machine != "" {
			got = append(got, it.Machine+"/"+it.Title+"/"+it.RowKey)
		}
	}
	if want := []string{"studio/alpha/remote:studio:claude:a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("remote items = %v, want %v", got, want)
	}
	tabFeed(r.m)
	if screen := ansi.Strip(r.m.View()); !strings.Contains(screen, "alpha on studio") {
		t.Fatalf("the inbox does not name the machine:\n%s", screen)
	}
}

func TestAStaleMachineHasNothingInTheInbox(t *testing.T) {
	r := newRemoteNotifyScene(t)
	r.set(r.studio(machines.Stale, "needs you"))
	for _, it := range r.m.inboxItems() {
		if it.Machine != "" {
			t.Fatalf("a stale machine's agent is in the inbox: %+v", it)
		}
	}
}

func TestEnterOnARemoteInboxItemOpensItThroughTheRemotePath(t *testing.T) {
	r := newRemoteNotifyScene(t)
	r.set(r.studio(machines.Connected, "needs you"))
	tabFeed(r.m)
	r.m.inbox.Point("agent:remote:studio:claude:a")
	tmuxBefore, sideBefore := len(r.tmuxCalls(t)), len(r.side.calls)
	_, cmd := r.m.Update(keyOf("enter"))
	settleKey(r.m, cmd, 0)
	if got := r.side.calls[sideBefore:]; len(got) == 0 || got[0] != "toggle-viewer %901" {
		t.Fatalf("Enter did not open the remote viewer: %v", got)
	}
	for _, c := range r.side.calls[sideBefore:] {
		if strings.HasPrefix(c, "toggle {") {
			t.Fatalf("a local show was made for a remote item: %v", r.side.calls[sideBefore:])
		}
	}
	for _, c := range r.tmuxCalls(t)[tmuxBefore:] {
		if len(c) == 0 || c[0] != "list-keys" {
			t.Fatalf("a local tmux call was made for a remote item: %v", c)
		}
	}
}

func TestRKeyOnARemoteInboxItemOpensTheRemoteReplyBox(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	})
	r.m.letterHold = true
	r.set(r.studio(machines.Connected, "needs you"))
	tabFeed(r.m)
	r.m.inbox.Point("agent:remote:studio:claude:a")
	move := keyClock(r.m)
	pressAt(r.m, "r")
	if r.m.remote.mode != remoteReply || r.m.notice == "That works on studio itself." {
		t.Fatalf("r: mode %v, notice %q", r.m.remote.mode, r.m.notice)
	}
	if r.m.replyHeld.on {
		t.Fatalf("r started the state that ignores the next keys: %q", r.m.notice)
	}
	pressAt(r.m, "x")
	if got := r.m.remote.area().Value(); got != "x" {
		t.Fatalf("the key after r was not typed into the box: %q", got)
	}
	move(time.Second)
	walkReset(r.m)
	pressAt(r.m, "esc")
	if r.m.remote.open() || !r.m.inbox.Open || len(stub.sent()) != 0 {
		t.Errorf("Esc: box open %v, inbox open %v, %d requests", r.m.remote.open(), r.m.inbox.Open, len(stub.sent()))
	}
}

func TestReplyAndAnswerKeysOnARemoteInboxItemGoToThatMachine(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Said: "alpha is not asking a numbered question"}, nil
	})
	r.set(r.studio(machines.Connected, "needs you"))
	tabFeed(r.m)
	r.m.inbox.Point("agent:remote:studio:claude:a")
	for _, key := range []string{"r", "A"} {
		tmuxBefore, sideBefore, homeBefore := len(r.tmuxCalls(t)), len(r.side.calls), homeState(t, r.home)
		r.m.notice = ""
		_, cmd := r.m.Update(keyOf(key))
		settleKey(r.m, cmd, 0)
		if r.m.notice == "That works on studio itself." {
			t.Errorf("%s was refused", key)
		}
		if len(r.tmuxCalls(t)) != tmuxBefore || touchesLocal(nil, r.side.calls[sideBefore:]) || homeState(t, r.home) != homeBefore {
			t.Errorf("%s did something here for a remote item", key)
		}
		for _, c := range r.side.calls[sideBefore:] {
			if strings.HasPrefix(c, "toggle") {
				t.Errorf("%s asked for a show: %q", key, c)
			}
		}
		if key == "r" {
			if r.m.remote.mode != remoteReply {
				t.Errorf("r opened no reply box: notice %q", r.m.notice)
			}
			_, cmd = r.m.Update(keyOf("esc"))
			settleKey(r.m, cmd, 0)
		}
	}
	calls := stub.sent()
	if len(calls) != 1 || calls[0].req.Act != machines.ActPrompt || calls[0].req.ID != "claude:a" || calls[0].machine.Name != "studio" {
		t.Fatalf("the requests: %+v", calls)
	}
	if r.m.notice != "On studio: alpha is not asking a numbered question" {
		t.Errorf("A said %q", r.m.notice)
	}
	if !r.m.inbox.Open {
		t.Error("the key closed the inbox")
	}
}
