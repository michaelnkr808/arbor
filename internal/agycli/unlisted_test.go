package agycli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestUnlistedNamesOnlyConversationsWrittenSinceThatNoFolderLists(t *testing.T) {
	agy, since := t.TempDir(), time.Now().Add(-time.Minute)
	id := func(c string) string { return c + "aaaaaaa-0000-4000-8000-000000000001" }
	write := func(path, text string, at time.Time) {
		path = filepath.Join(agy, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"a", "b", "c", "d"} {
		at := time.Now()
		if c == "b" {
			at = since.Add(-time.Hour)
		}
		write("conversations/"+id(c)+".db", "x", at)
	}
	write("conversations/notes.db", "x", time.Now())
	if got := Unlisted(agy, since, nil); len(got) != 0 {
		t.Errorf("with no list: %q", got)
	}
	write("cache/last_conversations.json", `{"/elsewhere": "`+id("c")+`"}`, time.Now())
	if got := Unlisted(agy, since, []string{id("d")}); !slices.Equal(got, []string{id("a")}) {
		t.Errorf("unlisted %q", got)
	}
}
