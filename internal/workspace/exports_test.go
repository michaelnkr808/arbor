package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteExportModesAndNames(t *testing.T) {
	w := Open(t.TempDir())
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	paths, err := w.WriteExport("pipeline", at, []ExportFile{{Ext: "svg", Data: []byte("<svg/>")}, {Ext: "txt", Data: []byte("text")}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(w.ExportsDir(), "pipeline-2026-03-04-050607.svg"), filepath.Join(w.ExportsDir(), "pipeline-2026-03-04-050607.txt")}
	if strings.Join(paths, "|") != strings.Join(want, "|") {
		t.Fatalf("paths %q, want %q", paths, want)
	}
	info, err := os.Stat(w.ExportsDir())
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("exports folder: %v %v", info.Mode(), err)
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", p, info.Mode(), err)
		}
	}
	again, err := w.WriteExport("pipeline", at, []ExportFile{{Ext: "svg", Data: []byte("new")}, {Ext: "txt", Data: []byte("new")}})
	if err != nil || !strings.HasSuffix(again[0], "pipeline-2026-03-04-050607-2.svg") {
		t.Fatalf("second write in the same second: %q %v", again, err)
	}
	if b, _ := os.ReadFile(paths[0]); string(b) != "<svg/>" {
		t.Errorf("the first picture was overwritten: %q", b)
	}
}

func TestWriteExportTightensTheFolderAndRefusesALink(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	if err := os.MkdirAll(w.ExportsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(w.ExportsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteExport("pipeline", time.Now(), []ExportFile{{Ext: "txt", Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(w.ExportsDir()); info.Mode().Perm() != 0o700 {
		t.Errorf("folder left at %v", info.Mode().Perm())
	}
	other := t.TempDir()
	linked := Open(t.TempDir())
	if err := os.Symlink(other, linked.ExportsDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := linked.WriteExport("pipeline", time.Now(), []ExportFile{{Ext: "txt", Data: []byte("x")}}); err == nil {
		t.Error("wrote through a linked exports folder")
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 {
		t.Errorf("files appeared behind the link: %v", entries)
	}
}

func TestWriteExportRefusesOddNames(t *testing.T) {
	w := Open(t.TempDir())
	for _, c := range []struct{ name, ext string }{{"../up", "txt"}, {"pipeline", "../x"}, {"", "txt"}, {"pipe line", "txt"}, {"pipeline", "SVG"}} {
		if _, err := w.WriteExport(c.name, time.Now(), []ExportFile{{Ext: c.ext, Data: []byte("x")}}); err == nil {
			t.Errorf("%q.%q was written", c.name, c.ext)
		}
	}
	if _, err := os.Stat(w.ExportsDir()); !os.IsNotExist(err) {
		t.Errorf("the exports folder was made for a refused name: %v", err)
	}
}
