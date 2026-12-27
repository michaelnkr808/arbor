package testkit

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

type TestIndex struct {
	root string
	dirs map[string]map[string]testFunc
}

type testFunc struct {
	text  string
	calls []string
}

func NewTestIndex(root string) *TestIndex {
	return &TestIndex{root: root, dirs: map[string]map[string]testFunc{}}
}

func (x *TestIndex) Text(dir, name string) (string, error) {
	funcs, err := x.read(dir)
	if err != nil {
		return "", err
	}
	if _, ok := funcs[name]; !ok {
		return "", fmt.Errorf("%s has no test %s", dir, name)
	}
	var out strings.Builder
	seen := map[string]bool{name: true}
	for layer, depth := []string{name}, 0; len(layer) > 0 && depth < 3; depth++ {
		var next []string
		for _, n := range layer {
			f := funcs[n]
			out.WriteString(f.text + "\n")
			for _, call := range f.calls {
				if _, ok := funcs[call]; ok && !seen[call] {
					seen[call] = true
					next = append(next, call)
				}
			}
		}
		layer = next
	}
	return out.String(), nil
}

func (x *TestIndex) read(dir string) (map[string]testFunc, error) {
	if funcs, ok := x.dirs[dir]; ok {
		return funcs, nil
	}
	path := filepath.Join(x.root, filepath.FromSlash(dir))
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	funcs := map[string]testFunc{}
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(path, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			var text bytes.Buffer
			if err := printer.Fprint(&text, fset, fn); err != nil {
				return nil, err
			}
			f := testFunc{text: text.String()}
			ast.Inspect(fn, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					f.calls = append(f.calls, id.Name)
				}
				return true
			})
			funcs[fn.Name.Name] = f
		}
	}
	x.dirs[dir] = funcs
	return funcs, nil
}
