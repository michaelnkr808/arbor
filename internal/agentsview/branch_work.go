package agentsview

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxBranchLog = 256 << 10

type BranchWork struct {
	On      string
	Started string
	Made    []string
	Unread  bool
}

type BranchLogs struct {
	kept map[string]keptBranchLog
}

type keptBranchLog struct {
	size int64
	at   time.Time
	work BranchWork
}

func (l *BranchLogs) Keep(paths map[string]bool) {
	for path := range l.kept {
		if !paths[path] {
			delete(l.kept, path)
		}
	}
}

func (l *BranchLogs) Read(dir string) (work BranchWork, path string) {
	gitdir, common := gitDirsOf(dir)
	if gitdir == "" {
		return BranchWork{}, ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "HEAD"))), "ref: refs/heads/")
	if !ok || ref == "" || strings.Contains(ref, "..") {
		return BranchWork{Unread: true}, ""
	}
	path = filepath.Join(common, "logs", "refs", "heads", filepath.FromSlash(ref))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return BranchWork{On: ref, Unread: true}, ""
	}
	if k, ok := l.kept[path]; ok && k.size == info.Size() && k.at.Equal(info.ModTime()) {
		return k.work, path
	}
	text, whole, err := readLogEnd(path)
	if err != nil {
		return BranchWork{On: ref, Unread: true}, ""
	}
	work = branchWorkOf(text, whole)
	work.On = ref
	if l.kept == nil {
		l.kept = map[string]keptBranchLog{}
	}
	l.kept[path] = keptBranchLog{size: info.Size(), at: info.ModTime(), work: work}
	return work, path
}

func readLogEnd(path string) (text string, whole bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	from := max(0, info.Size()-maxBranchLog)
	data, err := io.ReadAll(io.NewSectionReader(f, from, maxBranchLog))
	return string(data), from == 0, err
}

func branchWorkOf(text string, whole bool) BranchWork {
	var w BranchWork
	for i, line := range strings.Split(text, "\n") {
		if i == 0 && !whole {
			continue
		}
		head, did, _ := strings.Cut(line, "\t")
		oids := strings.Fields(head)
		if len(oids) < 2 || fullCommit(oids[1]) == "" {
			continue
		}
		oid := oids[1]
		switch {
		case ownCommit(did, oid):
			w.Made = append(w.Made, oid)
		case i == 0 || strings.HasPrefix(did, "branch: "):
			w.Started, w.Made = oid, nil
		}
	}
	return w
}

func ownCommit(did, oid string) bool {
	for _, by := range []string{"commit:", "commit (", "cherry-pick:", "revert:", "am:"} {
		if strings.HasPrefix(did, by) {
			return true
		}
	}
	return strings.Contains(did, "Merge made by") || strings.Contains(did, "(finish)") && !strings.HasSuffix(did, oid)
}
