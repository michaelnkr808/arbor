package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAProjectHeldAfterTheMailFolderWasReadRefusesNothing(t *testing.T) {
	for name, names := range map[string][]string{"for a paused agent": {"lead"}, "for a running agent": {"ag", "lead"}} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.node.Paused = len(names) == 1
				dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				r.dropTick(t, names...)
				if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: r.project.ID, To: "ag", Text: "the tests pass", At: r.now.UTC()}); err != nil {
					t.Fatal(err)
				}
				read := r.s.mailDropTick()().(mailDropsMsg)
				if len(read.taken) != 1 {
					t.Fatalf("read %+v", read)
				}
				own := r.h.project
				r.h.project = workspace.Project{ID: "another"}
				r.h.others = []ProjectTree{{ID: own.ID, Tree: r.h.tree, Held: true}}
				runDrops(t, r.s, r.s.handleMailDrops(read))
				left, _ := os.ReadDir(dir)
				if mail := r.mailFile(t); len(mail) != 0 || len(left) != 1 {
					t.Fatalf("mail %+v, left %v, notice %q", mail, left, r.h.notice)
				}
				r.h.project, r.h.others = own, nil
				*r.now = r.now.Add(time.Second)
				r.dropTick(t, names...)
				if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" || mail[0].Text != "the tests pass" {
					t.Errorf("mail %+v, notice %q", mail, r.h.notice)
				}
			})
		})
	}
}
