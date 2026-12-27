package filelock

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const MaxMemory = 1 << 20

var setAside sync.Map

func SetAside(path string) (string, error) {
	aside := path + ".damaged-" + time.Now().Format("20060102-150405.000")
	return aside, os.Rename(path, aside)
}

func UpdateMemory[T any](path string, busy error, change func(*T)) error {
	return Update(path, busy, func(now []byte) ([]byte, error) {
		var v T
		if now != nil && (len(now) > MaxMemory || json.Unmarshal(now, &v) != nil) {
			var fresh T
			v = fresh
			aside, err := SetAside(path)
			if err != nil {
				return nil, err
			}
			setAside.Store(path, filepath.Base(aside))
		}
		change(&v)
		return json.MarshalIndent(v, "", "  ")
	})
}

func TakeSetAside(path string) string {
	aside, ok := setAside.LoadAndDelete(path)
	if !ok {
		return ""
	}
	return filepath.Base(path) + " was damaged: Arbor renamed it to " + aside.(string) + " in its home and started a fresh one"
}
