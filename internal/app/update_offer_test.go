package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

type updateEnv struct {
	t   *testing.T
	m   *Model
	r   *testkit.Release
	src *selfupdate.Updater
	now time.Time
	bin string
}

func newUpdateEnv(t *testing.T, width int) *updateEnv {
	t.Helper()
	r := testkit.NewRelease(t, "0.2.0", []byte(testkit.ReleaseScript("0.2.0")))
	bin := filepath.Join(t.TempDir(), "arbor")
	if err := os.WriteFile(bin, []byte(testkit.ReleaseScript("0.1.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	src := selfupdate.New(selfupdate.Detect("0.1.0", selfupdate.Mark, "0.1.0", false, bin), t.TempDir())
	src.From, src.Client = r.Server.URL, r.Server.Client()
	e := &updateEnv{t: t, m: newHomeEnv(t, true, keys.DefaultSettings()).m, r: r, src: src, now: time.Now(), bin: bin}
	e.m.one.now = func() time.Time { return e.now }
	src.Now = func() time.Time { return e.now }
	e.m.EnableUpdates(src)
	send(e.m, tea.WindowSizeMsg{Width: width, Height: 40})
	e.m.openOverlay(ovHome)
	return e
}

func (e *updateEnv) tick() {
	e.t.Helper()
	feed(e.m, e.m.updateTick(e.now))
}

func (e *updateEnv) screen() string { return ansi.Strip(e.m.View()) }

func (e *updateEnv) shows(want string) {
	e.t.Helper()
	if s := e.screen(); !strings.Contains(strings.Join(strings.Fields(s), " "), want) {
		e.t.Fatalf("no %q on screen:\n%s", want, s)
	}
}

func (e *updateEnv) hides(what string) {
	e.t.Helper()
	if s := e.screen(); strings.Contains(s, what) {
		e.t.Fatalf("%q on screen:\n%s", what, s)
	}
}

func (e *updateEnv) wait() {
	send(e.m, tea.WindowSizeMsg{Width: e.m.width, Height: e.m.height})
	e.m.View()
	e.now = e.now.Add(time.Second)
}

func (e *updateEnv) key(k string) tea.Cmd {
	e.t.Helper()
	return pressCmd(e.m, k)
}

func (e *updateEnv) installed(version string) {
	e.t.Helper()
	got, err := os.ReadFile(e.bin)
	if err != nil || string(got) != testkit.ReleaseScript(version) {
		e.t.Errorf("the arbor file is %q, %v, want %s", got, err, version)
	}
}

const offerLine = "Arbor 0.2.0 is out. y update, n skip. github.com/michaelnkr808/arbor/releases"

func TestHomeOffersANewArborAndYUpdatesAndReopens(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.hides("is out")
	e.tick()
	e.shows(offerLine)
	e.wait()
	cmd := e.key("y")
	e.shows("Getting Arbor 0.2.0. Ctrl+C stops it")
	next := feed(e.m, cmd)
	e.installed("0.2.0")
	if !e.m.Reopen() || len(next) != 1 || !isQuit(next[0]) {
		t.Errorf("reopen %v, notice %q", e.m.Reopen(), e.m.notice)
	}
}

func TestAnAnswerBeforeTheOfferShowsDoesNotCount(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.key("y")
	feed(e.m, e.m.updateTick(e.now))
	for _, k := range []string{"y", "n"} {
		if cmd := e.key(k); cmd != nil {
			t.Errorf("%s was taken before the offer was drawn", k)
		}
	}
	e.now = e.now.Add(100 * time.Millisecond)
	if e.key("y"); e.m.home.update.getting != "" {
		t.Error("y counted a moment after the offer came")
	}
	e.installed("0.1.0")
	e.wait()
	e.shows(offerLine)
	send(e.m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
	if e.m.home.update.getting != "" {
		t.Error("a pasted y counted")
	}
}

func TestSkippingAVersionLastsAndUpdateBringsItBack(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.wait()
	feed(e.m, e.key("n"))
	e.shows("Arbor 0.2.0 is skipped; :update brings it back")
	e.hides("is out")
	e.now = e.now.Add(25 * time.Hour)
	e.tick()
	e.hides("is out")
	feed(e.m, e.m.updateCommand())
	e.shows(offerLine)
	feed(e.m, e.key("esc"))
	e.m.openOverlay(ovHome)
	e.shows(offerLine)
}

func TestTheUpdateSettingOffStopsTheLookAndTheOffer(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.m.keys.Settings.UpdateLookOff = true
	e.tick()
	if n := len(e.r.Requests()); n != 0 {
		t.Errorf("%d requests with the setting off", n)
	}
	e.hides("is out")
	feed(e.m, e.m.updateCommand())
	e.shows(offerLine)
	if n := len(e.r.Requests()); n != 1 {
		t.Errorf("%d requests by hand", n)
	}
	e = newUpdateEnv(t, 120)
	e.tick()
	e.shows(offerLine)
	e.m.keys.Settings.UpdateLookOff = true
	e.hides("is out")
}

func TestAnOpenArborLooksOnceADayAndSaysSoOnce(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.r.Set(func(r *testkit.Release) { r.Latest = "0.1.0" })
	e.key("esc")
	for range 50 {
		e.tick()
		e.now = e.now.Add(5 * time.Second)
	}
	if n := len(e.r.Requests()); n != 1 {
		t.Fatalf("%d requests, want one", n)
	}
	e.r.Set(func(r *testkit.Release) { r.Latest = "0.2.0" })
	e.m.notice = ""
	e.now = e.now.Add(24 * time.Hour)
	e.tick()
	e.m.notice = "something else"
	e.tick()
	if e.m.notice != "something else" {
		t.Errorf("it took another notice's place: %q", e.m.notice)
	}
	e.m.notice = ""
	e.tick()
	if e.m.notice != "Arbor 0.2.0 is out: Home (~) offers it" {
		t.Errorf("notice %q", e.m.notice)
	}
	e.m.notice = ""
	e.now = e.now.Add(48 * time.Hour)
	e.tick()
	e.tick()
	if e.m.notice != "" {
		t.Errorf("said again: %q", e.m.notice)
	}
	if n := len(e.r.Requests()); n != 3 {
		t.Errorf("%d requests, want one a day", n)
	}
	e.m.openOverlay(ovHome)
	e.shows(offerLine)
}

func TestALookThatFailsSaysNothingByItself(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.r.Set(func(r *testkit.Release) { r.Status = http.StatusServiceUnavailable })
	e.tick()
	if e.m.notice != "" {
		t.Errorf("notice %q", e.m.notice)
	}
	feed(e.m, e.m.updateCommand())
	e.shows("GitHub did not say which Arbor is newest")
	e.r.Set(func(r *testkit.Release) { r.Status, r.Latest = http.StatusFound, "0.1.0" })
	feed(e.m, e.m.updateCommand())
	e.shows("Arbor 0.1.0 is the newest version")
}

func TestAnUpdateThatFailsSaysSoInOneLineAndOffersAgain(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.r.Set(func(r *testkit.Release) { r.Files[testkit.ReleaseArchive()] = []byte("x") })
	e.wait()
	feed(e.m, e.key("y"))
	if want := "Arbor was not updated: the download does not match its checksum, so it was thrown away. 0.1.0 stays as it was"; e.m.notice != want {
		t.Errorf("notice %q", e.m.notice)
	}
	e.installed("0.1.0")
	e.shows(offerLine)
	if e.m.Reopen() {
		t.Error("it reopens")
	}
}

func TestCtrlCStopsTheDownloadAndNotArbor(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.r.Set(func(r *testkit.Release) { r.Hold[testkit.ReleaseArchive()] = true })
	e.wait()
	cmd := e.key("y")
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	stop := tea.KeyMsg{Type: tea.KeyCtrlC}
	if _, c := e.m.Update(stop); isQuit(c) {
		t.Fatal("Ctrl+C quit Arbor")
	}
	select {
	case msg := <-got:
		send(e.m, msg)
	case <-time.After(20 * time.Second):
		t.Fatal("the download did not stop")
	}
	if e.m.notice != "Stopped. Arbor 0.1.0 stays as it was" {
		t.Errorf("notice %q", e.m.notice)
	}
	e.installed("0.1.0")
	if _, c := e.m.Update(stop); !isQuit(c) {
		t.Error("the next Ctrl+C does not quit")
	}
}

func TestQuittingStopsADownloadFirst(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.r.Set(func(r *testkit.Release) { r.Hold[testkit.ReleaseArchive()] = true })
	e.wait()
	cmd := e.key("y")
	go cmd()
	e.m.updateShutdown()
	if left, err := os.ReadDir(filepath.Dir(e.bin)); err != nil || len(left) != 1 {
		t.Errorf("left beside arbor: %v, %v", left, err)
	}
	e.installed("0.1.0")
}

func TestArborReopensByItselfOnlyWhenNothingHappenedSinceY(t *testing.T) {
	for what, do := range map[string]func(e *updateEnv){
		"a key since":    func(e *updateEnv) { e.key("j") },
		"away from Home": func(e *updateEnv) { e.key("esc") },
	} {
		t.Run(what, func(t *testing.T) {
			e := newUpdateEnv(t, 120)
			e.tick()
			e.wait()
			cmd := e.key("y")
			do(e)
			feed(e.m, cmd)
			e.installed("0.2.0")
			if e.m.Reopen() {
				t.Fatal("it reopened by itself")
			}
			if e.m.one.overlay != ovHome {
				e.shows("Arbor 0.2.0 is in place: ~, then y, reopens Arbor with it")
				e.m.openOverlay(ovHome)
			}
			e.shows("Arbor 0.2.0 is in place. y reopens Arbor with it, n leaves that for later")
			e.wait()
			e.key("n")
			e.shows("Arbor 0.2.0 runs the next time you open Arbor")
			e.hides("y reopens")
			feed(e.m, e.m.updateCommand())
			e.shows("y reopens Arbor with it")
			e.wait()
			if cmd := e.key("y"); !e.m.Reopen() || !isQuit(cmd) {
				t.Errorf("y did not reopen: %q", e.m.notice)
			}
		})
	}
}

func TestOtherInstallsGetACommandAndNothingRuns(t *testing.T) {
	for _, c := range []struct {
		kind    selfupdate.Kind
		command string
	}{
		{selfupdate.Homebrew, "brew upgrade arbor"},
		{selfupdate.GoInstall, "go install github.com/michaelnkr808/arbor/cmd/arbor@latest"},
		{selfupdate.Other, ""},
	} {
		e := newUpdateEnv(t, 80)
		e.src.Install.Kind = c.kind
		e.tick()
		e.shows("Arbor 0.2.0 is out. n skip. github.com/michaelnkr808/arbor/releases")
		if c.command != "" {
			e.shows("To update: " + c.command)
		} else {
			e.hides("To update")
		}
		e.wait()
		if cmd := e.key("y"); cmd != nil || e.m.home.update.getting != "" {
			t.Errorf("%v: y did something", c.kind)
		}
		if !strings.Contains(e.m.notice, c.command) || !strings.Contains(e.m.notice, "quit Arbor and open it again") {
			t.Errorf("%v: notice %q", c.kind, e.m.notice)
		}
		e.installed("0.1.0")
	}
}

func TestUpdateSaysWhyItCanNot(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.src.Off = "Not in this home"
	e.tick()
	e.m.updateCommand()
	if e.m.notice != "Not in this home" {
		t.Errorf("notice %q", e.m.notice)
	}
	e.m.EnableUpdates(nil)
	e.tick()
	e.m.updateCommand()
	if !strings.Contains(e.m.notice, "built from source") {
		t.Errorf("notice %q", e.m.notice)
	}
	if n := len(e.r.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

func TestTheUpdateLinesFitANarrowWindow(t *testing.T) {
	for _, width := range []int{50, 60, 80, 200} {
		e := newUpdateEnv(t, width)
		e.tick()
		e.shows("Arbor 0.2.0 is out. y update, n skip")
		e.shows("github.com/michaelnkr808/arbor/releases")
		assertFits(t, e.m.View(), width, 40)
		e.wait()
		if e.key("y"); e.m.home.update.getting == "" {
			t.Errorf("width %d: y did nothing: %q", width, e.m.notice)
		}
	}
}

func TestTheLookIsNotPutOffByTheAgentPolls(t *testing.T) {
	e := newUpdateEnv(t, 120)
	tick := func() waitTickMsg {
		t.Helper()
		e.m.wait.wroteAt = time.Now()
		return only[waitTickMsg](t, e.m.waitStart())
	}
	first := tick()
	if first.idle {
		t.Fatal("the first tick passes without a look while the agents are polled")
	}
	e.m.wait.wroteAt = time.Now()
	_, cmd := e.m.Update(first)
	feed(e.m, cmd)
	e.shows(offerLine)
	if n := len(e.r.Requests()); n != 1 {
		t.Errorf("%d requests, want one", n)
	}
	feed(e.m, e.m.updateTick(e.now))
	if !tick().idle {
		t.Error("the ticks after the look still draw the screen")
	}
}
