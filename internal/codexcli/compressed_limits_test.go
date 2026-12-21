package codexcli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestCompressedThreadWithHugeWindowIsNotRead(t *testing.T) {
	home := t.TempDir()
	day := filepath.Join(home, "sessions", "2026", "09", "18")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil, zstd.WithWindowSize(1<<28), zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(compressedLn)
	for len(body) < 80<<20 {
		body = append(body, body[:len(compressedLn)]...)
	}
	path := filepath.Join(day, "rollout-2026-09-18T23-14-20-"+compressedID+".jsonl.zst")
	if err := os.WriteFile(path, enc.EncodeAll(body, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if th := ReadThread(path); th.ID != "" {
		t.Fatalf("read a thread past the window cap: %+v", th)
	}
}

func TestNewestLeavesOutCompressed(t *testing.T) {
	home := t.TempDir()
	writeCompressed(t, home)
	if got := Newest(home); len(got) != 0 {
		t.Fatalf("Newest = %+v", got)
	}
}
