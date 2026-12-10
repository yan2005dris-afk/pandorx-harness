package gates

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"time"
)

// ASTGateConfig holds the configuration for the AST verification gate.
type ASTGateConfig struct {
	// MaxCyclomaticComplexity is the maximum allowed cyclomatic complexity
	// per function. Zero means no limit.
	MaxCyclomaticComplexity int
	// ForbiddenImports is a list of import paths that are not allowed.
	// Supports prefix matching (e.g., "github.com/gorilla/mux" matches
	// "github.com/gorilla/mux/session").
	ForbiddenImports []string
	// AllowedImports is a whitelist that overrides ForbiddenImports.
	// If an import matches both lists, it is allowed.
	AllowedImports []string
}

// ASTGate verifies Go source files against AST-based policies.
type ASTGate struct {
	config ASTGateConfig
}

// NewASTGate creates a new AST verification gate with the given config.
func NewASTGate(config ASTGateConfig) *ASTGate {
	return &ASTGate{config: config}
}

// FunctionComplexity records the cyclomatic complexity of a single function.
type FunctionComplexity struct {
	Name       string `json:"name"`
	Complexity int    `json:"complexity"`
	Line       int    `json:"line"`
}

// Verify parses the Go files in the target and checks for complexity and
// forbidden import violations.
func (g *ASTGate) Verify(ctx context.Context, target Target) (*VerificationReport, error) {
	start := time.Now()
	report := NewVerificationReport()

	switch target.TargetType {
	case TargetAST:
		// Parse files in the target path
		fset := token.NewFileSet()
		pkgs, err := parser.ParseDir(fset, target.Path, func(info os.FileInfo) bool {
			return strings.HasSuffix(info.Name(), ".go")
		}, parser.AllErrors)
		if err != nil {
			return nil, fmt.Errorf("parse directory %s: %w", target.Path, err)
		}
		for pkgName, pkg := range pkgs {
			select {
			case <-ctx.Done():
				return report, ctx.Err()
			default:
			}
			for fileName, file := range pkg.Files {
				if strings.HasSuffix(fileName, "_test.go") {
					continue
				}
				g.checkFile(ctx, fset, fileName, file, report)
			}
			_ = pkgName
		}
	case TargetFiles:
		// Parse individual files listed in target.Files
		fset := token.NewFileSet()
		for _, filePath := range target.Files {
			select {
			case <-ctx.Done():
				return report, ctx.Err()
			default:
			}
			file, err := parser.ParseFile(fset, filePath, nil, parser.AllErrors)
			if err != nil {
				report.Violations = append(report.Violations, Violation{
					File:     filePath,
					Line:     0,
					Rule:     "parse-error",
					Message:  fmt.Sprintf("failed to parse: %v", err),
					Severity: SeverityError,
				})
				report.Passed = false
				continue
			}
			g.checkFile(ctx, fset, filePath, file, report)
		}
	}

	report.Duration = time.Since(start)
	if report.HasError() {
		report.Passed = false
	}

	return report, nil
}

func (g *ASTGate) checkFile(ctx context.Context, fset *token.FileSet, fileName string, file *ast.File, report *VerificationReport) {
	// Check imports
	g.checkImports(fset, fileName, file, report)

	// Check cyclomatic complexity
	if g.config.MaxCyclomaticComplexity > 0 {
		g.checkComplexity(ctx, fset, fileName, file, report)
	}
}

func (g *ASTGate) checkImports(fset *token.FileSet, fileName string, file *ast.File, report *VerificationReport) {
	if len(g.config.ForbiddenImports) == 0 {
		return
	}

	for _, imp := range file.Imports {
		importPath := strings.Trim(imp.Path.Value, `"`)

		isForbidden := false
		for _, forbidden := range g.config.ForbiddenImports {
			if strings.HasPrefix(importPath, forbidden) {
				isForbidden = true
				break
			}
		}
		if !isForbidden {
			continue
		}

		// Check whitelist
		isAllowed := false
		for _, allowed := range g.config.AllowedImports {
			if strings.HasPrefix(importPath, allowed) || importPath == allowed {
				isAllowed = true
				break
			}
		}
		if isAllowed {
			continue
		}

		pos := fset.Position(imp.Pos())
		report.Violations = append(report.Violations, Violation{
			File:     fileName,
			Line:     pos.Line,
			Rule:     "forbidden-import",
			Message:  fmt.Sprintf("import %q is forbidden", importPath),
			Severity: SeverityError,
		})
		report.EvaluatedRules++
	}
}

func (g *ASTGate) checkComplexity(ctx context.Context, fset *token.FileSet, fileName string, file *ast.File, report *VerificationReport) {
	var funcs []FunctionComplexity

	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			complexity := g.cyclomaticComplexity(fn.Body)
			funcs = append(funcs, FunctionComplexity{
				Name:       fn.Name.Name,
				Complexity: complexity,
				Line:       fset.Position(fn.Pos()).Line,
			})
		}
		return true
	})

	// Sort for deterministic output
	sort.Slice(funcs, func(i, j int) bool {
		if funcs[i].Complexity != funcs[j].Complexity {
			return funcs[i].Complexity > funcs[j].Complexity
		}
		return funcs[i].Name < funcs[j].Name
	})

	for _, fc := range funcs {
		select {
		case <-ctx.Done():
			return
		default:
		}

		report.EvaluatedRules++
		if fc.Complexity > g.config.MaxCyclomaticComplexity {
			severity := SeverityError
			if fc.Complexity <= g.config.MaxCyclomaticComplexity*2 {
				severity = SeverityWarning
			}
			report.Violations = append(report.Violations, Violation{
				File:     fileName,
				Line:     fc.Line,
				Rule:     "cyclomatic-complexity",
				Message:  fmt.Sprintf("function %q has cyclomatic complexity %d (max %d)", fc.Name, fc.Complexity, g.config.MaxCyclomaticComplexity),
				Severity: severity,
			})
		}
	}
}

// cyclomaticComplexity calculates the cyclomatic complexity of a function body.
// It counts: 1 (base) + if + for + case + select + && + || branches.
func (g *ASTGate) cyclomaticComplexity(body *ast.BlockStmt) int {
	complexity := 1

	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.IfStmt:
			complexity++
		case *ast.ForStmt:
			complexity++
		case *ast.CaseClause:
			complexity++
		case *ast.CommClause:
			// select case
			complexity++
		case *ast.BinaryExpr:
			switch stmt.Op.String() {
			case "&&", "||":
				complexity++
			}
		}
		return true
	})

	return complexity
}
