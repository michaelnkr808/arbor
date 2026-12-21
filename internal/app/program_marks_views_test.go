package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/convsearch"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARecentRowCarriesItsRecordsProgramMark(t *testing.T) {
	for runtime, id := range map[string]string{"codex": programs.IDCodex, "grok": programs.IDGrok, "claude": programs.IDClaudeCode} {
		r := agentsview.Row{Key: "recent:1:x:0", ProjectID: agentsview.RecentKey, RecentRuntime: runtime}
		if b := oneProgramOf(r); b.ID != id || b.Mark == "" {
			t.Errorf("%s: %+v", runtime, b)
		}
	}
	r := agentsview.Row{Key: "recent:1:x:0", ProjectID: agentsview.RecentKey, RecentRuntime: "something-else"}
	if b := oneProgramOf(r); b.Mark != "" {
		t.Errorf("an unknown runtime: %+v", b)
	}
}

func TestASearchHitCarriesItsProgramMark(t *testing.T) {
	if b := searchProgram(convsearch.Hit{Program: convsearch.ProgramCodex}); b.ID != programs.IDCodex {
		t.Errorf("codex: %+v", b)
	}
	if b := searchProgram(convsearch.Hit{Program: convsearch.ProgramClaude}); b.ID != programs.IDClaudeCode {
		t.Errorf("claude: %+v", b)
	}
	if b := searchProgram(convsearch.Hit{}); b.Mark != "" {
		t.Errorf("none: %+v", b)
	}
}
