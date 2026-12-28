package generation

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func acErrRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func acErrWalkGoFiles(t *testing.T, dir string, visit func(path string, file *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		visit(path, file)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
}

func acErrNodeText(fset *token.FileSet, node ast.Node) string {
	var buffer bytes.Buffer
	if err := format.Node(&buffer, fset, node); err != nil {
		return ""
	}
	return buffer.String()
}

func TestAC_ERR_03_ControllersDoNotLeakRawBindingErrors(t *testing.T) {
	// AC-ERR-03
	root := acErrRepoRoot(t)
	var violations []string
	acErrWalkGoFiles(t, filepath.Join(root, "internal", "api"), func(path string, file *ast.File) {
		fset := token.NewFileSet()
		// Re-parse with the same file set used for position reporting.
		parsed, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "BadRequest" {
				return true
			}
			for _, arg := range call.Args {
				if strings.Contains(acErrNodeText(fset, arg), ".Error()") {
					violations = append(violations, fmt.Sprintf("%s:%d", path, fset.Position(call.Pos()).Line))
				}
			}
			return true
		})
	})
	if len(violations) > 0 {
		t.Fatalf("controllers still pass raw err.Error() to BadRequest: %s", strings.Join(violations, ", "))
	}
}

func TestAC_ERR_04_AuthMiddlewareUsesFixedChineseTokenMessages(t *testing.T) {
	// AC-ERR-04
	path := filepath.Join(acErrRepoRoot(t), "internal", "middleware", "auth.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read auth middleware: %v", err)
	}
	source := string(data)
	for _, want := range []string{"登录已过期，请重新登录", "登录凭证无效，请重新登录"} {
		if !strings.Contains(source, want) {
			t.Fatalf("auth middleware missing fixed message %q", want)
		}
	}
	for _, forbidden := range []string{"CodeTokenExpired, err.Error()", "CodeInvalidToken, err.Error()"} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("auth middleware still leaks raw token error via %s", forbidden)
		}
	}
}

func TestAC_ERR_03_GenerationAndSourceUseChineseAuthAndIDMessages(t *testing.T) {
	// AC-ERR-03
	root := acErrRepoRoot(t)
	forbidden := []string{"user is not authenticated", "invalid notebook_id", "invalid source_id"}
	var violations []string
	for _, dir := range []string{
		filepath.Join(root, "internal", "api", "v1", "generation"),
		filepath.Join(root, "internal", "api", "v1", "source"),
	} {
		acErrWalkGoFiles(t, dir, func(path string, file *ast.File) {
			fset := token.NewFileSet()
			parsed, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			ast.Inspect(parsed, func(node ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					return true
				}
				for _, token := range forbidden {
					if strings.Contains(value, token) {
						violations = append(violations, fmt.Sprintf("%s:%d contains %q", path, fset.Position(literal.Pos()).Line, token))
					}
				}
				return true
			})
		})
	}
	if len(violations) > 0 {
		t.Fatalf("generation/source controllers still expose English messages: %s", strings.Join(violations, "; "))
	}
}
