package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type ExportFile struct {
	Ext  string
	Data []byte
}

const exportTries = 20

func (w *Workspace) ExportsDir() string { return filepath.Join(w.home, "exports") }

func (w *Workspace) WriteExport(name string, at time.Time, files []ExportFile) ([]string, error) {
	if !exportWord(name) || len(files) == 0 {
		return nil, fmt.Errorf("export name %q", name)
	}
	for _, f := range files {
		if !exportWord(f.Ext) {
			return nil, fmt.Errorf("export kind %q", f.Ext)
		}
	}
	dir := w.ExportsDir()
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("make %s: %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", dir)
	}
	if err := os.Chmod(dir, dirMode); err != nil {
		return nil, err
	}
	stem := name + "-" + at.Format("2006-01-02-150405")
	for i := 1; i <= exportTries; i++ {
		base := stem
		if i > 1 {
			base += "-" + strconv.Itoa(i)
		}
		paths, err := writeExportSet(dir, base, files)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return paths, err
	}
	return nil, fmt.Errorf("%s: %d names for that second are taken", dir, exportTries)
}

func writeExportSet(dir, base string, files []ExportFile) ([]string, error) {
	var made []string
	undo := func() {
		for _, p := range made {
			_ = os.Remove(p)
		}
	}
	for _, f := range files {
		p := filepath.Join(dir, base+"."+f.Ext)
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
		if err != nil {
			undo()
			return nil, err
		}
		made = append(made, p)
		_, werr := fh.Write(f.Data)
		cerr := fh.Close()
		if werr != nil || cerr != nil {
			undo()
			return nil, fmt.Errorf("write %s: %w", p, errors.Join(werr, cerr))
		}
	}
	return made, nil
}

func exportWord(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
