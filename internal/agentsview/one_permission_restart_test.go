package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

var skipAndAutoRecord = tracking.Launched{Permission: "auto"}

func wantAutoAlone(t *testing.T, calls []tmuxdesk.StartOptions, err error) {
	t.Helper()
	if err != nil || len(calls) != 1 {
		t.Fatalf("%d starts, %v", len(calls), err)
	}
	if o := calls[0]; o.SkipPermissions || o.Permission != "auto" {
		t.Errorf("skip %v mode %q, want auto alone", o.SkipPermissions, o.Permission)
	}
}

func TestAnOldRecordOfSkipAndAutoComesBackInAuto(t *testing.T) {
	t.Run("resume", func(t *testing.T) {
		r, calls := resumeRig(t)
		_, err := r.s.ResumeAgent(tracking.WithLaunched(context.Background(), skipAndAutoRecord), tree.RuntimeClaude, "sess-1", r.alpha.Path, "own", true)
		wantAutoAlone(t, *calls, err)
	})
	for name, id := range map[string]string{"restore": "conv", "restore with no conversation": "gone-1"} {
		t.Run(name, func(t *testing.T) {
			s, dir, calls := restoreRig(t)
			_, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: id, Dir: dir, Name: "keen", Skip: true, Permission: "auto"})
			wantAutoAlone(t, *calls, err)
		})
	}
	t.Run("new conversation", func(t *testing.T) {
		r, calls := resumeRig(t)
		askedRecord(t, r, "own", "own").AgentPermission = "auto"
		r.s.syncRoles()
		_, err := r.s.StartFresh(context.Background(), r.alpha.Path, "own", true)
		wantAutoAlone(t, *calls, err)
	})
	t.Run("last in bypass", func(t *testing.T) {
		r, calls := resumeRig(t)
		writeConversation(t, r, userLine("bypassPermissions"))
		if _, err := r.s.ResumeAgent(tracking.WithLaunched(context.Background(), skipAndAutoRecord), tree.RuntimeClaude, "sess-1", r.alpha.Path, "own", true); err != nil {
			t.Fatal(err)
		}
		if o := (*calls)[0]; !o.SkipPermissions || o.Permission != "" {
			t.Errorf("skip %v mode %q, want its last mode, skip alone", o.SkipPermissions, o.Permission)
		}
	})
}

func TestARestoreOfEachProgramKeepsWhatItReallyDid(t *testing.T) {
	for _, k := range programs.All() {
		for _, c := range []struct {
			name       string
			skip       bool
			permission string
		}{{"permission", false, "auto"}, {"skip", true, ""}, {"both", true, "auto"}, {"neither", false, ""}} {
			if c.permission != "" && !k.Has(programs.PermissionModes) {
				continue
			}
			o := tmuxdesk.StartOptions{Program: k.Program, SkipPermissions: c.skip, Permission: c.permission}
			r, _ := resumeRig(t)
			r.s.keepRecordedMode(&o, "", r.alpha.Path)
			if o.SkipPermissions != (c.name == "skip") || o.Permission != c.permission {
				t.Errorf("%s/%s: skip %v mode %q", k.Name, c.name, o.SkipPermissions, o.Permission)
			}
		}
	}
}
