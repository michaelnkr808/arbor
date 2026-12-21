package sqlread

import (
	"encoding/binary"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func touchRow(r *Row) bool {
	for i := range 12 {
		r.Int(i)
		r.Float(i)
		r.Text(i)
		r.Blob(i)
		r.Null(i)
	}
	return true
}

func readEverything(path string) {
	d, err := openFile(path)
	if err != nil {
		return
	}
	defer d.Close()
	var names []string
	d.walk(1, -1, false, 0, map[uint32]bool{}, func(r *Row) bool {
		touchRow(r)
		if name, ok := r.Text(1); ok && len(names) < 16 {
			names = append(names, name)
		}
		return true
	})
	for _, name := range names {
		tb, err := d.table(name)
		if err != nil {
			continue
		}
		tb.rows(false, touchRow)
		tb.rows(true, touchRow)
	}
}

func tinyDB(payload []byte) []byte {
	page := make([]byte, 512)
	copy(page, "SQLite format 3\x00")
	binary.BigEndian.PutUint16(page[16:], 512)
	page[18], page[19], page[21], page[22], page[23] = 1, 1, 64, 32, 32
	binary.BigEndian.PutUint32(page[24:], 1)
	binary.BigEndian.PutUint32(page[28:], 1)
	binary.BigEndian.PutUint32(page[92:], 1)
	cell := append(binary.AppendUvarint(nil, uint64(len(payload))), 1)
	cell = append(cell, payload...)
	at := len(page) - len(cell)
	copy(page[at:], cell)
	page[100] = 13
	binary.BigEndian.PutUint16(page[103:], 1)
	binary.BigEndian.PutUint16(page[105:], uint16(at))
	binary.BigEndian.PutUint16(page[108:], uint16(at))
	return page
}

func hugeColumn() []byte {
	header := []byte{19, 0}
	for range 9 {
		header = append(header, 0xff)
	}
	for range 8 {
		header = append(header, 0)
	}
	return tinyDB(header)
}

func writeTemp(t *testing.T, db, wal []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.db")
	if err := os.WriteFile(path, db, 0o600); err != nil {
		t.Fatal(err)
	}
	if len(wal) > 0 {
		if err := os.WriteFile(path+"-wal", wal, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func fixtureBytes(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHugeColumnSizeIsRefused(t *testing.T) {
	path := writeTemp(t, hugeColumn(), nil)
	readEverything(path)
	d := open(t, path)
	if _, err := d.Table("x"); err == nil {
		t.Error("a column larger than its record was read")
	}
	p := payload{d: d, buf: make([]byte, 4), total: 4}
	if _, err := p.bytes(2, int(^uint(0)>>1)); err == nil {
		t.Error("a length that wraps past the end was taken")
	}
}

func TestGuardsTurnAPanicIntoAnError(t *testing.T) {
	if err := guarded(func() error { panic("broken") }); err != ErrCorrupt {
		t.Errorf("err %v", err)
	}
	path := writeTemp(t, fixtureBytes(t, "plain.db"), nil)
	if err := Read(path, func(d *DB) error { panic("broken") }); err != ErrCorrupt {
		t.Errorf("Read: err %v", err)
	}
}

func FuzzRead(f *testing.F) {
	f.Add(fixtureBytes(f, "plain.db"), []byte(nil))
	f.Add(fixtureBytes(f, "wal.db"), fixtureBytes(f, "wal.db-wal"))
	f.Add(fixtureBytes(f, "reset.db"), []byte(nil))
	f.Add(hugeColumn(), []byte(nil))
	f.Fuzz(func(t *testing.T, db, wal []byte) {
		readEverything(writeTemp(t, db, wal))
	})
}

func TestDamagedFilesNeverPanic(t *testing.T) {
	plain, base, wal := fixtureBytes(t, "plain.db"), fixtureBytes(t, "wal.db"), fixtureBytes(t, "wal.db-wal")
	rng := rand.New(rand.NewPCG(1, 2))
	dir := t.TempDir()
	deadline := time.Now().Add(time.Second)
	for i := 0; i < 2000 && time.Now().Before(deadline); i++ {
		db, log := plain, []byte(nil)
		if i%2 == 1 {
			db, log = base, wal
		}
		db = append([]byte(nil), db...)
		log = append([]byte(nil), log...)
		target := &db
		if len(log) > 0 && rng.IntN(2) == 0 {
			target = &log
		}
		for range 1 + rng.IntN(8) {
			at := rng.IntN(min(len(*target), 4096))
			if rng.IntN(4) == 0 {
				at = rng.IntN(len(*target))
			}
			(*target)[at] = byte(rng.IntN(256))
		}
		path := filepath.Join(dir, "m.db")
		os.Remove(path + "-wal")
		if err := os.WriteFile(path, db, 0o600); err != nil {
			t.Fatal(err)
		}
		if len(log) > 0 {
			if err := os.WriteFile(path+"-wal", log, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		readEverything(path)
	}
}
