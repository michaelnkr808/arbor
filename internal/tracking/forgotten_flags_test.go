package tracking

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheCopyOfADeletedRecordHoldsNoSecretOfItsFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), RemovedRecordsFile)
	raw, err := json.Marshal(map[string]any{"id": "1.1", "agent_flags": "--chrome --mcp-config '{\"token\":\"hunter2\"}'"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := keepDeleted(path, "p1", []DeletedRecord{{Raw: raw}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if s := string(data); err != nil || strings.Contains(s, "hunter2") || strings.Count(s, "\n") != 1 || !strings.Contains(s, "--mcp-config") {
		t.Errorf("the file holds %s, %v", s, err)
	}
}
