package codeindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// MaxSourceFileSize prevents unbounded memory use when parsing workspace Go files.
	MaxSourceFileSize = 2 * 1024 * 1024
	// DefaultSymbolMapMaxBytes caps the Markdown symbol summary injected into prompts.
	DefaultSymbolMapMaxBytes = 4096
)

// SymbolEntry describes one indexed Go declaration and its source span.
type SymbolEntry struct {
	FilePath   string    `json:"file_path"`
	SymbolName string    `json:"symbol_name"`
	Kind       string    `json:"kind"` // "func" | "method" | "struct" | "interface" | "type" | "const"
	Receiver   string    `json:"receiver,omitempty"`
	Signature  string    `json:"signature"`
	StartLine  int       `json:"start_line"`
	EndLine    int       `json:"end_line"`
	FileSHA256 string    `json:"file_sha256"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Repository persists incremental workspace symbol metadata.
type SymbolsRepository interface {
	GetFileHash(ctx context.Context, filePath string) (string, bool, error)
	ReplaceFileSymbols(ctx context.Context, filePath, fileHash string, entries []SymbolEntry) error
	DeleteFileSymbols(ctx context.Context, filePath string) error
	ListSymbolsByFiles(ctx context.Context, filePaths []string) ([]SymbolEntry, error)
	// LookupSymbols returns symbols whose name contains the query string,
	// optionally filtered by kind. An empty kind matches all.
	LookupSymbols(ctx context.Context, symbol, kind string) ([]SymbolEntry, error)
}

// IndexResult summarizes one incremental indexing pass.
type IndexResult struct {
	Indexed int
	Skipped int
	Removed int
	Errors  []string
}

// Service incrementally indexes Go AST symbols and formats compact symbol maps.
type SymbolsService struct {
	repo SymbolsRepository
}

// NewService constructs a symbol indexing Service backed by repo.
func NewSymbolsService(repo SymbolsRepository) *SymbolsService {
	return &SymbolsService{repo: repo}
}

// IndexFiles incrementally indexes relPaths under workspaceRoot, skipping files
// whose SHA-256 matches the stored hash and removing deleted files from the index.
func (s *SymbolsService) IndexFiles(ctx context.Context, workspaceRoot string, relPaths []string) (IndexResult, error) {
	var res IndexResult
	if s == nil || s.repo == nil {
		return res, fmt.Errorf("symbols: repository is required")
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return res, fmt.Errorf("symbols: workspace root is required")
	}
	absRoot, err := filepath.EvalSymlinks(workspaceRoot)
	if err != nil {
		return res, fmt.Errorf("symbols: resolve workspace root: %w", err)
	}

	for _, rawPath := range relPaths {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		clean, err := normalizeRelPath(rawPath)
		if err != nil {
			return res, err
		}
		fullPath := filepath.Join(absRoot, filepath.FromSlash(clean))

		info, err := os.Lstat(fullPath)
		if os.IsNotExist(err) {
			if delErr := s.repo.DeleteFileSymbols(ctx, clean); delErr != nil {
				return res, fmt.Errorf("symbols: delete %q: %w", clean, delErr)
			}
			res.Removed++
			continue
		} else if err != nil {
			res.Skipped++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: stat: %v", clean, err))
			continue
		}
		if info.IsDir() {
			continue
		}

		realPath, err := filepath.EvalSymlinks(fullPath)
		if err != nil {
			return res, fmt.Errorf("symbols: resolve symlink %q: %w", clean, err)
		}
		relCheck, err := filepath.Rel(absRoot, realPath)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			return res, fmt.Errorf("symbols: path %q escapes workspace root", rawPath)
		}

		if info.Size() > MaxSourceFileSize {
			res.Skipped++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: exceeds max file size (%d bytes)", clean, MaxSourceFileSize))
			continue
		}

		data, err := os.ReadFile(realPath)
		if err != nil {
			res.Skipped++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: read: %v", clean, err))
			continue
		}

		sum := sha256.Sum256(data)
		fileHash := hex.EncodeToString(sum[:])

		if prevHash, found, err := s.repo.GetFileHash(ctx, clean); err != nil {
			return res, fmt.Errorf("symbols: get file hash %q: %w", clean, err)
		} else if found && prevHash == fileHash {
			res.Skipped++
			continue
		}

		entries, _, parseErr := ExtractGoSymbols(clean, data)
		if parseErr != nil {
			res.Skipped++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: parse: %v", clean, parseErr))
			continue
		}

		if err := s.repo.ReplaceFileSymbols(ctx, clean, fileHash, entries); err != nil {
			return res, fmt.Errorf("symbols: store %q: %w", clean, err)
		}
		res.Indexed++
	}

	return res, nil
}

// FormatSymbolMap incrementally indexes the Go files in relPaths and returns a
// deterministic Markdown summary capped at maxBytes.
func (s *SymbolsService) FormatSymbolMap(ctx context.Context, workspaceRoot string, relPaths []string, maxBytes int) (string, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultSymbolMapMaxBytes
	}

	var goFiles []string
	seen := make(map[string]bool)
	for _, raw := range relPaths {
		clean, err := normalizeRelPath(raw)
		if err != nil {
			return "", err
		}
		if !strings.HasSuffix(clean, ".go") || seen[clean] {
			continue
		}
		seen[clean] = true
		goFiles = append(goFiles, clean)
	}
	sort.Strings(goFiles)
	if len(goFiles) == 0 {
		return "", nil
	}

	if _, err := s.IndexFiles(ctx, workspaceRoot, goFiles); err != nil {
		return "", err
	}
	entries, err := s.repo.ListSymbolsByFiles(ctx, goFiles)
	if err != nil {
		return "", fmt.Errorf("symbols: list symbols: %w", err)
	}
	if len(entries) == 0 {
		return "", nil
	}

	var b strings.Builder
	for _, e := range entries {
		line := fmt.Sprintf("- `%s:%d-%d` `%s`\n", e.FilePath, e.StartLine, e.EndLine, e.Signature)
		if b.Len()+len(line) > maxBytes {
			break
		}
		b.WriteString(line)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// ExtractGoSymbols parses Go source bytes and extracts function, method, struct,
// interface, type, and exported constant declarations along with line ranges.
func ExtractGoSymbols(relPath string, src []byte) ([]SymbolEntry, string, error) {
	sum := sha256.Sum256(src)
	fileHash := hex.EncodeToString(sum[:])

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return nil, fileHash, err
	}

	now := time.Now().UTC()
	var entries []SymbolEntry

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			fnCopy := *d
			fnCopy.Body = nil
			fnCopy.Doc = nil
			sig, err := formatASTNode(fset, &fnCopy)
			if err != nil {
				continue
			}
			kind := "func"
			receiver := ""
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = "method"
				if recv, rerr := formatASTNode(fset, d.Recv.List[0].Type); rerr == nil {
					receiver = recv
				}
			}
			entries = append(entries, SymbolEntry{
				FilePath:   relPath,
				SymbolName: d.Name.Name,
				Kind:       kind,
				Receiver:   receiver,
				Signature:  sig,
				StartLine:  fset.Position(d.Pos()).Line,
				EndLine:    fset.Position(d.End()).Line,
				FileSHA256: fileHash,
				UpdatedAt:  now,
			})
		case *ast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					kind := "type"
					sig := ""
					switch ts.Type.(type) {
					case *ast.StructType:
						kind = "struct"
						sig = "type " + ts.Name.Name + " struct"
					case *ast.InterfaceType:
						kind = "interface"
						sig = "type " + ts.Name.Name + " interface"
					default:
						if formatted, ferr := formatASTNode(fset, ts); ferr == nil {
							sig = "type " + formatted
						} else {
							sig = "type " + ts.Name.Name
						}
					}
					entries = append(entries, SymbolEntry{
						FilePath:   relPath,
						SymbolName: ts.Name.Name,
						Kind:       kind,
						Signature:  sig,
						StartLine:  fset.Position(ts.Pos()).Line,
						EndLine:    fset.Position(ts.End()).Line,
						FileSHA256: fileHash,
						UpdatedAt:  now,
					})
				}
			case token.CONST:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, ident := range vs.Names {
						if !ident.IsExported() {
							continue
						}
						entries = append(entries, SymbolEntry{
							FilePath:   relPath,
							SymbolName: ident.Name,
							Kind:       "const",
							Signature:  "const " + ident.Name,
							StartLine:  fset.Position(ident.Pos()).Line,
							EndLine:    fset.Position(vs.End()).Line,
							FileSHA256: fileHash,
							UpdatedAt:  now,
						})
					}
				}
			}
		}
	}

	return entries, fileHash, nil
}

func formatASTNode(fset *token.FileSet, node any) (string, error) {
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, node); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(buf.String()), " "), nil
}

func normalizeRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("symbols: path is empty")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", fmt.Errorf("symbols: absolute path %q is not allowed", raw)
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	if slash == "." || slash == ".." || strings.HasPrefix(slash, "../") {
		return "", fmt.Errorf("symbols: path %q escapes workspace root", raw)
	}
	return slash, nil
}
