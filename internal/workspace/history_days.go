package workspace

import (
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"
)

func (w *Workspace) HistoryDaysFrom(from string) ([]string, error) {
	entries, err := os.ReadDir(w.historyDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days []string
	for _, e := range entries {
		day, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || e.IsDir() || day < from {
			continue
		}
		if _, err := time.Parse(DayLayout, day); err != nil {
			continue
		}
		days = append(days, day)
	}
	sort.Strings(days)
	return days, nil
}
