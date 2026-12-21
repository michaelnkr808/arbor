package setupscan

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWriteWrapsAtWordsAndNoLineStartsWithPunctuation(t *testing.T) {
	r := Report{Folders: []Folder{{Path: "/work/webapp", Git: true, Tick: true, ImportsOldSession: true}}}
	for width := 40; width <= 130; width++ {
		var b bytes.Buffer
		Write(&b, r, "/home/u", time.Now(), WriteOptions{Asking: true, Width: width})
		for _, line := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			if t2 := strings.TrimSpace(line); t2 != "" && strings.ContainsRune(",;:.)", rune(t2[0])) {
				t.Fatalf("width %d: line starts with punctuation: %q", width, line)
			}
			if utf8.RuneCountInString(line) > width && strings.Contains(strings.TrimSpace(line), " ") {
				t.Fatalf("width %d: line is %d wide: %q", width, utf8.RuneCountInString(line), line)
			}
		}
	}
}
