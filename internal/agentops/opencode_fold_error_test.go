package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
)

func TestAFailedOpenCodeFoldSaysOpenCodesReasonOnceAndTriesNoTranscript(t *testing.T) {
	const limit = "OpenCode's free messages for today are used up, so this job can't run on its free model until they reset. Choose another model, or connect a provider in OpenCode. OpenCode said: Free usage limit reached."
	r := newFoldRig(t, false)
	ocChild(r)
	r.h.sources = map[string]SideSource{"opencode:add-b": {Folder: r.cwt, ListedPane: "%5", Tail: "User: add b\nAgent: done"}}
	r.fake.Chunks = nil
	r.fake.Err = &opencodep.ReportedError{Text: limit}
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	notice := r.h.notice
	if strings.Count(notice, "free messages for today are used up") != 1 || !strings.Contains(notice, "Free usage limit reached") || !strings.Contains(notice, "Nothing was merged") {
		t.Errorf("notice %q", notice)
	}
	for _, gone := range []string{"transcript", "could not be copied", "its message is in the log"} {
		if strings.Contains(notice, gone) {
			t.Errorf("notice %q says %q", notice, gone)
		}
	}
	if n := len(r.fake.AllRequests()); n != 1 {
		t.Errorf("%d summary requests, want only the copy's", n)
	}
}
