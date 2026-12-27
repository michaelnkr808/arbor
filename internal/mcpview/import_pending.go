package mcpview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/filelock"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type Pending struct {
	Hash  string            `json:"hash"`
	Forms map[string]string `json:"forms"`
}

func PendingFile(dir string) string { return filepath.Join(dir, "mcp-values.json") }

func fingerprint(def workspace.MCPDef, forms map[string]string) string {
	data, _ := json.Marshal(blankSlots(def, forms))
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func LoadPending(dir string) map[string]Pending {
	out := map[string]Pending{}
	if data, err := readText(PendingFile(dir)); err == nil && len(data) > 0 {
		if json.Unmarshal(data, &out) != nil || out == nil {
			out = map[string]Pending{}
		}
	}
	return out
}

var errPendingBusy = errors.New("another Arbor window is saving mcp-values.json, try again")

func changePending(dir string, change func(map[string]Pending)) error {
	path := PendingFile(dir)
	return filelock.Update(path, errPendingBusy, func(now []byte) ([]byte, error) {
		m := map[string]Pending{}
		if len(now) > 0 {
			if err := json.Unmarshal(now, &m); err != nil {
				return nil, filelock.Unreadable(path, err)
			}
			if m == nil {
				m = map[string]Pending{}
			}
		}
		change(m)
		return json.Marshal(m)
	})
}

func PendingSlots(dir, name string, def workspace.MCPDef) []string {
	p, ok := LoadPending(dir)[name]
	if !ok || p.Hash != fingerprint(def, p.Forms) {
		return nil
	}
	slots := make([]string, 0, len(p.Forms))
	for slot := range p.Forms {
		slots = append(slots, slot)
	}
	sortSlots(slots)
	return ValuesToEnter(def, slots)
}

func RememberPending(dir, name string, def workspace.MCPDef, slots []string) error {
	if len(slots) == 0 {
		return changePending(dir, func(m map[string]Pending) { delete(m, name) })
	}
	forms := map[string]string{}
	for _, slot := range slots {
		form := ""
		if n, ok := strings.CutPrefix(slot, "arg "); ok {
			if i, err := strconv.Atoi(n); err == nil && i >= 1 && i <= len(def.Args) {
				form = def.Args[i-1]
			}
		}
		forms[slot] = form
	}
	return changePending(dir, func(m map[string]Pending) {
		m[name] = Pending{Hash: fingerprint(def, forms), Forms: forms}
	})
}
