package sqlread

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func readNotes(d *DB) (map[int64]string, error) {
	tb, err := d.Table("note")
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	err = tb.Rows(false, func(r *Row) bool {
		out[r.ID], _ = r.Text(tb.Col("text"))
		return true
	})
	return out, err
}

func flipSalt(t *testing.T, wal string) {
	t.Helper()
	data, err := os.ReadFile(wal)
	if err != nil {
		t.Fatal(err)
	}
	data[16]++
	if err := os.WriteFile(wal, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFramesComeFromTheLogAsItWasRead(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	path := filepath.Join(dir, "wal.db")
	d := open(t, path)
	st, err := os.Stat(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-wal", make([]byte, st.Size()), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readNotes(d)
	if err != nil || len(got) != 40 || got[2] != "changed" || got[40] != "note-40" {
		t.Errorf("after the log was overwritten: %d rows, 2=%q, err %v", len(got), got[2], err)
	}
}

func TestReadsAgainWhenTheLogIsResetMidRead(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal", "reset.db")
	path := filepath.Join(dir, "wal.db")
	calls := 0
	var got map[int64]string
	err := Read(path, func(d *DB) error {
		calls++
		tb, err := d.Table("note")
		if err != nil {
			return err
		}
		got = map[int64]string{}
		err = tb.Rows(false, func(r *Row) bool {
			got[r.ID], _ = r.Text(tb.Col("text"))
			if calls == 1 && r.ID == 3 {
				if err := os.Rename(filepath.Join(dir, "reset.db"), path); err != nil {
					t.Error(err)
				}
				if err := os.Remove(path + "-wal"); err != nil {
					t.Error(err)
				}
			}
			return true
		})
		return err
	})
	if err != nil || calls != 2 || len(got) != 41 || got[41] != "after-reset" || got[2] != "changed" {
		t.Errorf("calls %d, %d rows, 41=%q, err %v", calls, len(got), got[41], err)
	}
}

func TestReadsAgainWhenTheLogStartsOverMidRead(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	path := filepath.Join(dir, "wal.db")
	calls := 0
	err := Read(path, func(d *DB) error {
		calls++
		if calls == 1 {
			flipSalt(t, path+"-wal")
		}
		_, err := readNotes(d)
		return err
	})
	if err != nil || calls != 2 {
		t.Errorf("calls %d, err %v", calls, err)
	}
}

func TestGivesUpWhenTheFileKeepsChanging(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	path := filepath.Join(dir, "wal.db")
	calls := 0
	err := Read(path, func(d *DB) error {
		calls++
		flipSalt(t, path+"-wal")
		return nil
	})
	if !errors.Is(err, ErrChanged) || calls != maxTries {
		t.Errorf("calls %d, err %v", calls, err)
	}
}

func TestStampFollowsTheLog(t *testing.T) {
	dir := copyFixture(t, "wal.db", "wal.db-wal")
	path := filepath.Join(dir, "wal.db")
	first := Stamp(path)
	if first == "" || first != Stamp(path) {
		t.Fatalf("stamp %q", first)
	}
	flipSalt(t, path+"-wal")
	if Stamp(path) == first {
		t.Error("a new log salt kept the stamp")
	}
	if Stamp(filepath.Join(dir, "none.db")) != "" {
		t.Error("a missing file has a stamp")
	}
}
