package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheSameFilesPackToTheSameBytes(t *testing.T) {
	when := time.Unix(1700000000, 0).UTC()
	var got [2][]byte
	for i := range got {
		dir := t.TempDir()
		prog, text := filepath.Join(dir, "arbor"), filepath.Join(dir, "LICENSE")
		for path, mode := range map[string]os.FileMode{prog: 0o700 | os.FileMode(i)<<3, text: 0o600 | os.FileMode(i)<<2} {
			if err := os.WriteFile(path, []byte("the "+filepath.Base(path)), mode); err != nil {
				t.Fatal(err)
			}
			touched := time.Now().Add(time.Duration(i) * time.Hour)
			if err := os.Chtimes(path, touched, touched); err != nil {
				t.Fatal(err)
			}
		}
		out := filepath.Join(dir, "out.tar.gz")
		if err := run([]string{out, "1700000000", prog, text}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		got[i] = b
	}
	if !bytes.Equal(got[0], got[1]) {
		t.Fatal("two packs of the same files differ")
	}
	zr, err := gzip.NewReader(bytes.NewReader(got[0]))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	for _, want := range []struct {
		name string
		mode int64
	}{{"arbor", 0o755}, {"LICENSE", 0o644}} {
		h, err := tr.Next()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		if h.Name != want.name || h.Mode != want.mode || !h.ModTime.Equal(when) || h.Uid != 0 || h.Uname != "" || string(body) != "the "+want.name {
			t.Errorf("entry %+v holds %q, want %s with mode %o", h, body, want.name, want.mode)
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("more than the two files: %v", err)
	}
}
