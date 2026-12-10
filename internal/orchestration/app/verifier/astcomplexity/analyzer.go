package astcomplexity

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
)

// FuncMetrics holds calculated complexity and size metrics for a function or method.
type FuncMetrics struct {
	Name       string `json:"name"`
	Filename   string `json:"filename"`
	Line       int    `json:"line"`
	EndLine    int    `json:"end_line"`
	Cyclomatic int    `json:"cyclomatic"`
	Cognitive  int    `json:"cognitive"`
	LOC        int    `json:"loc"`
	MaxNesting int    `json:"max_nesting"`
}

// AnalyzeFile reads a Go source file from disk and analyzes all functions and methods.
func AnalyzeFile(filename string) ([]FuncMetrics, error) {
	src, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filename, err)
	}
	return AnalyzeSource(filename, src)
}

// AnalyzeSource parses Go source bytes and computes metrics for each function declaration.
func AnalyzeSource(filename string, src []byte) ([]FuncMetrics, error) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse file %s: %w", filename, err)
	}

	var results []FuncMetrics
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		results = append(results, analyzeFuncDecl(fset, fn, filename, src))
	}
	return results, nil
}

func analyzeFuncDecl(fset *token.FileSet, fn *ast.FuncDecl, filename string, src []byte) FuncMetrics {
	name := funcName(fn)
	startPos := fset.Position(fn.Pos())
	endPos := fset.Position(fn.End())

	cyclomatic := computeCyclomatic(fn.Body)
	cognitive, maxNesting := computeCognitiveAndNesting(fn.Body)
	loc := computeLOC(src, startPos.Line, endPos.Line)

	return FuncMetrics{
		Name:       name,
		Filename:   filename,
		Line:       startPos.Line,
		EndLine:    endPos.Line,
		Cyclomatic: cyclomatic,
		Cognitive:  cognitive,
		LOC:        loc,
		MaxNesting: maxNesting,
	}
}

func funcName(fn *ast.FuncDecl) string {
	name := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		recvType := typeName(fn.Recv.List[0].Type)
		if recvType != "" {
			return fmt.Sprintf("(%s).%s", recvType, name)
		}
	}
	return name
}

func typeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + typeName(t.X)
	case *ast.IndexExpr:
		return fmt.Sprintf("%s[%s]", typeName(t.X), typeName(t.Index))
	default:
		return ""
	}
}

// computeCyclomatic calculates McCabe cyclomatic complexity:
// 1 + count of decision points (if, for, range, case, comm, &&, ||).
func computeCyclomatic(body *ast.BlockStmt) int {
	complexity := 1
	ast.Inspect(body, func(n ast.Node) bool {
		complexity += nodeBranchCount(n)
		return true
	})
	return complexity
}

func nodeBranchCount(n ast.Node) int {
	switch node := n.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
		return 1
	case *ast.CaseClause:
		return len(node.List)
	case *ast.CommClause:
		if node.Comm != nil {
			return 1
		}
	case *ast.BinaryExpr:
		if node.Op == token.LAND || node.Op == token.LOR {
			return 1
		}
	}
	return 0
}

type cognitiveTracker struct {
	cognitive  int
	maxNesting int
}

func (ct *cognitiveTracker) walk(node ast.Node, nesting int) {
	if node == nil {
		return
	}
	if nesting > ct.maxNesting {
		ct.maxNesting = nesting
	}

	if handled := ct.handleControlStructure(node, nesting); handled {
		return
	}

	ast.Inspect(node, func(child ast.Node) bool {
		if child == nil || child == node {
			return true
		}
		if isControlStructure(child) {
			ct.walk(child, nesting)
			return false
		}
		return true
	})
}

func isControlStructure(n ast.Node) bool {
	switch n.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt,
		*ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit, *ast.BinaryExpr:
		return true
	}
	return false
}

