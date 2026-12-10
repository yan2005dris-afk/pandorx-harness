// Package lsp provides an LSP-based code navigation adapter.
//
// It communicates with an external language server via JSON-RPC over stdio,
// implementing the protocol manually without external LSP libraries.
package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/navigation"
)

// NavigationLSP communicates with an external LSP server via JSON-RPC over stdio.
type NavigationLSP struct {
	// WorkspaceRoot is the absolute workspace directory.
	WorkspaceRoot string
	// Settings reads workspace opt-ins before starting a language server.
	Settings func() (map[string]bool, error)
	// IdleAfter controls reuse. A zero duration uses one process per query.
	IdleAfter time.Duration
	pool      sessionPool
	// ServerCommand is the executable to launch (e.g., "gopls").
	ServerCommand string
	// ServerArgs are additional arguments (e.g., ["-rpc.v2"]).
	ServerArgs []string
	// ReadDir reads directory entries for workspace confinement checks.
	ReadDir func(string) ([]os.DirEntry, error)
	// EvalSymlinks resolves symlinks for path validation.
	EvalSymlinks func(string) (string, error)
	// LookPath resolves executables. Defaults to exec.LookPath.
	LookPath func(string) (string, error)
}

var _ navigation.Navigator = (*NavigationLSP)(nil)

