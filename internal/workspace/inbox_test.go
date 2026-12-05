package workspace

import (
	"os"
	"strconv"
	"testing"
	"time"
)

// A dismissed key is kept across a new handle on the same home (a restart),
// the file is private, and only the newest keys are kept.
func TestInboxDismissSurvivesAndIsCapped(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	at := time.Unix(1_700_000_000, 0)
	if err := w.DismissInbox("pr:o/r#1:c1", at); err != nil {
		t.Fatal(err)
	}
	again := Open(home)
	keys, err := again.ReadInboxDismissed()
	if err != nil || !keys["pr:o/r#1:c1"] || keys["pr:o/r#1:c2"] {
		t.Fatalf("after a restart: %v %v", keys, err)
	}
	info, err := os.Stat(again.inboxDismissPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v %v", info, err)
	}
	for i := 0; i < maxInboxDismissed+10; i++ {
		if err := w.DismissInbox("flag:p:"+strconv.Itoa(i), at.Add(time.Duration(i+1)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	keys, _ = w.ReadInboxDismissed()
	if len(keys) != maxInboxDismissed || keys["pr:o/r#1:c1"] || !keys["flag:p:"+strconv.Itoa(maxInboxDismissed+9)] {
		t.Errorf("%d keys kept; the oldest kept %v", len(keys), keys["pr:o/r#1:c1"])
	}
	if err := w.DismissInbox("bad\nkey", at); err == nil {
		t.Error("a key with a newline was written")
	}
}

// A damaged file reads as none, with an error, and the next dismiss replaces it.
func TestInboxDismissDamagedFile(t *testing.T) {
	w := Open(t.TempDir())
	if err := os.WriteFile(w.inboxDismissPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if keys, err := w.ReadInboxDismissed(); err == nil || len(keys) != 0 {
		t.Errorf("damaged: %v %v", keys, err)
	}
	if err := w.DismissInbox("k", time.Now()); err != nil {
		t.Fatal(err)
	}
	if keys, err := w.ReadInboxDismissed(); err != nil || !keys["k"] {
		t.Errorf("after a dismiss: %v %v", keys, err)
	}
}
