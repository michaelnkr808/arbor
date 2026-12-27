package tmuxdesk

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestABranchWhoseParentMovedOnRightBeforeTheCopyStartsNothing(t *testing.T) {
	d, log, _, _ := grokForkDesk(t, gkForkHelp)
	o := grokFork(t.TempDir(), "go")
	asked := 0
	o.Fork.Still = func() string { asked++; return "it moved on" }
	_, err := d.StartRecorded(context.Background(), o)
	if err == nil || err.Error() != "it moved on" || !StartedNothing(err) || asked != 1 || startedSession(t, log) {
		t.Errorf("err %v, asked %d times", err, asked)
	}
}

func TestAProgramWhoseScreenArborCannotReadIsNotTakenForIdle(t *testing.T) {
	d, _, _, _ := grokForkDesk(t, gkForkHelp)
	for _, k := range programs.All() {
		_, readable := NotIdle(k, "")
		if readable != (notIdleReaders[k.ID] != nil) {
			t.Errorf("%s: readable %v", k.Name, readable)
		}
		if why := d.parentBusy(context.Background(), k, "%2"); !readable && !strings.Contains(why, "can't tell from "+k.Name+"'s screen whether it is idle") {
			t.Errorf("%s: %q", k.Name, why)
		}
	}
}
