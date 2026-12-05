package common

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// folderFixture makes a home with a few folders, a file and a hidden folder.
func folderFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, d := range []string{"code", "config", "cool", "docs", ".secret", "many"} {
		if err := os.Mkdir(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "codefile.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestCompleteFolderLongestCommonPrefix(t *testing.T) {
	home := folderFixture(t)
	text, names := CompleteFolder("~/c", home)
	if text != "~/co" {
		t.Errorf("text = %q, want ~/co", text)
	}
	if want := []string{"code", "config", "cool"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v (the file must not match)", names, want)
	}
}

func TestCompleteFolderSingleMatchGetsSlash(t *testing.T) {
	home := folderFixture(t)
	if text, _ := CompleteFolder("~/do", home); text != "~/docs/" {
		t.Errorf("text = %q, want ~/docs/", text)
	}
	if text, _ := CompleteFolder("~", home); text != "~/" {
		t.Errorf("text = %q, want ~/", text)
	}
}

func TestCompleteFolderHiddenOnlyWithDot(t *testing.T) {
	home := folderFixture(t)
	if _, names := CompleteFolder("~/", home); len(names) != 0 && contains(names, ".secret") {
		t.Errorf("hidden folder listed without a dot: %v", names)
	}
	if text, _ := CompleteFolder("~/.", home); text != "~/.secret/" {
		t.Errorf("text = %q, want ~/.secret/", text)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestCompleteFolderNoMatchLeavesText(t *testing.T) {
	home := folderFixture(t)
	if text, names := CompleteFolder("~/zzz", home); text != "~/zzz" || len(names) != 0 {
		t.Errorf("got %q %v", text, names)
	}
	if text, _ := CompleteFolder("/no/such/place/x", home); text != "/no/such/place/x" {
		t.Errorf("text = %q", text)
	}
}

func TestFolderTabSecondPressListsEight(t *testing.T) {
	home := t.TempDir()
	for i := 0; i < 11; i++ {
		if err := os.Mkdir(filepath.Join(home, "proj"+string(rune('a'+i))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var tab FolderTab
	text := tab.Press("~/p", home)
	if text != "~/proj" || len(tab.Matches) != 0 {
		t.Fatalf("first Tab: %q, matches %v (should complete only)", text, tab.Matches)
	}
	text = tab.Press(text, home)
	if text != "~/proj" {
		t.Errorf("second Tab changed the text: %q", text)
	}
	if len(tab.Matches) != 9 || tab.Matches[0] != "proja/" || !strings.Contains(tab.Matches[8], "3 more") {
		t.Errorf("matches = %v, want 8 names and a 3 more line", tab.Matches)
	}
	tab.Clear()
	if len(tab.Matches) != 0 {
		t.Error("Clear left matches")
	}
}

func TestCompleteFolderAccentedNamesStopAtCharacterBoundary(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"café", "cafè"} {
		if err := os.Mkdir(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	text, names := CompleteFolder("~/caf", home)
	if text != "~/caf" {
		t.Errorf("text = %q, want ~/caf", text)
	}
	if len(names) != 2 {
		t.Errorf("names = %v, want both accented folders", names)
	}
	if got := commonPrefix([]string{"café", "cafè"}); got != "caf" {
		t.Errorf("commonPrefix = %q, want caf", got)
	}
	if got := commonPrefix([]string{"café", "café-x"}); got != "café" {
		t.Errorf("commonPrefix = %q, want café", got)
	}
	if !utf8.ValidString(commonPrefix([]string{"éa", "éb", "ée"})) {
		t.Error("commonPrefix returned invalid UTF-8")
	}
}

func TestCompleteFolderFindsMatchPastFirst2000(t *testing.T) {
	home := t.TempDir()
	// 3000 folders that do not match, then 50 that do. The old code read only
	// the first 2000 entries in whatever order the OS gave, so some of the 50
	// were cut off.
	for i := 0; i < 3000; i++ {
		if err := os.Mkdir(filepath.Join(home, fmt.Sprintf("a%05d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("zz-%02d", i)
		want = append(want, name)
		if err := os.Mkdir(filepath.Join(home, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := matchingFolders(home, "zz")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matchingFolders found %d of %d matches past the first 2000 entries", len(got), len(want))
	}
}
