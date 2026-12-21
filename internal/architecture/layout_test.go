package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Inspect all source files, including those for other platforms.
func TestPackageBoundaries(t *testing.T) {
	root := os.DirFS(filepath.Join("..", ".."))
	for _, dir := range []string{"sdk", "cmd"} {
		err := fs.WalkDir(root, dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			source, err := fs.ReadFile(root, path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			if dir == "sdk" {
				checkFacade(t, path, file)
			} else if file.Name.Name != "main" || path != "cmd/pi/main.go" {
				t.Errorf("%s: keep one executable in cmd/pi and move implementation to internal", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func checkFacade(t *testing.T, path string, file *ast.File) {
	t.Helper()
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch v := spec.(type) {
				case *ast.TypeSpec:
					if contract, ok := v.Type.(*ast.InterfaceType); ok && path == "sdk/agent/contracts.go" &&
						v.Name.IsExported() &&
						len(contract.Methods.List) > 0 {
						continue
					}
					if !v.Assign.IsValid() {
						t.Errorf("%s: %s must alias an internal type", path, v.Name)
					}
				case *ast.ValueSpec:
					for _, value := range v.Values {
						if _, ok := value.(*ast.SelectorExpr); !ok {
							t.Errorf("%s: forward constants and errors from internal", path)
						}
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv != nil || !d.Name.IsExported() || !isForwarder(d.Body) {
				t.Errorf("%s: %s must delegate to one internal function", path, d.Name)
			}
		}
	}
}

func isForwarder(body *ast.BlockStmt) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	var expr ast.Expr
	switch stmt := body.List[0].(type) {
	case *ast.ReturnStmt:
		if len(stmt.Results) != 1 {
			return false
		}
		expr = stmt.Results[0]
	case *ast.ExprStmt:
		expr = stmt.X
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	target := call.Fun
	if generic, ok := target.(*ast.IndexExpr); ok {
		target = generic.X
	}
	_, ok = target.(*ast.SelectorExpr)
	return ok
}
