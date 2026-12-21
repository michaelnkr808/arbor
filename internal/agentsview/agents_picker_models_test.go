package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// The c picker's Model pop-up is the shared Claude model list, then "default",
// then "other…": the Identities editor shows the same names.
func TestModelPopupIsTheSharedClaudeModelList(t *testing.T) {
	var names []string
	for _, it := range modelItems(programs.ByID(programs.IDClaudeCode)) {
		if !it.other && it.value != "" {
			names = append(names, it.value)
		}
	}
	if !slices.Equal(names, keys.ClaudeModels) {
		t.Errorf("models = %v, want %v", names, keys.ClaudeModels)
	}
}
