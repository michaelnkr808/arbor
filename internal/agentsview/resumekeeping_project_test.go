package agentsview

import (
	"context"
	"testing"
)

func TestResumeKeepingTagsTheSessionWithItsProject(t *testing.T) {
	r, calls := resumeRig(t)
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "notes", RestartLaunch{}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.ProjectID != r.alpha.ID {
		t.Errorf(":restart of an adopted agent in alpha's folder: options = %+v, want project %s", o, r.alpha.ID)
	}
}
