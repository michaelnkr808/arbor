package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Keys that moved behind the ":" palette must not still be named in
// user-facing text. This test reads every string in the program's own source
// (not tests, not the key table or the palette, which say where keys went)
// and fails on a sentence that gives a moved key its old meaning. The words to
// use instead are the palette's (":close", ":mute", ":review" ...), or the
// letters the key table still lists.
var movedKeyText = regexp.MustCompile(`(^|[^A-Za-z:\\])(s stops?|s to stop|Use s\b|d removes|d deletes|x kills?|x stops?|x does nothing|press x|x in the tree|v shows|m mutes|R reviews|Y run|t makes a task|e edits the note|e edit the note|the > key)\b`)

func TestNoMovedKeyTextInUserFacingStrings(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	seen := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && (name == ".git" || name == ".claude" || name == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			name == "keytable.go" || name == "palette.go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		seen++
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if m := movedKeyText.FindString(text); m != "" {
				t.Errorf("%s: %q still names a moved key (%q): say the palette word instead", fset.Position(lit.Pos()), text, strings.TrimSpace(m))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 100 {
		t.Fatalf("only %d source files were read; the walk is wrong", seen)
	}
}

func TestMovedKeyPatternCatchesTheOldTexts(t *testing.T) {
	for _, old := range []string{
		"In the Agents view: s stops, d removes.", "x kills Arbor's own agents", "Use s to stop", "press x in the tree to stop it",
		"m mutes notifications", "R reviews this branch", "e edits the note, t makes a task", "(the > key in the Agents view)",
	} {
		if !movedKeyText.MatchString(old) {
			t.Errorf("the pattern misses %q", old)
		}
	}
	for _, fine := range []string{":close closes it", ":review reviews this branch", "e edits the summary", "F shows it"} {
		if movedKeyText.MatchString(fine) {
			t.Errorf("the pattern flags %q", fine)
		}
	}
}
