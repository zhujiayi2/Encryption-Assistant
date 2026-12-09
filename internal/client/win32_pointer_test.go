package client

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// Windows may read or write memory passed as uintptr after Go would
// otherwise move or free it. Go only prevents that when the conversion
// uintptr(unsafe.Pointer(p)) is written directly in the argument list of a
// call that is declared to expect it (syscall's Proc.Call, or com, which is
// marked //go:uintptrescapes). v0.3.0 routed conversions through a helper
// and Windows read a corrupted window class ("The parameter is incorrect").
func TestWin32PointersConvertedInCallArguments(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "window_windows.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		defer func() { stack = append(stack, n) }()
		if !isPointerToUintptr(n) {
			return true
		}
		if call, ok := stack[len(stack)-1].(*ast.CallExpr); ok && expectsPointers(call, n) {
			return true
		}
		t.Errorf("%s: pointer converted to uintptr outside a Windows call's argument list", fset.Position(n.Pos()))
		return true
	})
}

func isPointerToUintptr(n ast.Node) bool {
	outer, ok := n.(*ast.CallExpr)
	if !ok || len(outer.Args) != 1 {
		return false
	}
	if id, ok := outer.Fun.(*ast.Ident); !ok || id.Name != "uintptr" {
		return false
	}
	inner, ok := outer.Args[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := inner.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Pointer"
}

func expectsPointers(call *ast.CallExpr, arg ast.Node) bool {
	isArg := false
	for _, a := range call.Args {
		isArg = isArg || a == arg
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return isArg && fun.Sel.Name == "Call"
	case *ast.Ident:
		return isArg && fun.Name == "com"
	}
	return false
}
