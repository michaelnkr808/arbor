package tracking

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestANewProcessWritesOnePermissionAnswerOnTheRecord(t *testing.T) {
	for _, c := range []struct {
		skip bool
		mode string
		want bool
	}{{true, "auto", false}, {true, "", true}, {false, "auto", false}, {false, "", false}} {
		n := &tree.Node{SkipPermissions: c.skip, AgentPermission: c.mode}
		WriteProcess(n, Written{Pane: Pane{Session: "own", ID: "%5", First: Proc{PID: 55, Start: "S"}, Server: "V"}, At: time.Now()})
		if n.SkipPermissions != c.want || n.AgentPermission != c.mode {
			t.Errorf("skip %v mode %q became skip %v mode %q", c.skip, c.mode, n.SkipPermissions, n.AgentPermission)
		}
	}
}
