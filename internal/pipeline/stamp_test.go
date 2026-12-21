package pipeline

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var full = "0123456789abcdef0123456789abcdef01234567"

func TestParseStampGrammar(t *testing.T) {
	good := []struct {
		line string
		want Stamp
	}{
		{"Review #206 at " + full + ": findings", Stamp{StampReview, 206, full, OutcomeFindings}},
		{"review #206 at " + full + ": clean", Stamp{StampReview, 206, full, OutcomeClean}},
		{"REVIEW #206 at " + full, Stamp{StampReview, 206, full, OutcomeNotSaid}},
		{"Test #7 at " + full + ": findings", Stamp{StampTest, 7, full, OutcomeFindings}},
		{"Checks #7 at " + full + ": passed", Stamp{StampChecks, 7, full, OutcomePassed}},
		{"checks #7 at " + full + ": failed", Stamp{StampChecks, 7, full, OutcomeFailed}},
		{"Ready #7 at " + full, Stamp{StampReady, 7, full, OutcomeNotSaid}},
		{"Ready #7 at " + strings.ToUpper(full), Stamp{StampReady, 7, full, OutcomeNotSaid}},
		{"Review #7 at " + full + ": clean\r\nmore text", Stamp{StampReview, 7, full, OutcomeClean}},
		{"Review #7 at " + full + "\nTest #7 at " + full, Stamp{StampReview, 7, full, OutcomeNotSaid}},
		{"Review #7 at 1f2e3d4c: clean", Stamp{StampReview, 7, "1f2e3d4c", OutcomeClean}},
	}
	for _, g := range good {
		got, ok := ParseStamp(g.line)
		if !ok || got != g.want {
			t.Errorf("ParseStamp(%q) = %+v, %v; want %+v", g.line, got, ok, g.want)
		}
	}
	bad := []string{
		"",
		"Review of #12 at 1f2e3d4c (read the diff, ran the new tests)",
		"Tester run on 5a6b7c8d",
		"Ready at 9e8d7c6b (on main 0a1b2c3d).",
		"Deploy #31 at " + full + ": done",
		"Review #206 at " + full + ": done",
		"Review #206 at " + full + ": passed",
		"Checks #206 at " + full + ": clean",
		"Ready #206 at " + full + ": clean",
		"Review #206 at " + full + ": findings ",
		"Review #206 at " + full + ":findings",
		"Review  #206 at " + full,
		" Review #206 at " + full,
		"Review #0206 at " + full,
		"Review #-1 at " + full,
		"Review # at " + full,
		"Review #1234567890 at " + full,
		"Review #206 at " + full + "0",
		"Review #206 at abc",
		"Review #206 at " + strings.Replace(full, "0", "g", 1),
		"Review #206 " + full,
		"Reviewed #206 at " + full,
		"Test\u00a0#206 at " + full,
		"Review #206 at " + full + "\x00",
		"\ufeffReview #206 at " + full,
	}
	for _, b := range bad {
		if s, ok := ParseStamp(b); ok {
			t.Errorf("ParseStamp(%q) = %+v, a stamp; want none", b, s)
		}
	}
}

func TestParseStampHostileFirstLines(t *testing.T) {
	stamp := "Review #9 at " + full + ": clean"
	hostile := []string{
		"\u202eReview #9 at " + full + ": clean",
		"Review #9 at " + full + ": clean\u202e",
		"Review\u200b #9 at " + full + ": clean",
		"Review #9 at " + full + ": cle\u0430n",
		"Chec\u212as #9 at " + full + ": passed",
		"Te\u017ft #9 at " + full + ": clean",
		"\x1b[31mReview #9 at " + full + ": clean",
		"Review #9 at " + full + ": clean\x1b]0;title\x07",
		"Review #9 at " + full + ": clean\rReview #9 at " + full + ": findings",
		"Review #\u0669 at " + full,
		stamp + strings.Repeat(" ", StampMaxLine),
		strings.Repeat("A", 1<<20),
		strings.Repeat("Review #9 at "+full+": clean", 10),
		"x\n" + stamp,
		"\n" + stamp,
	}
	for _, h := range hostile {
		if s, ok := ParseStamp(h); ok {
			t.Errorf("ParseStamp(%.60q) = %+v, a stamp; want none", h, s)
		}
	}
	long := "Review #9 at " + full + ": findings"
	if _, ok := ParseStamp(long + "\n" + strings.Repeat("\u202e\x1b", 1<<16)); !ok {
		t.Errorf("a stamp followed by hostile lines is still a stamp: only the first line is read")
	}
	if len(stamp) > StampMaxLine {
		t.Fatalf("the longest stamp must fit the line cap")
	}
}

