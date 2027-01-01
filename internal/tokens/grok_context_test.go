package tokens

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const grokLongTurn = `{"updatedAt":"2026-12-31T12:00:00Z","session":{"inputTokens":973051,"outputTokens":426,"cachedReadTokens":966656,"totalTokens":973477},"turns":[{"inputTokens":973051,"outputTokens":426,"cachedReadTokens":966656,"totalTokens":973477%s}]}`

func TestAGrokTurnOfSeveralCallsIsSizedPerCall(t *testing.T) {
	for name, want := range map[string]struct {
		calls string
		size  int
	}{
		"four calls": {`,"modelCalls":4`, 243369},
		"no count":   {"", 973477},
		"zero":       {`,"modelCalls":0`, 973477},
	} {
		p := filepath.Join(t.TempDir(), "usage.json")
		if err := os.WriteFile(p, []byte(fmt.Sprintf(grokLongTurn, want.calls)), 0o600); err != nil {
			t.Fatal(err)
		}
		fig, ok := ReadGrok(p)
		if !ok || fig.Tokens != want.size || fig.Spent.In != 973051 || fig.Spent.CacheRead != 966656 {
			t.Errorf("%s: %+v %v", name, fig, ok)
		}
	}
}
