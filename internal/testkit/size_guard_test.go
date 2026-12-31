package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sizeLimits = []struct {
	dir, name       string
	methods, fields int
}{
	{"internal/agentsview", "State", 1188, 23},
	{"internal/app", "Model", 1067, 100},
}

func receiverName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return receiverName(e.X)
	case *ast.ParenExpr:
		return receiverName(e.X)
	case *ast.IndexExpr:
		return receiverName(e.X)
	case *ast.IndexListExpr:
		return receiverName(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

func sizeOf(files []*ast.File, name string) (methods, fields int, found bool) {
	for _, file := range files {
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv != nil && len(decl.Recv.List) == 1 && receiverName(decl.Recv.List[0].Type) == name {
					methods++
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name.Name != name {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					found = true
					for _, field := range st.Fields.List {
						fields += max(1, len(field.Names))
					}
				}
			}
		}
	}
	return methods, fields, found
}

func packageFiles(t *testing.T, dir string) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return files
}

func TestTheBigTypesOnlyGetSmaller(t *testing.T) {
	root := moduleRoot(t)
	for _, limit := range sizeLimits {
		typeName := limit.dir + "." + limit.name
		methods, fields, found := sizeOf(packageFiles(t, filepath.Join(root, limit.dir)), limit.name)
		if !found {
			t.Errorf("%s: no struct of that name was found", typeName)
			continue
		}
		for _, c := range []struct {
			what       string
			got, limit int
		}{
			{"methods", methods, limit.methods},
			{"fields", fields, limit.fields},
		} {
			switch {
			case c.got > c.limit:
				t.Errorf("%s has %d %s, the limit is %d. Put the new code in a smaller type of its own instead of raising the limit.", typeName, c.got, c.what, c.limit)
			case c.got < c.limit:
				t.Errorf("%s has %d %s, the limit is %d. Lower the limit to %d, so that it only ever goes down.", typeName, c.got, c.what, c.limit, c.got)
			}
		}
	}
}

func TestMethodsAndFieldsAreCountedInEveryForm(t *testing.T) {
	src := `package x
type T[K any] struct {
	a, b, c int
	Embedded
	*pkg.Other
	d func(x, y int)
}
type U struct{ e int }
func (t T[K]) Value()      {}
func (t *T[K]) Pointer()   {}
func (*T[K]) Unnamed()     {}
func (u U) NotCounted()    {}
func Plain(t T[int])       {}`
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	methods, fields, found := sizeOf([]*ast.File{file}, "T")
	if !found || methods != 3 || fields != 6 {
		t.Errorf("found %v, %d methods, %d fields", found, methods, fields)
	}
	if _, _, found := sizeOf([]*ast.File{file}, "Missing"); found {
		t.Error("found a type that is not there")
	}
}
