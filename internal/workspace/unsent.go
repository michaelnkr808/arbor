package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const unsentFile = "unsent.jsonl"

type UnsentLeft struct {
	To    string    `json:"to"`
	File  string    `json:"file,omitempty"`
	Going bool      `json:"going,omitempty"`
	At    time.Time `json:"at"`
}

func (w *Workspace) LeaveUnsent(left []UnsentLeft) error {
	var b strings.Builder
	for _, l := range left {
		data, err := json.Marshal(l)
		if err != nil {
			return err
		}
		b.Write(append(data, '\n'))
	}
	if b.Len() == 0 {
		return nil
	}
	return appendLine(filepath.Join(w.home, unsentFile), b.String())
}

func (w *Workspace) TakeUnsent() []UnsentLeft {
	path := filepath.Join(w.home, unsentFile)
	mine := path + "." + NewHeldID()
	if err := os.Rename(path, mine); err != nil {
		return nil
	}
	data, err := os.ReadFile(mine)
	if err != nil {
		return nil
	}
	_ = os.Remove(mine)
	var out []UnsentLeft
	at := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		var l UnsentLeft
		if json.Unmarshal([]byte(line), &l) != nil || l.To == "" {
			continue
		}
		if l.File != "" {
			if !undeliveredForm.MatchString(l.File) {
				continue
			}
			if info, err := os.Lstat(w.UndeliveredPath(l.File)); err != nil || !info.Mode().IsRegular() {
				continue
			}
			if i, said := at[l.File]; said {
				out[i] = l
				continue
			}
			at[l.File] = len(out)
		}
		out = append(out, l)
	}
	return out
}

func (w *Workspace) UndeliveredPath(file string) string {
	return filepath.Join(w.home, UndeliveredDir, file)
}
