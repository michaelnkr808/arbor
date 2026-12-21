package sqlread

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, path string) *DB {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(d.Close)
	return d
}

func table(t *testing.T, d *DB, name string) *Table {
	t.Helper()
	tb, err := d.Table(name)
	if err != nil {
		t.Fatalf("table %s: %v", name, err)
	}
	return tb
}

func TestReadsEveryRowInOrder(t *testing.T) {
	tb := table(t, open(t, "testdata/plain.db"), "item")
	var ids []int64
	if err := tb.Rows(false, func(r *Row) bool {
		ids = append(ids, r.ID)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 302 || ids[0] != 1 || ids[299] != 300 || ids[300] != 400 || ids[301] != 401 {
		t.Fatalf("read %d rows: first %v last %v", len(ids), ids[:3], ids[len(ids)-3:])
	}
	var back []int64
	if err := tb.Rows(true, func(r *Row) bool {
		back = append(back, r.ID)
		return len(back) < 3
	}); err != nil {
		t.Fatal(err)
	}
	if len(back) != 3 || back[0] != 401 || back[1] != 400 || back[2] != 300 {
		t.Errorf("newest first gave %v", back)
	}
}

func TestReadsEachKindOfValue(t *testing.T) {
	tb := table(t, open(t, "testdata/plain.db"), "item")
	values := []int64{0, 1, -1, 127, -128, 32767, -32768, 8388607, -8388608, 2147483647, -2147483648, 140737488355327, -140737488355328, 9223372036854775807, -9223372036854775808}
	id, name, n, f, b, big := tb.Col("id"), tb.Col("name"), tb.Col("n"), tb.Col("f"), tb.Col("b"), tb.Col("big")
	if id != 0 || name != 1 || big != 5 || tb.Col("missing") != -1 {
		t.Fatalf("columns: %v", tb.cols)
	}
	seen := 0
	err := tb.Rows(false, func(r *Row) bool {
		got, ok := r.Int(id)
		if !ok || got != r.ID {
			t.Errorf("row %d: id column %d %v", r.ID, got, ok)
		}
		switch {
		case r.ID <= 300:
			seen++
			if s, _ := r.Text(name); s != "item-"+itoa(r.ID) {
				t.Errorf("row %d name %q", r.ID, s)
			}
			if v, ok := r.Int(n); !ok || v != values[r.ID%int64(len(values))] {
				t.Errorf("row %d n = %d %v", r.ID, v, ok)
			}
			if v, ok := r.Float(f); !ok || v != float64(r.ID)/4 {
				t.Errorf("row %d f = %v %v", r.ID, v, ok)
			}
			if v, ok := r.Blob(b); !ok || len(v) != 3 || v[0] != byte(r.ID%256) || v[2] != 255 {
				t.Errorf("row %d b = %v %v", r.ID, v, ok)
			}
			if r.ID == 7 {
				s, ok := r.Text(big)
				if !ok || len(s) != 5000 || s[:3] != "abc" || s[4999] != byte('a'+4999%26) {
					t.Errorf("the overflowing text came back as %d bytes", len(s))
				}
			} else if !r.Null(big) {
				t.Errorf("row %d big is not NULL", r.ID)
			}
		case r.ID == 400:
			if !r.Null(n) || !r.Null(f) || !r.Null(b) {
				t.Error("NULLs read as values")
			}
			if _, ok := r.Int(n); ok {
				t.Error("a NULL read as an integer")
			}
		case r.ID == 401:
			if v, ok := r.Float(f); !ok || v != 3 {
				t.Errorf("a whole real read as %v %v", v, ok)
			}
			if v, ok := r.Blob(b); !ok || len(v) != 0 {
				t.Errorf("an empty blob read as %v %v", v, ok)
			}
			if v, ok := r.Text(big); !ok || v != "" {
				t.Errorf("an empty text read as %q %v", v, ok)
			}
			if _, ok := r.Text(n); ok {
				t.Error("an integer read as text")
			}
			if _, ok := r.Int(42); ok {
				t.Error("a column past the record read as a value")
			}
		}
		return true
	})
	if err != nil || seen != 300 {
		t.Fatalf("%d rows, %v", seen, err)
	}
}

func itoa(n int64) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestTextKeyedTable(t *testing.T) {
	tb := table(t, open(t, "testdata/plain.db"), "kv")
	got := map[string]string{}
	if err := tb.Rows(false, func(r *Row) bool {
		k, _ := r.Text(tb.Col("key"))
		v, _ := r.Text(tb.Col("value"))
		got[k] = v
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["alpha"] != "one" || got["beta"] != "two" {
		t.Errorf("kv = %v", got)
	}
}

func TestRefusesWhatItCannotRead(t *testing.T) {
	d := open(t, "testdata/plain.db")
	if _, err := d.Table("wr"); !errors.Is(err, ErrNoTable) {
		t.Errorf("a table without rowids: %v", err)
	}
	if _, err := d.Table("item_name"); !errors.Is(err, ErrNoTable) {
		t.Errorf("an index read as a table: %v", err)
	}
	if _, err := d.Table("nothing"); !errors.Is(err, ErrNoTable) {
		t.Errorf("a missing table: %v", err)
	}
	dir := t.TempDir()
	text := filepath.Join(dir, "text.db")
	if err := os.WriteFile(text, []byte(strings.Repeat("not a database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(text); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a text file: %v", err)
	}
	if _, err := Open(filepath.Join(dir, "none.db")); err == nil {
		t.Error("a missing file opened")
	}
}

func TestBrokenPagesFailInsteadOfLooping(t *testing.T) {
	data, err := os.ReadFile("testdata/plain.db")
	if err != nil {
		t.Fatal(err)
	}
	d := open(t, "testdata/plain.db")
	tb := table(t, d, "item")
	broken := append([]byte(nil), data...)
	root := int(tb.root-1) * d.pageSize
	broken[root] = 0x42
	path := filepath.Join(t.TempDir(), "broken.db")
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	bd := open(t, path)
	btb := table(t, bd, "item")
	if err := btb.Rows(false, func(*Row) bool { return true }); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a page of no known kind: %v", err)
	}
}

func copyFixture(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, n), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func notes(t *testing.T, path string) map[int64]string {
	t.Helper()
	tb := table(t, open(t, path), "note")
	out := map[int64]string{}
	if err := tb.Rows(false, func(r *Row) bool {
		out[r.ID], _ = r.Text(tb.Col("text"))
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReadsCommittedFramesOfTheLog(t *testing.T) {
	got := notes(t, "testdata/wal.db")
	if len(got) != 40 || got[2] != "changed" || got[40] != "note-40" || got[1] != "one" {
		t.Errorf("with the log: %d rows, 2=%q 40=%q", len(got), got[2], got[40])
	}
	dir := copyFixture(t, "wal.db")
	alone := notes(t, filepath.Join(dir, "wal.db"))
	if len(alone) != 3 || alone[2] != "two" {
		t.Errorf("without the log: %v", alone)
	}
}

func TestTornLogTailIsLeftOut(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	wal := filepath.Join(dir, "wal.db-wal")
	data, err := os.ReadFile(wal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wal, data[:len(data)-10], 0o600); err != nil {
		t.Fatal(err)
	}
	got := notes(t, filepath.Join(dir, "wal.db"))
	if len(got) != 40 || got[2] != "two" {
		t.Errorf("a torn last commit: %d rows, 2=%q", len(got), got[2])
	}
	frame := 24 + 512
	last := len(data) - frame
	bad := append([]byte(nil), data...)
	bad[last+20] ^= 0xff
	if err := os.WriteFile(wal, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	got = notes(t, filepath.Join(dir, "wal.db"))
	if got[2] != "two" || len(got) != 40 {
		t.Errorf("a frame with a bad checksum: %d rows, 2=%q", len(got), got[2])
	}
	old := append([]byte(nil), data...)
	old[last+8] ^= 0xff
	if err := os.WriteFile(wal, old, 0o600); err != nil {
		t.Fatal(err)
	}
	got = notes(t, filepath.Join(dir, "wal.db"))
	if got[2] != "two" {
		t.Errorf("a frame from an earlier log: 2=%q", got[2])
	}
	head := append([]byte(nil), data...)
	head[12] ^= 0xff
	if err := os.WriteFile(wal, head, 0o600); err != nil {
		t.Fatal(err)
	}
	got = notes(t, filepath.Join(dir, "wal.db"))
	if len(got) != 3 {
		t.Errorf("a log whose header fails its checksum was used: %d rows", len(got))
	}
}

func TestNeverWrites(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	before := map[string]os.FileInfo{}
	for _, n := range []string{"wal.db", "wal.db-wal"} {
		st, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		before[n] = st
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	for _, n := range []string{"wal.db", "wal.db-wal"} {
		if err := os.Chmod(filepath.Join(dir, n), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	if got := notes(t, filepath.Join(dir, "wal.db")); len(got) != 40 {
		t.Fatalf("read-only files: %d rows", len(got))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("reading left %d files", len(entries))
	}
	for n, st := range before {
		now, err := os.Stat(filepath.Join(dir, n))
		if err != nil || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
			t.Errorf("%s changed", n)
		}
	}
}

func TestColumnsOfCreateStatements(t *testing.T) {
	cases := []struct {
		sql   string
		names []string
		alias int
	}{
		{"CREATE TABLE `steps` (`idx` integer,`step_type` integer NOT NULL DEFAULT 0,`metadata` blob,PRIMARY KEY (`idx`))", []string{"idx", "step_type", "metadata"}, 0},
		{"CREATE TABLE t (a TEXT, \"b c\" INTEGER PRIMARY KEY, [d] text DEFAULT 'x,y', e REAL CHECK (e > 0), CONSTRAINT k UNIQUE (a, d))", []string{"a", "b c", "d", "e"}, 1},
		{"CREATE TABLE s (`id` text PRIMARY KEY, `n` integer, CONSTRAINT `fk` FOREIGN KEY (`n`) REFERENCES `o`(`id`) ON DELETE CASCADE)", []string{"id", "n"}, -1},
		{"CREATE TABLE d (x integer PRIMARY KEY DESC, y)", []string{"x", "y"}, -1},
		{"CREATE TABLE p (a integer, b integer, PRIMARY KEY (a, b))", []string{"a", "b"}, -1},
	}
	for _, c := range cases {
		cols, alias, ok := columns(c.sql)
		if !ok || alias != c.alias || len(cols) != len(c.names) {
			t.Errorf("%s: %v alias %d ok %v", c.sql, cols, alias, ok)
			continue
		}
		for i, n := range c.names {
			if cols[n] != i {
				t.Errorf("%s: %s at %d, want %d", c.sql, n, cols[n], i)
			}
		}
	}
	if _, _, ok := columns("CREATE TABLE w (a PRIMARY KEY) WITHOUT ROWID"); ok {
		t.Error("a table without rowids was taken")
	}
}
