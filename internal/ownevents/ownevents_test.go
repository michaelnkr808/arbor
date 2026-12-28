package ownevents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	reporterPID = 4242
	mine        = "ses_mine"
	child       = "ses_child"
	other       = "ses_other"
)

var clock = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

func row(at time.Duration, pid int, event Event, rest ...string) string {
	text := fmt.Sprintf(`{"v":1,"pid":%d,"at":%d,"event":%q`, pid, clock.Add(at).UnixMilli(), event)
	for i, key := range []string{"session", "id", "parent"} {
		if i < len(rest) && rest[i] != "" {
			text += fmt.Sprintf(`,%q:%q`, key, rest[i])
		}
	}
	return text + "}\n"
}

func rows(events ...[]string) string {
	text := row(0, reporterPID, Begin)
	for i, e := range events {
		text += row(time.Duration(i+1)*time.Second, reporterPID, Event(e[0]), e[1:]...)
	}
	return text
}

func ev(event Event, rest ...string) []string { return append([]string{string(event)}, rest...) }

func onShow(session string) Seen {
	return Seen{Session: session, Now: clock.Add(time.Minute), Runs: func(pid int) bool { return pid == reporterPID }}
}

func TestWhichSourceWins(t *testing.T) {
	started, asked := ev(Started, mine), ev(Asked, mine, "per_1")
	gone := Seen{Session: mine, Runs: func(int) bool { return false }}
	screenOnly := onShow(mine)
	screenOnly.ScreenOnly = true
	big := strings.Repeat(row(time.Second, reporterPID, Started, mine), maxFile/60)
	for _, c := range []struct {
		name   string
		file   string
		seen   Seen
		want   Said
		screen string
	}{
		{"a turn began", rows(started), onShow(mine), Said{State: Working}, ""},
		{"it asks", rows(started, asked), onShow(mine), Said{State: Asking}, ""},
		{"it was answered", rows(started, asked, ev(Answered, mine, "per_1")), onShow(mine), Said{State: Working}, ""},
		{"one of two questions was answered", rows(started, asked, ev(Asked, mine, "per_2"), ev(Answered, mine, "per_1")), onShow(mine), Said{State: Asking}, ""},
		{"it finished", rows(started, ev(Finished, mine)), onShow(mine), Said{State: Idle}, ""},
		{"it failed", rows(started, ev(Failed, mine)), onShow(mine), Said{State: Idle, Failed: true}, ""},
		{"it was stopped", rows(started, ev(Stopped, mine)), onShow(mine), Said{State: Idle}, ""},
		{"it was stopped at a question", rows(started, asked, ev(Stopped, mine)), onShow(mine), Said{State: Idle}, ""},
		{"a second turn", rows(started, ev(Failed, mine), started), onShow(mine), Said{State: Working}, ""},
		{"its helper asks", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Asked, child, "per_1")), onShow(mine), Said{State: Asking}, ""},
		{"its helper finished", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Finished, child)), onShow(mine), Said{State: Working}, ""},
		{"it finished while its helper works", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Finished, mine)), onShow(mine), Said{State: Working}, ""},
		{"it failed while its helper works", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Failed, mine)), onShow(mine), Said{State: Working}, ""},
		{"its helper finished after it", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Finished, mine), ev(Finished, child)), onShow(mine), Said{State: Idle, SecondLook: true}, ""},
		{"it went on with what its helper found", rows(started, ev(Made, child, "", mine), ev(Started, child), ev(Finished, mine), ev(Finished, child), started, ev(Finished, mine)), onShow(mine), Said{State: Idle}, ""},

		{"no file", "", onShow(mine), Said{}, NoEvent},
		{"only the first line", rows(), onShow(mine), Said{}, NoEvent},
		{"a session was only made", rows(ev(Made, mine)), onShow(mine), Said{}, NoEvent},
		{"answered with no turn seen", rows(ev(Answered, mine, "per_1")), onShow(mine), Said{}, NoEvent},
		{"it died in the middle of a turn", rows(started), gone, Said{}, ProcessGone},
		{"nobody can say whether it runs", rows(started), Seen{Session: mine}, Said{}, ProcessGone},
		{"it stopped reporting", rows(started, ev(Over)), onShow(mine), Said{}, NoEvent},
		{"it began reporting again", rows(started, ev(Over), ev(Begin)), onShow(mine), Said{}, NoEvent},
		{"a file of an earlier run", row(-time.Hour, 77, Begin) + row(-time.Hour, 77, Started, mine), onShow(mine), Said{}, ProcessGone},
		{"another session's event came last", rows(started, ev(Finished, mine), ev(Started, other)), onShow(mine), Said{}, OtherSession},
		{"another session asks", rows(started, ev(Asked, other, "per_1")), onShow(mine), Said{}, OtherSession},
		{"the session on show is new", rows(started, ev(Finished, mine)), onShow(other), Said{}, OtherSession},
		{"the session on show is not known", rows(started), onShow(""), Said{}, NoSession},
		{"the screen shows what is never reported", rows(started, ev(Failed, mine)), screenOnly, Said{}, OnlyOnScreen},

		{"a cut last line", rows(started) + row(time.Minute, reporterPID, Finished, mine)[:40], onShow(mine), Said{State: Working}, ""},
		{"a cut first line", row(0, reporterPID, Begin)[:20], onShow(mine), Said{}, NoEvent},
		{"a line of rubbish", rows(started) + "\x00\x00\n" + row(time.Minute, reporterPID, Finished, mine), onShow(mine), Said{}, NotReadable},
		{"no first line", row(0, reporterPID, Started, mine), onShow(mine), Said{}, NotReadable},
		{"another process wrote in it", rows(started) + row(time.Minute, 77, Finished, mine), onShow(mine), Said{}, NotReadable},
		{"an event this Arbor doesn't know", rows(started, ev("slept", mine)), onShow(mine), Said{}, NotReadable},
		{"a newer kind of file", strings.ReplaceAll(rows(started), `"v":1`, `"v":2`), onShow(mine), Said{}, NotReadable},
		{"a question with no id", rows(started, ev(Asked, mine)), onShow(mine), Said{}, NotReadable},
		{"words where an id belongs", rows(started, ev(Asked, mine, "rm the lot")), onShow(mine), Said{}, NotReadable},
		{"a file far too long", rows() + big, onShow(mine), Said{}, NotReadable},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events")
			if c.file != "" {
				if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			l, err := Read(path)
			got, screen := Decide(l, err, c.seen)
			if got != c.want || screen != c.screen {
				t.Errorf("got %+v and the screen decides because %q, want %+v and %q", got, screen, c.want, c.screen)
			}
		})
	}
}