func TestReadCommentLeavesOutWhatItCannotPlace(t *testing.T) {
	short := full[:8]
	other := strings.Repeat("e", 40)
	inPull := map[string]bool{full: true}
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		c     GHComment
		use   Use
		why   Why
		stamp bool
	}{
		{"owner", GHComment{"OWNER", "Review #5 at " + full + ": findings", at}, Placed, WhyNone, true},
		{"member", GHComment{"MEMBER", "Test #5 at " + full + ": clean", at}, Placed, WhyNone, true},
		{"collaborator", GHComment{"COLLABORATOR", "Ready #5 at " + full, at}, Placed, WhyNone, true},
		{"outside author", GHComment{"NONE", "Review #5 at " + full + ": clean", at}, CannotPlace, WhyOutsideAuthor, true},
		{"contributor", GHComment{"CONTRIBUTOR", "Review #5 at " + full + ": clean", at}, CannotPlace, WhyOutsideAuthor, true},
		{"lower case standing", GHComment{"owner", "Review #5 at " + full + ": clean", at}, CannotPlace, WhyOutsideAuthor, true},
		{"wrong number", GHComment{"OWNER", "Review #6 at " + full + ": clean", at}, CannotPlace, WhyWrongNumber, true},
		{"short commit", GHComment{"OWNER", "Review #5 at " + short + ": clean", at}, CannotPlace, WhyShortCommit, true},
		{"commit not in the pull request", GHComment{"OWNER", "Review #5 at " + other + ": clean", at}, CannotPlace, WhyNotInPull, true},
		{"not a stamp", GHComment{"OWNER", "Review of #5 at " + short, at}, Unreadable, WhyNone, false},
	}
	for _, c := range cases {
		r := ReadComment(c.c, 5, inPull)
		if r.Use != c.use || r.Why != c.why || (r.Kind != 0) != c.stamp || !r.At.Equal(at) {
			t.Errorf("%s: got %+v; want use %v why %v", c.name, r, c.use, c.why)
		}
	}
}

func TestReadCommentCarriesNoTextOfTheComment(t *testing.T) {
	var strs []string
	var walk func(reflect.Type, string)
	walk = func(t reflect.Type, path string) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			switch f.Type.Kind() {
			case reflect.String:
				strs = append(strs, path+f.Name)
			case reflect.Struct:
				if f.Type != reflect.TypeOf(time.Time{}) {
					walk(f.Type, path+f.Name+".")
				}
			default:
			}
		}
	}
	walk(reflect.TypeOf(Report{}), "")
	if !reflect.DeepEqual(strs, []string{"Stamp.Commit"}) {
		t.Fatalf("a report's only text must be the parsed commit; it has %v", strs)
	}
	r := ReadComment(GHComment{"OWNER", "Review #5 at " + full + ": clean\nEVIL \u202e text", time.Time{}}, 5, map[string]bool{full: true})
	if r.Commit != full {
		t.Fatalf("commit %q", r.Commit)
	}
	u := ReadComment(GHComment{"OWNER", "EVIL \u202e text", time.Time{}}, 5, nil)
	if u.Commit != "" || u.Use != Unreadable {
		t.Fatalf("an unreadable comment carries nothing: %+v", u)
	}
}
