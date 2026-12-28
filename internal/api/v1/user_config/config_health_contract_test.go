package user_config

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func acErrParseUserConfigController(t *testing.T) (*token.FileSet, *ast.File) {
	t.Helper()
	path := filepath.Join("controller.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse controller.go: %v", err)
	}
	return fset, file
}

func acErrFindFunc(file *ast.File, name string) *ast.FuncDecl {
	for _, declaration := range file.Decls {
		if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func acErrFormatNode(fset *token.FileSet, node ast.Node) string {
	var buffer bytes.Buffer
	if err := format.Node(&buffer, fset, node); err != nil {
		return ""
	}
	return buffer.String()
}

func TestAC_ERR_06_TestConfigFailureUsesConfigTestFailedAndResultMessage(t *testing.T) {
	// AC-ERR-06
	fset, file := acErrParseUserConfigController(t)
	fn := acErrFindFunc(file, "TestConfig")
	if fn == nil {
		t.Fatal("TestConfig function not found")
	}
	foundFailure := false
	foundSuccess := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		text := acErrFormatNode(fset, call)
		switch selector.Sel.Name {
		case "ErrorWithData":
			if strings.Contains(text, "CodeConfigTestFailed") && strings.Contains(text, "result.Message") && strings.Contains(text, "result") {
				foundFailure = true
			}
		case "SuccessWithMessage":
			if strings.Contains(text, "result.Message") {
				foundSuccess = true
			}
		}
		return true
	})
	if !foundFailure {
		t.Fatal("TestConfig failure branch must use CodeConfigTestFailed and result.Message")
	}
	if !foundSuccess {
		t.Fatal("TestConfig success branch must use result.Message")
	}
}

func TestAC_ERR_06_ValidateBeforeSaveUsesChinesePrefixAndResultMessage(t *testing.T) {
	// AC-ERR-06
	fset, file := acErrParseUserConfigController(t)
	fn := acErrFindFunc(file, "validateBeforeSave")
	if fn == nil {
		t.Fatal("validateBeforeSave function not found")
	}
	foundChinesePrefix := false
	foundResultMessage := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.BasicLit:
			if value.Kind == token.STRING {
				text, err := strconv.Unquote(value.Value)
				if err == nil && strings.Contains(text, "配置验证失败：") {
					foundChinesePrefix = true
				}
			}
		case *ast.CallExpr:
			text := acErrFormatNode(fset, value)
			if strings.Contains(text, "CodeConfigTestFailed") && strings.Contains(text, "result.Message") {
				foundResultMessage = true
			}
		}
		return true
	})
	if !foundChinesePrefix {
		t.Fatal("validateBeforeSave must use Chinese colon prefix 配置验证失败：")
	}
	if !foundResultMessage {
		t.Fatal("validateBeforeSave must return CodeConfigTestFailed with result.Message")
	}
}
