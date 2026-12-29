package ownevents

import (
	"testing"
	"time"
)

func TestTheLogKeepsEachTurnEndOfASession(t *testing.T) {
	begin := row(0, reporterPID, Begin)
	made := func(at time.Duration, id, parent string) string { return row(at, reporterPID, Made, id, "", parent) }
	for name, c := range map[string]struct {
		file string
		want string
	}{
		"failed at once":            {begin + row(1, reporterPID, Started, mine) + row(2, reporterPID, Failed, mine), "f"},
		"the first of its session":  {begin + made(1, mine, "") + row(1, reporterPID, Started, mine) + row(2, reporterPID, Failed, mine), "f"},
		"two turns":                 {begin + row(1, reporterPID, Started, mine) + row(2, reporterPID, Failed, mine) + row(3, reporterPID, Started, mine) + row(4, reporterPID, Finished, mine), "fd"},
		"stopped":                   {begin + row(1, reporterPID, Started, mine) + row(2, reporterPID, Stopped, mine), "s"},
		"still going":               {begin + row(1, reporterPID, Started, mine), ""},
		"a helper's":                {begin + made(1, child, mine) + row(1, reporterPID, Started, child) + row(2, reporterPID, Finished, child), ""},
		"while its helper works":    {begin + made(1, child, mine) + row(1, reporterPID, Started, child) + row(2, reporterPID, Finished, mine), "D"},
		"after its helper":          {begin + made(1, child, mine) + row(1, reporterPID, Started, child) + row(2, reporterPID, Finished, child) + row(3, reporterPID, Finished, mine), "d"},
		"another session's":         {begin + row(1, reporterPID, Started, other) + row(2, reporterPID, Finished, other), ""},
		"before the reporter began": {begin + row(1, reporterPID, Finished, mine) + row(2, reporterPID, Over) + row(3, reporterPID, Begin), ""},
	} {
		l, err := Parse([]byte(c.file))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := ""
		for _, e := range l.Ends(mine) {
			switch {
			case e.Failed:
				got += "f"
			case e.Stopped:
				got += "s"
			case e.HelperWorks:
				got += "D"
			default:
				got += "d"
			}
		}
		if got != c.want {
			t.Errorf("%s: ends %q, want %q", name, got, c.want)
		}
		if ends := l.Ends(child); ends != nil {
			t.Errorf("%s: a helper's own ends are given: %+v", name, ends)
		}
	}
}
