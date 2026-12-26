package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAWindowWithoutTheProjectLeavesTheMailFolderAlone(t *testing.T) {
	for name, names := range map[string][]string{"for a paused agent": {"lead"}, "for a running agent": {"ag", "lead"}} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.node.Paused = len(names) == 1
				own := r.h.project
				r.h.project = workspace.Project{ID: "another"}
				r.h.others = []ProjectTree{{ID: own.ID, Tree: r.h.tree, Held: true}}
				dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: r.project.ID, To: "ag", Text: "the tests pass", At: r.now.UTC()}); err != nil {
					t.Fatal(err)
				}
				look := func() os.FileInfo {
					t.Helper()
					left, _ := os.ReadDir(dir)
					if len(left) != 1 {
						t.Fatalf("left %v, notice %q", left, r.h.notice)
					}
					info, err := left[0].Info()
					if err != nil {
						t.Fatal(err)
					}
					return info
				}
				before := look()
				for range 30 {
					*r.now = r.now.Add(time.Hour)
					r.dropTick(t, names...)
					if after := look(); !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
						t.Fatalf("written again, notice %q", r.h.notice)
					}
				}
				if mail := r.mailFile(t); len(mail) != 0 {
					t.Errorf("mail %+v", mail)
				}
				r.h.project, r.h.others = own, nil
				r.dropTick(t, names...)
				if told := r.told(t, "cx1"); len(told) != 1 || !strings.Contains(told[0].Text, "older than a day") {
					t.Errorf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
				}
			})
		})
	}
}

func TestARefusalSaysWhenTheAgentsListCantBeRead(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		if !r.k.IsClaudeCode() {
			t.Skip("listed from tmux's panes, as the Codex sender is")
		}
		r.s.agents.ClaudeListFailed, r.s.agents.PollErr = true, "exit status 1"
		r.folder(t, "the tests pass", 0, "lead")
		*r.now = r.now.Add(4 * time.Minute)
		r.dropTick(t, "lead")
		if told := r.told(t, "cx1"); len(told) != 1 || !strings.Contains(told[0].Text, "agent list can't be read") {
			t.Errorf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
		}
	})
}