func (ct *cognitiveTracker) handleControlStructure(node ast.Node, nesting int) bool {
	switch n := node.(type) {
	case *ast.IfStmt:
		ct.handleIf(n, nesting)
		return true
	case *ast.ForStmt:
		ct.cognitive += 1 + nesting
		ct.walk(n.Init, nesting)
		ct.walk(n.Cond, nesting)
		ct.walk(n.Post, nesting)
		ct.walk(n.Body, nesting+1)
		return true
	case *ast.RangeStmt:
		ct.cognitive += 1 + nesting
		ct.walk(n.X, nesting)
		ct.walk(n.Body, nesting+1)
		return true
	case *ast.SwitchStmt:
		ct.cognitive += 1 + nesting
		ct.walk(n.Init, nesting)
		ct.walk(n.Tag, nesting)
		ct.walk(n.Body, nesting+1)
		return true
	case *ast.TypeSwitchStmt:
		ct.cognitive += 1 + nesting
		ct.walk(n.Init, nesting)
		ct.walk(n.Assign, nesting)
		ct.walk(n.Body, nesting+1)
		return true
	case *ast.SelectStmt:
		ct.cognitive += 1 + nesting
		ct.walk(n.Body, nesting+1)
		return true
	case *ast.FuncLit:
		ct.walk(n.Type, nesting)
		if n.Body != nil {
			ct.walk(n.Body, nesting+1)
		}
		return true
	case *ast.BinaryExpr:
		if n.Op == token.LAND || n.Op == token.LOR {
			ct.cognitive++
		}
		ct.walk(n.X, nesting)
		ct.walk(n.Y, nesting)
		return true
	case *ast.BlockStmt:
		for _, stmt := range n.List {
			ct.walk(stmt, nesting)
		}
		return true
	}
	return false
}

func (ct *cognitiveTracker) handleIf(n *ast.IfStmt, nesting int) {
	ct.cognitive += 1 + nesting
	ct.walk(n.Init, nesting)
	ct.walk(n.Cond, nesting)
	ct.walk(n.Body, nesting+1)
	if n.Else != nil {
		ct.handleElse(n.Else, nesting)
	}
}

func (ct *cognitiveTracker) handleElse(elseStmt ast.Stmt, nesting int) {
	switch elseNode := elseStmt.(type) {
	case *ast.IfStmt:
		ct.cognitive++
		ct.walk(elseNode.Init, nesting)
		ct.walk(elseNode.Cond, nesting)
		ct.walk(elseNode.Body, nesting+1)
		if elseNode.Else != nil {
			ct.handleElse(elseNode.Else, nesting)
		}
	case *ast.BlockStmt:
		ct.cognitive++
		ct.walk(elseNode, nesting+1)
	default:
		ct.walk(elseNode, nesting+1)
	}
}

// computeCognitiveAndNesting calculates Cognitive Complexity and max block nesting depth.
func computeCognitiveAndNesting(body *ast.BlockStmt) (int, int) {
	ct := &cognitiveTracker{}
	ct.walk(body, 0)
	return ct.cognitive, ct.maxNesting
}

// computeLOC counts non-blank, non-comment lines of code within [startLine, endLine].
func computeLOC(src []byte, startLine, endLine int) int {
	lines := bytes.Split(src, []byte("\n"))
	count := 0
	inComment := false

	for idx := startLine - 1; idx < endLine && idx < len(lines); idx++ {
		line := strings.TrimSpace(string(lines[idx]))
		line, inComment = stripComments(line, inComment)
		if line != "" {
			count++
		}
	}
	return count
}

func stripComments(line string, inComment bool) (string, bool) {
	if line == "" {
		return "", inComment
	}
	if inComment {
		idx := strings.Index(line, "*/")
		if idx == -1 {
			return "", true
		}
		return stripComments(strings.TrimSpace(line[idx+2:]), false)
	}
	if strings.HasPrefix(line, "/*") {
		idx := strings.Index(line, "*/")
		if idx == -1 {
			return "", true
		}
		return stripComments(strings.TrimSpace(line[idx+2:]), false)
	}
	if strings.HasPrefix(line, "//") {
		return "", false
	}
	return line, false
}
