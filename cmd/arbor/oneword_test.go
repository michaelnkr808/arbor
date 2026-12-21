package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// One word: everything a person reads says "identity", never "craft" (the old
// word). Owner-facing text is every string literal in the non-test Go files
// (notices, refusals, titles, help, key table, the lines added to agents'
// prompts) and every line of README.md, SPEC.md and docs/. This test fails on
// the word "craft" in any of them, except the listed places where the old
// word is the point: the old command and flag spelling, the stored names
// (the craft-drafts folder, the "craft" request kind and field) and the one
// sentence in docs/reference/agents.md that says older versions called an
// identity a craft. Identifiers and comments are not owner-facing and are not
// checked.
var oldWord = regexp.MustCompile("(?i)\\bcraft")

func oldWordAllowed(s string) bool {
	switch s {
	case "craft", "--craft": // the old command word, the old flag, the stored request kind
		return true
	}
	// The stored folder name, and the one usage line that names the old command.
	s = strings.ReplaceAll(s, "craft-drafts", "")
	s = strings.ReplaceAll(s, "arbor craft is the old name of arbor identity", "")
	s = strings.ReplaceAll(s, "the old name of --identity", "")
	return !oldWord.MatchString(s)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestNoOwnerFacingStringSaysCraft(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == ".claude" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || oldWordAllowed(s) {
				return true
			}
			if strings.HasPrefix(s, "json:") || strings.Contains(s, "json:\"craft") {
				return true
			}
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s:%s says craft: %.100q", rel, fset.Position(lit.Pos()), s)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNoDocSaysCraft(t *testing.T) {
	root := repoRoot(t)
	var docs []string
	docs = append(docs, filepath.Join(root, "README.md"), filepath.Join(root, "SPEC.md"))
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
			docs = append(docs, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range docs {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			// The one sentence that says what older versions called it.
			line = strings.ReplaceAll(line, "older versions of Arbor called an identity a craft; the old commands `arbor craft propose` and `--craft` still work", "")
			line = strings.ReplaceAll(line, "craft-drafts", "")
			if oldWord.MatchString(line) {
				rel, _ := filepath.Rel(root, p)
				t.Errorf("%s:%d says craft: %.100q", rel, i+1, line)
			}
		}
	}
}
