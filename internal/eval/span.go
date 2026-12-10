package eval

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sync"
)

// StatementEnd gives the last line of the innermost statement or declaration spec that starts on or covers line,
// a statement with a body ends where its body opens, so an if or for line does not swallow the whole block
func StatementEnd(src []byte, line int) int {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		return line // a file that does not parse gets the same line rule
	}
	best, bestStart := line, 0
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		start := fset.Position(n.Pos()).Line
		end := fset.Position(n.End()).Line
		if start > line || end < line {
			return false // does not cover the line, nor do its children
		}
		var body *ast.BlockStmt
		switch s := n.(type) {
		case *ast.IfStmt:
			body = s.Body
		case *ast.ForStmt:
			body = s.Body
		case *ast.RangeStmt:
			body = s.Body
		case *ast.SwitchStmt:
			body = s.Body
		case *ast.TypeSwitchStmt:
			body = s.Body
		case *ast.SelectStmt:
			body = s.Body
		case *ast.FuncDecl:
			body = s.Body
		case *ast.FuncLit:
			if lb := fset.Position(s.Body.Lbrace).Line; line <= lb && best > lb {
				best = lb // a closure on the line, its body is other statements
			}
			return true
		case *ast.CaseClause, *ast.CommClause, *ast.BlockStmt, *ast.LabeledStmt, *ast.DeclStmt:
			return true // containers, the statement is further in
		case ast.Stmt, ast.Spec:
		default:
			return true
		}
		if body != nil {
			end = fset.Position(body.Lbrace).Line // the header only
			if line > end {
				return true // the line is inside the body, look further in
			}
		}
		if start >= bestStart { // inner nodes start at or after outer ones
			best, bestStart = end, start
		}
		return true
	})
	if best < line {
		return line
	}
	return best
}

// Spans reads files under dir once each and answers StatementEnd for them
func Spans(dir string) SpanFunc {
	var mu sync.Mutex
	files := map[string][]byte{}
	return func(file string, line int) int {
		mu.Lock()
		src, ok := files[file]
		if !ok {
			src, _ = os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
			files[file] = src
		}
		mu.Unlock()
		if src == nil {
			return line
		}
		return StatementEnd(src, line)
	}
}
