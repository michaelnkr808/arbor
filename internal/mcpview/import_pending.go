package mcpview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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

func SavePending(dir string, m map[string]Pending) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mcp-values-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), PendingFile(dir))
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
	m := LoadPending(dir)
	if len(slots) == 0 {
		if _, ok := m[name]; !ok {
			return nil
		}
		delete(m, name)
		return SavePending(dir, m)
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
	m[name] = Pending{Hash: fingerprint(def, forms), Forms: forms}
	return SavePending(dir, m)
}
