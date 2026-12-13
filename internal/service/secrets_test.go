package service

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestSecretsAreOpenedInOnePlace keeps design 9.1: every stored secret has one
// function that opens it. A new Open call must be added here on purpose.
func TestSecretsAreOpenedInOnePlace(t *testing.T) {
	want := []string{
		"api/cookies.go readSealed",
		"service/authenticator.go matchCode",
		"service/clusters.go withCluster", // the only one for cluster credentials
		"service/email.go mailServer",
		"service/idps.go idpConfig",
		"service/monitoring.go collector",
		"service/results.go GetResult",
	}
	var got []string
	err := filepath.WalkDir("..", func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Open" {
					if recv, ok := sel.X.(*ast.SelectorExpr); ok && recv.Sel.Name == "box" {
						got = append(got, strings.TrimPrefix(filepath.ToSlash(path), "../")+" "+fn.Name.Name)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Fatalf("stored secrets are opened in %q, want %q", got, want)
	}
}