func TestAClockThatJumpsChangesNoState(t *testing.T) {
	for _, jump := range []time.Duration{-48 * time.Hour, 48 * time.Hour} {
		text := rows(ev(Started, mine)) + row(jump, reporterPID, Asked, mine, "per_1")
		l, err := Parse([]byte(text))
		if got, screen := Decide(l, err, onShow(mine)); got.State != Asking || screen != "" {
			t.Errorf("asked after a jump of %v: %+v %q", jump, got, screen)
		}
		text += row(2*jump, reporterPID, Answered, mine, "per_1") + row(-jump, reporterPID, Finished, mine)
		l, err = Parse([]byte(text))
		if got, screen := Decide(l, err, onShow(mine)); got.State != Idle || screen != "" {
			t.Errorf("finished after a jump of %v: %+v %q", jump, got, screen)
		}
	}
}

func TestAHelperCountsAsWorkingForHalfAnHour(t *testing.T) {
	begun := ev(Started, mine)
	helper := row(0, reporterPID, Made, child, "", mine) + row(time.Hour, reporterPID, Started, child)
	noStart := row(0, reporterPID, Made, child, "", mine) + fmt.Sprintf("{\"v\":1,\"pid\":%d,\"event\":\"started\",\"session\":%q}\n", reporterPID, child)
	over := row(time.Hour, reporterPID, Finished, mine)
	waited := row(time.Hour, reporterPID, Asked, child, "per_1") + row(100*time.Minute, reporterPID, Answered, child, "per_1")
	for _, c := range []struct {
		name string
		file string
		age  time.Duration
		want Said
	}{
		{"just before", helper + over, 30*time.Minute - time.Millisecond, Said{State: Working}},
		{"just after", helper + over, 30 * time.Minute, Said{State: Idle, SecondLook: true}},
		{"a start in the future", helper + over, -time.Millisecond, Said{State: Idle, SecondLook: true}},
		{"a start with no time", noStart + over, 0, Said{State: Idle, SecondLook: true}},
		{"after it failed", helper + row(time.Hour, reporterPID, Failed, mine), 30 * time.Minute, Said{State: Idle, Failed: true, SecondLook: true}},
		{"its open question goes on counting", helper + row(time.Hour, reporterPID, Asked, child, "per_1") + over, 48 * time.Hour, Said{State: Asking}},
		{"answered after 40 minutes", helper + waited + over, 40 * time.Minute, Said{State: Working}},
		{"just before 30 minutes after that answer", helper + waited + over, 70*time.Minute - time.Millisecond, Said{State: Working}},
		{"30 minutes after that answer", helper + waited + over, 70 * time.Minute, Said{State: Idle, SecondLook: true}},
		{"the turn of the session on show has no limit", helper, 48 * time.Hour, Said{State: Working}},
		{"a newer turn of the helper counts from its own start", helper + over + row(2*time.Hour, reporterPID, Started, child), 80 * time.Minute, Said{State: Working}},
	} {
		seen := onShow(mine)
		seen.Now = clock.Add(time.Hour + c.age)
		l, err := Parse([]byte(rows(begun) + c.file))
		if got, screen := Decide(l, err, seen); got != c.want || screen != "" {
			t.Errorf("%s: got %+v, the screen decides because %q, want %+v", c.name, got, screen, c.want)
		}
	}
}