// jsonrpcMessage is the wire format for JSON-RPC 2.0.
type jsonrpcMessage struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int   `json:"id,omitempty"`
	Method  string `json:"method,omitempty"`
	Params  any    `json:"params,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// writeJSONRPC writes a JSON-RPC message with Content-Length header to the writer.
func writeJSONRPC(w io.Writer, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal jsonrpc: %w", err)
	}
	// LSP protocol: Content-Length header followed by CRLF CRLF then JSON body
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))
	if _, err := io.WriteString(w, header); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write body: %w", err)
	}
	return nil
}

// readJSONRPC reads a JSON-RPC message with Content-Length header from the reader.
func readJSONRPC(br *bufio.Reader) (map[string]any, error) {
	// Read headers until empty line
	var contentLength int
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("read header: %w", err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(line, "Content-Length: ") {
			_, err := fmt.Sscanf(line, "Content-Length: %d", &contentLength)
			if err != nil {
				return nil, fmt.Errorf("parse Content-Length: %w", err)
			}
		}
	}
	if contentLength <= 0 || contentLength > 16<<20 {
		return nil, fmt.Errorf("invalid Content-Length: %d", contentLength)
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	var msg map[string]any
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, fmt.Errorf("unmarshal jsonrpc: %w", err)
	}
	return msg, nil
}

// readResponse consumes notifications and handles server requests until the requested reply arrives.
func readResponse(reader *bufio.Reader, writer io.Writer, id int) (map[string]any, error) {
	for {
		msg, err := readJSONRPC(reader)
		if err != nil {
			return nil, err
		}
		if method, isRequest := msg["method"].(string); isRequest {
			if msg["id"] == nil {
				continue
			}
			reply := map[string]any{"jsonrpc": "2.0", "id": msg["id"]}
			switch method {
			case "workspace/configuration":
				params, _ := msg["params"].(map[string]any)
				items, _ := params["items"].([]any)
				reply["result"] = make([]any, len(items))
			case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create":
				reply["result"] = nil
			default:
				reply["error"] = map[string]any{"code": -32601, "message": "Method not supported"}
			}
			if err := writeJSONRPC(writer, reply); err != nil {
				return nil, err
			}
			continue
		}
		if msg["id"] == float64(id) {
			return msg, nil
		}
	}
}

// utf8ColumnToUTF16 converts a Unicode code point column (1-based) to UTF-16 column (1-based).
func utf8ColumnToUTF16(line []byte, col int) int {
	runes := []rune(string(line))
	if col < 1 || col > len(runes) {
		return col
	}
	// Take the first col-1 runes (0-based index)
	codepoints := runes[:col-1]
	utf16Runes := utf16.Encode(codepoints)
	return len(utf16Runes) + 1 // 1-based
}

// utf16ColumnToUTF8 converts a UTF-16 column (0-based) to Unicode code point column (1-based).
func utf16ColumnToUTF8(line []byte, utf16Col int) int {
	runes := []rune(string(line))
	// Walk runes and count UTF-16 code units
	utf16Count := 0
	for i, r := range runes {
		if utf16Count == utf16Col {
			return i + 1 // 1-based
		}
		if r > 0xFFFF {
			utf16Count += 2 // surrogate pair
		} else {
			utf16Count++
		}
	}
	// If we went past the end, return the length + 1
	return len(runes) + 1
}

// lspPosition is a position in a text document.
type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// lspTextDocumentIdentifier identifies a text document.
type lspTextDocumentIdentifier struct {
	URI string `json:"uri"`
}

// lspTextDocumentPositionParams combines a document identifier with a position.
type lspTextDocumentPositionParams struct {
	TextDocument lspTextDocumentIdentifier `json:"textDocument"`
	Position     lspPosition               `json:"position"`
}

// lspTextDocumentItem is a full document sent to the server.
type lspTextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

// lspLocation is a location in a text document.
type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

// lspRange is a range in a text document.
type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

// lspLocationLink is an alternative to lspLocation with more metadata.
type lspLocationLink struct {
	TargetURI            string   `json:"targetUri"`
	TargetRange          lspRange `json:"targetRange"`
	TargetSelectionRange lspRange `json:"targetSelectionRange"`
}

// lspInitializeParams carries initialization options.
type lspInitializeParams struct {
	ProcessID    *int   `json:"processId"`
	RootURI      string `json:"rootUri"`
	Capabilities struct {
		TextDocument struct {
			PublishDiagnostics struct {
				DynamicRegistration bool `json:"dynamicRegistration"`
				RelatedInformation  bool `json:"relatedInformation"`
			} `json:"publishDiagnostics"`
		} `json:"textDocument"`
	} `json:"capabilities"`
	WorkspaceFolders      []lspWorkspaceFolder `json:"workspaceFolders"`
	InitializationOptions any                  `json:"initializationOptions,omitempty"`
}

type lspWorkspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// lspInitializeResult is the server's initialization response.
type lspInitializeResult struct {
	Capabilities struct {
		DefinitionProvider     any `json:"definitionProvider"`
		ReferencesProvider     any `json:"referencesProvider"`
		ImplementationProvider any `json:"implementationProvider"`
	} `json:"capabilities"`
}

// fileToLanguageID maps file extensions to LSP language identifiers.
func fileToLanguageID(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".go":
		return "go"
	case ".js", ".jsx":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".php":
		return "php"
	case ".java":
		return "java"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cpp", ".hpp", ".cc", ".hh":
		return "cpp"
	default:
		return "plaintext"
	}
}

// pathInsideWorkspace checks if an absolute path is within the workspace.
func (a *NavigationLSP) pathInsideWorkspace(absPath string) bool {
	resolve := a.EvalSymlinks
	if resolve == nil {
		resolve = filepath.EvalSymlinks
	}
	resolved, err := resolve(absPath)
	if err != nil {
		return false
	}
	return strings.HasPrefix(resolved, a.WorkspaceRoot+string(filepath.Separator)) || resolved == a.WorkspaceRoot
}

// toFileURI converts an absolute path to a file:// URI.
func toFileURI(path string) string {
	return "file://" + filepath.ToSlash(path)
}

// fromFileURI converts a file:// URI back to an absolute path.
func fromFileURI(uri string) string {
	if !strings.HasPrefix(uri, "file://") {
		return uri
	}
	return filepath.FromSlash(strings.TrimPrefix(uri, "file://"))
}

// deduplicateLocations removes duplicate locations based on file path and range.
func deduplicateLocations(locs []navigation.NavigateLocation) []navigation.NavigateLocation {
	seen := make(map[string]bool)
	var deduped []navigation.NavigateLocation
	for _, loc := range locs {
		key := loc.FilePath + ":" + fmt.Sprintf("%d-%d-%d-%d", loc.StartLine, loc.EndLine, loc.StartColumn, loc.EndColumn)
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, loc)
	}
	return deduped
}

// sortLocations sorts locations by file path, then start line, then start column.
func sortLocations(locs []navigation.NavigateLocation) []navigation.NavigateLocation {
	sort.Slice(locs, func(i, j int) bool {
		if locs[i].FilePath != locs[j].FilePath {
			return locs[i].FilePath < locs[j].FilePath
		}
		if locs[i].StartLine != locs[j].StartLine {
			return locs[i].StartLine < locs[j].StartLine
		}
		return locs[i].StartColumn < locs[j].StartColumn
	})
	return locs
}

// Navigate resolves definition, references or implementations at a position.
func (a *NavigationLSP) Navigate(ctx context.Context, req navigation.NavigateRequest) navigation.NavigateResult {
	language := fileToLanguageID(req.FilePath)
	if a.Settings != nil {
		enabled, err := a.Settings()
		if err != nil {
			return navigation.NavigateResult{Status: navigation.NavigateIncomplete, Error: fmt.Sprintf("read navigation settings: %v", err)}
		}
		if !enabled[language] {
			return navigation.NavigateResult{Status: navigation.NavigateDisabled}
		}
	}
	// Use local copies to avoid data races on struct fields.
	lookPath := a.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	// Determine server command if not explicitly set
	serverCmd := a.ServerCommand
	if serverCmd == "" {
		serverCmd = detectServer(req.FilePath)
	}

	// Check if the server executable exists
	if serverCmd != "" {
		if _, err := lookPath(serverCmd); err != nil {
			return navigation.NavigateResult{
				Status: navigation.NavigateServerMissing,
				Error:  fmt.Sprintf("language server %q not found in PATH", serverCmd),
			}
		}
	} else {
		return navigation.NavigateResult{
			Status: navigation.NavigateServerMissing,
			Error:  "no language server configured for this file type",
		}
	}

	// Resolve the absolute file path
	absFile := filepath.Join(a.WorkspaceRoot, filepath.FromSlash(req.FilePath))
	absFile, err := filepath.Abs(absFile)
	if err != nil {
		return navigation.NavigateResult{
			Status: navigation.NavigateUnsupported,
			Error:  fmt.Sprintf("resolve file path: %v", err),
		}
	}

	// Open through the workspace root before passing the document to the server.
	workspace, err := os.OpenRoot(a.WorkspaceRoot)
	if err != nil {
		return navigation.NavigateResult{Status: navigation.NavigateUnsupported, Error: fmt.Sprintf("open workspace: %v", err)}
	}
	defer workspace.Close()
	src, err := workspace.ReadFile(filepath.FromSlash(req.FilePath))
	if err != nil {
		return navigation.NavigateResult{
			Status: navigation.NavigateUnsupported,
			Error:  fmt.Sprintf("read file: %v", err),
		}
	}

	// Bound startup, queueing and the semantic request.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	key := sessionKey{executable: serverCmd, language: language}
	var slot *sessionSlot
	if a.IdleAfter > 0 {
		slot, err = a.pool.acquire(ctx, key)
		if err != nil {
			return navigation.NavigateResult{Status: navigation.NavigateIncomplete, Error: err.Error()}
		}
		defer slot.release()
		if a.Settings != nil {
			enabled, err := a.Settings()
			if err != nil {
				return navigation.NavigateResult{Status: navigation.NavigateIncomplete, Error: fmt.Sprintf("read navigation settings: %v", err)}
			}
			if !enabled[language] {
				slot.discard(true)
				return navigation.NavigateResult{Status: navigation.NavigateDisabled}
			}
		}
	}
	response, err := a.query(ctx, slot, key, absFile, src, req)
	if err != nil {
		return navigation.NavigateResult{Status: navigation.NavigateIncomplete, Error: err.Error()}
	}
	if rpcError, ok := response["error"].(map[string]any); ok {
		return navigation.NavigateResult{Status: navigation.NavigateIncomplete, Error: fmt.Sprint(rpcError["message"])}
	}
	locs := parseLSPResult(response["result"], a.WorkspaceRoot, nil)
	var truncated bool

	// Filter to workspace
	filtered := make([]navigation.NavigateLocation, 0, len(locs))
	outsideWorkspace := false
	sourceByFile := map[string][]byte{req.FilePath: src}
	for _, loc := range locs {
		absLoc := filepath.Join(a.WorkspaceRoot, filepath.FromSlash(loc.FilePath))
		if !filepath.IsLocal(filepath.FromSlash(loc.FilePath)) || !a.pathInsideWorkspace(absLoc) {
			outsideWorkspace = true
			continue
		}
		content, loaded := sourceByFile[loc.FilePath]
		if !loaded {
			content, err = workspace.ReadFile(filepath.FromSlash(loc.FilePath))
			if err != nil {
				outsideWorkspace = true
				continue
			}
			sourceByFile[loc.FilePath] = content
		}
		lines := bytes.Split(content, []byte{'\n'})
		if loc.StartLine <= len(lines) {
			line := lines[loc.StartLine-1]
			loc.StartColumn = utf16ColumnToUTF8(line, loc.StartColumn-1)
			loc.Snippet = strings.TrimSpace(string(line))
		}
		if loc.EndLine <= len(lines) {
			loc.EndColumn = utf16ColumnToUTF8(lines[loc.EndLine-1], loc.EndColumn-1)
		}
		filtered = append(filtered, loc)
	}

	// Deduplicate and sort
	filtered = deduplicateLocations(filtered)
	filtered = sortLocations(filtered)

	// Apply MaxResults limit
	if len(filtered) > req.MaxResults {
		filtered = filtered[:req.MaxResults]
		truncated = true
	}

	// Calculate byte size
	resultBytes := 0
	if len(filtered) > 0 {
		jsonData, _ := json.Marshal(filtered)
		resultBytes = len(jsonData)
	}

	// Apply MaxBytes limit (re-truncate if needed)
	if resultBytes > req.MaxBytes && len(filtered) > 1 {
		// Binary search for the right cutoff
		low, high := 1, len(filtered)
		for low < high {
			mid := (low + high) / 2
			jsonData, _ := json.Marshal(filtered[:mid])
			if len(jsonData) <= req.MaxBytes {
				low = mid + 1
			} else {
				high = mid
			}
		}
		filtered = filtered[:low-1]
		truncated = true
		jsonData, _ := json.Marshal(filtered)
		resultBytes = len(jsonData)
	}

	status := navigation.NavigateOK
	if outsideWorkspace {
		status = navigation.NavigateIncomplete
	}
	return navigation.NavigateResult{
		Status:      status,
		Locations:   filtered,
		Truncated:   truncated,
		ResultBytes: resultBytes,
	}
}

func (a *NavigationLSP) query(ctx context.Context, slot *sessionSlot, key sessionKey, absFile string, src []byte, req navigation.NavigateRequest) (_ map[string]any, err error) {
	var server *serverSession
	if slot != nil {
		server = slot.server
	}
	fresh := server == nil
	isTypeScript := filepath.Base(key.executable) == "typescript-language-server"
	if fresh {
		args := a.ServerArgs
		if len(args) == 0 && isTypeScript {
			args = []string{"--stdio"}
		}
		server, err = startServer(a.WorkspaceRoot, key.executable, args)
		if err != nil {
			return nil, fmt.Errorf("start language server: %w", err)
		}
		if slot != nil {
			slot.server = server
		}
	}
	interrupt := context.AfterFunc(ctx, server.cancel)
	defer func() {
		interrupted := !interrupt()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if slot == nil {
			server.close(err == nil && !interrupted)
		} else if err != nil || interrupted {
			slot.discard(false)
		} else {
			slot.lastUsed = time.Now()
			a.scheduleCleanup(slot, key)
		}
	}()
	if fresh {
		if err := a.initialize(server, isTypeScript); err != nil {
			return nil, err
		}
	}

	document := lspTextDocumentIdentifier{URI: toFileURI(absFile)}
	if err := server.openDocument(document, key.language, src); err != nil {
		return nil, fmt.Errorf("open document: %w", err)
	}
	lines := bytes.Split(src, []byte{'\n'})
	var line []byte
	if req.Line > 0 && req.Line <= len(lines) {
		line = lines[req.Line-1]
	}
	params := map[string]any{
		"textDocument": document,
		"position":     lspPosition{Line: req.Line - 1, Character: utf8ColumnToUTF16(line, req.Column) - 1},
	}
	if req.Operation == "references" {
		params["context"] = map[string]any{"includeDeclaration": false}
	}
	return server.request(lspMethodForOperation(req.Operation), params)
}

// lspMethodForOperation maps the operation string to the LSP method name.
func lspMethodForOperation(op string) string {
	switch op {
	case "definition":
		return "textDocument/definition"
	case "references":
		return "textDocument/references"
	case "implementation":
		return "textDocument/implementation"
	default:
		return "textDocument/definition"
	}
}

// parseLSPResult parses an LSP result (Location[] or LocationLink[]) into NavigateLocation slices.
func parseLSPResult(result any, workspaceRoot string, src []byte) []navigation.NavigateLocation {
	var locs []navigation.NavigateLocation

	if location, ok := result.(map[string]any); ok {
		result = []any{location}
	}
	switch raw := result.(type) {
	case []any:
		// Could be Location[] or LocationLink[]
		for _, item := range raw {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			// Check if it's a LocationLink (has targetUri) or Location (has uri)
			uri := ""
			if u, ok := obj["targetUri"]; ok {
				uri = fmt.Sprintf("%v", u)
			} else if u, ok := obj["uri"]; ok {
				uri = fmt.Sprintf("%v", u)
			}
			if uri == "" {
				continue
			}

			// Get range - LocationLink uses targetRange/targetSelectionRange
			var startLine, endLine, startCol, endCol float64
			if rng, ok := obj["targetRange"]; ok {
				if r, ok := rng.(map[string]any); ok {
					if s, ok := r["start"]; ok {
						if p, ok := s.(map[string]any); ok {
							if l, ok := p["line"].(float64); ok {
								startLine = l
							}
							if c, ok := p["character"].(float64); ok {
								startCol = c
							}
						}
					}
					if e, ok := r["end"]; ok {
						if p, ok := e.(map[string]any); ok {
							if l, ok := p["line"].(float64); ok {
								endLine = l
							}
							if c, ok := p["character"].(float64); ok {
								endCol = c
							}
						}
					}
				}
			} else if rng, ok := obj["range"]; ok {
				if r, ok := rng.(map[string]any); ok {
					if s, ok := r["start"]; ok {
						if p, ok := s.(map[string]any); ok {
							if l, ok := p["line"].(float64); ok {
								startLine = l
							}
							if c, ok := p["character"].(float64); ok {
								startCol = c
							}
						}
					}
					if e, ok := r["end"]; ok {
						if p, ok := e.(map[string]any); ok {
							if l, ok := p["line"].(float64); ok {
								endLine = l
							}
							if c, ok := p["character"].(float64); ok {
								endCol = c
							}
						}
					}
				}
			}

			// Convert URI to relative path
			absPath := fromFileURI(uri)
			relPath, _ := filepath.Rel(workspaceRoot, absPath)
			relPath = filepath.ToSlash(relPath)

			// Convert UTF-16 columns to code point columns.
			// The src parameter is the queried file's content; it only matches
			// when the result location is in the same file.
			lines := bytes.Split(src, []byte{'\n'})
			sLine := int(startLine)
			var startColCP, endColCP int
			var snippet string
			if sLine >= 0 && sLine < len(lines) {
				lineBytes := lines[sLine]
				startColCP = utf16ColumnToUTF8(lineBytes, int(startCol))
				endColCP = utf16ColumnToUTF8(lineBytes, int(endCol))
				snippet = strings.TrimSpace(string(lineBytes))
			} else {
				// Fallback: treat as UTF-16 == code point (ASCII-only assumption)
				startColCP = int(startCol) + 1
				endColCP = int(endCol) + 1
			}

			locs = append(locs, navigation.NavigateLocation{
				FilePath:    relPath,
				StartLine:   int(startLine) + 1, // 1-based
				EndLine:     int(endLine) + 1,   // 1-based
				StartColumn: startColCP,
				EndColumn:   endColCP,
				Snippet:     snippet,
			})
		}
	}

	if locs == nil {
		locs = []navigation.NavigateLocation{}
	}
	return locs
}

// detectServer returns the LSP server command for a given file path.
func detectServer(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".go":
		return "gopls"
	case ".js", ".jsx":
		return "typescript-language-server"
	case ".ts", ".tsx":
		return "typescript-language-server"
	case ".php":
		return "phpactor"
	case ".java":
		return "java-language-server"
	case ".py":
		return "pyright"
	case ".rs":
		return "rust-analyzer"
	case ".c", ".h":
		return "clangd"
	case ".cpp", ".hpp", ".cc", ".hh":
		return "clangd"
	default:
		return ""
	}
}

// intPtr returns a pointer to an int.
func intPtr(i int) *int {
	return &i
}

// LanguageServerAvailable reports whether the configured default is on PATH.
func LanguageServerAvailable(language string) bool {
	extensions := map[string]string{"go": ".go", "javascript": ".js", "typescript": ".ts", "php": ".php", "java": ".java"}
	executable := detectServer("source" + extensions[language])
	if executable == "" {
		return false
	}
	_, err := exec.LookPath(executable)
	return err == nil
}
