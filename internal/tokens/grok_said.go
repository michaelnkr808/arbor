package tokens

import (
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

const (
	grokBlobPrefix  = "agentKv:blob:"
	grokManifestKey = "agentHost:sessionManifest"
	maxGrokBlobs    = 20000
)

func GrokSessionFile(usage string) string {
	return filepath.Join(filepath.Dir(usage), "session.sqlite")
}

func ReadGrokSession(usage string) (Figure, bool) {
	fig, ok := ReadGrok(usage)
	fig.Last = lastGrokText(GrokSessionFile(usage))
	return fig, ok || fig.Last != ""
}

func lastGrokText(path string) (said string) {
	defer func() {
		if recover() != nil {
			said = ""
		}
	}()
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		said = grokSaid(db, grokMessages(db))
		return nil
	})
	if err != nil {
		return ""
	}
	return said
}

func grokMessages(db *sqlread.DB) []string {
	t, err := db.Table("ItemTable")
	if err != nil || t.Col("key") < 0 || t.Col("value") < 0 {
		return nil
	}
	root := ""
	_ = t.Rows(true, func(r *sqlread.Row) bool {
		if key, _ := r.Text(t.Col("key")); key != grokManifestKey {
			return true
		}
		var manifest struct {
			Root string `json:"latestRootBlobIdHex"`
		}
		if json.Unmarshal(sqlBytes(r, t.Col("value")), &manifest) == nil {
			root = manifest.Root
		}
		return false
	})
	if root == "" {
		return nil
	}
	var ids []string
	eachGrokBlob(db, func(id string, value func() []byte) bool {
		if id != root {
			return true
		}
		protoEach(value(), func(f protoField) bool {
			if f.num == 1 && f.wire == 2 && len(f.data) == 32 {
				ids = append(ids, hex.EncodeToString(f.data))
			}
			return true
		})
		return false
	})
	return ids
}

func grokSaid(db *sqlread.DB, messages []string) string {
	place := map[string]int{}
	for i, id := range messages {
		place[id] = i
	}
	best, said := -1, ""
	eachGrokBlob(db, func(id string, value func() []byte) bool {
		at, ok := place[id]
		if !ok {
			return true
		}
		delete(place, id)
		if at > best {
			if text := grokAssistantText(value()); text != "" {
				best, said = at, text
			}
		}
		for _, i := range place {
			if i > best {
				return true
			}
		}
		return false
	})
	return said
}

func grokAssistantText(raw []byte) string {
	var m struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Role != "assistant" {
		return ""
	}
	var plain string
	if json.Unmarshal(m.Content, &plain) == nil {
		return strings.TrimSpace(plain)
	}
	return assistantTexts(m.Content)
}

func eachGrokBlob(db *sqlread.DB, fn func(id string, value func() []byte) bool) {
	t, err := db.Table("cursorDiskKV")
	if err != nil || t.Col("key") < 0 || t.Col("value") < 0 {
		return
	}
	seen := 0
	_ = t.Rows(true, func(r *sqlread.Row) bool {
		if seen++; seen > maxGrokBlobs {
			return false
		}
		key, _ := r.Text(t.Col("key"))
		id, ok := strings.CutPrefix(key, grokBlobPrefix)
		if !ok {
			return true
		}
		return fn(id, func() []byte { return sqlBytes(r, t.Col("value")) })
	})
}

func sqlBytes(r *sqlread.Row, col int) []byte {
	if b, ok := r.Blob(col); ok {
		return b
	}
	s, _ := r.Text(col)
	return []byte(s)
}
