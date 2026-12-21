package keys

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheAgentModelDefaultIsClaudeCodesRowDefault(t *testing.T) {
	if got := programs.ByID(programs.IDClaudeCode).Launch().Models.Default; got != DefaultAgentModel {
		t.Errorf("row default %q, keys default %q", got, DefaultAgentModel)
	}
}