func TestALoopOfParentsEnds(t *testing.T) {
	l, err := Parse([]byte(rows(ev(Made, child, "", other), ev(Made, other, "", child), ev(Started, child))))
	if _, screen := Decide(l, err, onShow(mine)); screen != OtherSession {
		t.Errorf("the screen decides because %q", screen)
	}
}

func TestOnlyAPlainFileIsRead(t *testing.T) {
	dir := t.TempDir()
	file, link := filepath.Join(dir, "events"), filepath.Join(dir, "link")
	if err := os.WriteFile(file, []byte(rows(ev(Started, mine))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, link} {
		l, err := Read(path)
		if _, screen := Decide(l, err, onShow(mine)); !errors.Is(err, workspace.ErrNotPlainFile) || screen != NotReadable {
			t.Errorf("%s: %v, the screen decides because %q", filepath.Base(path), err, screen)
		}
	}
}

func TestTheReaderKnowsEveryEventAReporterWrites(t *testing.T) {
	written := regexp.MustCompile(`event: "([a-z-]+)"`)
	found := 0
	for _, k := range programs.All() {
		r := k.Reporter()
		if !r.Set() {
			continue
		}
		found++
		names := written.FindAllStringSubmatch(r.Text, -1)
		if len(names) == 0 {
			t.Errorf("%s: no event found in its reporter", k.Name)
		}
		for _, n := range names {
			text := row(0, reporterPID, Begin)
			if n[1] != string(Begin) {
				text += row(0, reporterPID, Event(n[1]), mine, "id_1")
			}
			if _, err := Parse([]byte(text)); err != nil {
				t.Errorf("%s writes %q, which the reader refuses", k.Name, n[1])
			}
		}
		if !strings.Contains(r.Text, fmt.Sprintf("v: %d,", version)) || !strings.Contains(r.Text, programs.OwnEventsEnv) {
			t.Errorf("%s: its reporter writes another version or reads another variable", k.Name)
		}
	}
	if found == 0 {
		t.Error("no program has a reporter")
	}
}
