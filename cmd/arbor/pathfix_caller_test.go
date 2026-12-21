package main

import (
	"strings"
	"testing"
)

func TestMergePathCallerFirstKeepsTheCallersFolderAheadOfSystemFolders(t *testing.T) {
	got := mergePathCallerFirst("/opt/homebrew/bin:/usr/bin:/bin", "/sandbox/bin:/usr/bin:/bin")
	if want := "/sandbox/bin:/opt/homebrew/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMergePathCallerFirstPutsLoginFoldersAheadOfBareSystemPath(t *testing.T) {
	got := mergePathCallerFirst("/opt/homebrew/bin:/Users/me/.local/bin:/usr/bin", "/usr/bin:/bin")
	if want := "/opt/homebrew/bin:/Users/me/.local/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMergePathCallerFirstAppendsWhenThereIsNoSystemFolder(t *testing.T) {
	got := mergePathCallerFirst("/opt/homebrew/bin:/usr/bin", "/sandbox/bin:/work/bin")
	if want := "/sandbox/bin:/work/bin:/opt/homebrew/bin:/usr/bin"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMergePathCallerFirstNeverRepeatsOrMovesAFolder(t *testing.T) {
	got := mergePathCallerFirst("/b:/a:/b:/usr/bin::/c", "/a::/x:/b:/a:/bin")
	if want := "/a:/x:/b:/usr/bin:/c:/bin"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	seen := map[string]bool{}
	for _, d := range strings.Split(got, ":") {
		if seen[d] {
			t.Fatalf("%q appears twice in %q", d, got)
		}
		seen[d] = true
	}
}

func TestRepairPathKeepsTheCallersStandInAheadOfALoginFolder(t *testing.T) {
	f := &fakePath{path: "/sandbox/bin:/usr/bin:/bin", found: map[string]string{"tmux": "/opt/homebrew/bin", "opencode": "/opt/homebrew/bin"}}
	f.reply = func(_, script string) []byte {
		return []byte("\n" + markerOf(script) + "/opt/homebrew/bin:/usr/bin:/bin\n")
	}
	if err := f.repair().repair([]string{"tmux"}); err != nil {
		t.Fatal(err)
	}
	if want := "/sandbox/bin:/opt/homebrew/bin:/usr/bin:/bin"; f.path != want {
		t.Fatalf("PATH is %q, want %q", f.path, want)
	}
}
