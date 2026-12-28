package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestMailWaitsWhileItsAgentBelowAShellIsStopped(t *testing.T) {
	eachMailBelowAShell(t, func(t *testing.T, r *mailRig, _ map[int]int) {
		if r.k.IsClaudeCode() {
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\t/bin/sh")
			r.s.desk.ReadArgs = func(context.Context, []int) (map[int]string, error) { return map[int]string{4242: "claude"}, nil }
		} else {
			r.node.ClaudeID, r.node.LiveKey = "ag", r.k.RowKey("ag")
		}
		bin := filepath.Join(t.TempDir(), "tmux")
		script := "#!/bin/sh\ncase \"$*\" in\n*pane_tty*) printf '%%7\\t/dev/ttys001\\n'; exit 0 ;;\nesac\nexec '" + r.s.desk.TmuxBin + "' \"$@\"\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		r.s.desk.TmuxBin = bin
		stopped := true
		r.s.desk.ReadJob = func(_ context.Context, pid int) (tmuxdesk.Job, error) {
			return tmuxdesk.Job{PGID: pid, TPGID: pid, TTY: "ttys001", Stopped: stopped}, nil
		}
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		r.pollsAnew(t, 5)
		if r.pasted() != 0 || len(r.mailFile(t))+len(r.heldFile(t)) != 1 {
			t.Fatalf("pasted %d times, mail %+v, held %+v", r.pasted(), r.mailFile(t), r.heldFile(t))
		}
		if line := r.s.HeldLine(r.agRow(t)); !strings.Contains(line, "is stopped and reads nothing until it is continued") {
			t.Errorf("its row says %q", line)
		}
		stopped = false
		r.pollsAnew(t, 3)
		r.arrivedOnce(t)
	})
}
