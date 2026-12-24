package agycli

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestBeganSaysWhichConversationsStartedInAFolder(t *testing.T) {
	since := time.Now().Add(-time.Hour).Truncate(time.Second)
	early, late := since.Add(-time.Minute), since.Add(time.Minute)
	for _, c := range []struct {
		name  string
		write func(t *testing.T, agy, dir string)
		ended []string
		want  []string
		fails bool
	}{
		{"nothing written", func(*testing.T, string, string) {}, nil, nil, false},
		{"one from before", func(t *testing.T, agy, dir string) {
			lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, early)
			conversation(t, agy, idA, early)
		}, nil, nil, false},
		{"one since", func(t *testing.T, agy, dir string) {
			lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, late)
			conversation(t, agy, idA, late)
		}, nil, []string{idA}, false},
		{"one since that a record left", func(t *testing.T, agy, dir string) {
			lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, late)
			conversation(t, agy, idA, late)
		}, []string{idA}, nil, false},
		{"one since in another folder", func(t *testing.T, agy, _ string) {
			lastList(t, agy, `{"/elsewhere": "`+idA+`"}`, late)
			conversation(t, agy, idA, late)
		}, nil, nil, false},
		{"one since that names no folder", func(t *testing.T, agy, _ string) {
			lastList(t, agy, "{}", late)
			conversation(t, agy, idA, late)
		}, nil, nil, false},
		{"two elsewhere, one of them unlisted, and its own", func(t *testing.T, agy, dir string) {
			lastList(t, agy, `{"/elsewhere": "`+idB+`", "`+dir+`": "`+idA+`"}`, late)
			conversation(t, agy, idA, late)
			conversation(t, agy, idB, late)
			conversation(t, agy, "11111111-2222-4333-8444-555555555555", late)
		}, nil, []string{idA}, false},
		{"a list that can't be read", func(t *testing.T, agy, _ string) { lastList(t, agy, "{", late) }, nil, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			agy, dir := t.TempDir(), t.TempDir()
			c.write(t, agy, dir)
			got, err := Began(agy, dir, since, c.ended)
			if !slices.Equal(got, c.want) || (err != nil) != c.fails {
				t.Errorf("began %q, err %v", got, err)
			}
		})
	}
	if _, err := Began(filepath.Join(t.TempDir(), "none"), t.TempDir(), since, nil); err != nil {
		t.Errorf("no folder of its own: %v", err)
	}
}
