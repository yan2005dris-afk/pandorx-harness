// Package modelcatalog asks the providers which models they offer.
//
// The catalog that pandorx ships is curated: its identifiers were read from
// the binaries of the agents. A curated list is a promise about the past, and
// the provider decides which models an account can run.
//
// The source of an agent is the one that knows: its CLI when it can list
// (Antigravity, Codex), and the API of the provider when it cannot (Claude
// Code, MiniMax). The curated catalog is the fallback for the answers that
// do not arrive.
package modelcatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// The sources of the models of the agents.
const (
	// SourceAnthropic is the API of Anthropic, the one behind Claude Code.
	SourceAnthropic = "anthropic"
	// SourceMiniMax is the API of MiniMax, the one behind MiniMax Code.
	SourceMiniMax = "minimax"
	// SourceAntigravity is the session of the Antigravity agent.
	SourceAntigravity = "antigravity"
	// SourceCodex is the list of models the Codex CLI keeps of the API it
	// queries.
	SourceCodex = "codex"
	// SourceOpenCodeCLI is the local OpenCode CLI (`opencode models`).
	SourceOpenCodeCLI = "opencode-cli"
	// SourceOpenCodeAPI is the API of OpenCode Zen (`https://opencode.ai/zen/v1/models`).
	SourceOpenCodeAPI = "opencode"
	// SourceJunie is the local JetBrains Junie CLI (`junie list-models`).
	SourceJunie = "junie"
	// SourceOllama is the local daemon of Ollama.
	SourceOllama = "ollama"
)

// The endpoints of the providers that expose their models.
const (
	anthropicModelsURL = "https://api.anthropic.com/v1/models"
	minimaxModelsURL   = "https://api.minimaxi.chat/v1/models"
	opencodeModelsURL  = "https://opencode.ai/zen/v1/models"
	anthropicVersion   = "2023-06-01"
)

// anthropicQuery asks Anthropic for the models that are alive.
//
// A model that is deprecated or retired is still in the catalogue of the
// provider, and offering it is offering a model that is on its way out.
const anthropicQuery = "lifecycle=active"

// The deadlines of the queries.
//
// A source that does not answer cannot leave the screen waiting forever: the
// person has a fallback and the fallback has to be reachable.
const (
	apiTimeout = 15 * time.Second
	cliTimeout = 20 * time.Second
)

// waitDelay bounds the wait for the pipes of a command that left a child
// behind: the screen gives up on them instead of waiting for the child.
const waitDelay = 2 * time.Second

// maxPages bounds the pages a provider is asked for: a provider that keeps
// answering "there is more" without advancing cannot make the screen spin.
const maxPages = 10

// sourceLabels are the names the person reads for each source.
var sourceLabels = map[string]string{
	SourceAnthropic:   "API de Anthropic",
	SourceMiniMax:     "API de MiniMax",
	SourceAntigravity: "la sesión de Antigravity",
	SourceCodex:       "la API que consulta Codex",
	SourceOpenCodeCLI: "el CLI de OpenCode",
	SourceOpenCodeAPI: "API de OpenCode Zen",
	SourceJunie:       "el CLI de Junie",
	SourceOllama:      "daemon local de Ollama",
}

// Runner runs a command and returns its standard output.
//
// It is a seam: a test decides what the agent answers.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Lister asks the providers which models they offer.
type Lister struct {
	// HTTPClient is the client of the API queries.
	HTTPClient *http.Client

	// Runner runs the command of an agent that knows its models.
	Runner Runner

	// Home is the home of the person, where the agents keep their state.
	Home string

	// CodexHome is the root of the configuration of Codex. It defaults to
	// `~/.codex`, and `CODEX_HOME` moves it.
	CodexHome string

	// AnthropicURL is where the models of Anthropic are asked for. It
	// defaults to the public API, and a test points it at its own server.
	AnthropicURL string

	// MiniMaxURL is where the models of MiniMax are asked for. It defaults
	// to the public API, and a test points it at its own server.
	MiniMaxURL string

	// OpenCodeURL is where the models of OpenCode Zen are asked for. It
	// defaults to the public API, and a test points it at its own server.
	OpenCodeURL string

	// OllamaURL is where the models of Ollama are asked for. It defaults to
	// the local daemon, and a test points it at its own server.
	OllamaURL string
}

// New returns a lister that asks the providers over the network.
func New(home string) *Lister {
	return &Lister{
		HTTPClient: &http.Client{Timeout: apiTimeout},
		Runner:     runCommand,
		Home:       home,
	}
}

// List returns the models the agent offers and the source that answered.
//
// An error means the source did not answer: the caller falls back to the
// catalog of pandorx and says so.
func (l *Lister) List(ctx context.Context, agent, credential string) ([]governance.ModelOffer, governance.ModelSource, error) {
	switch agent {
	case governance.AgentClaude:
		return l.listAPI(ctx, SourceAnthropic, l.anthropicURL(), credential, anthropicHeaders, anthropicQuery)
	case governance.AgentMCode:
		return l.listAPI(ctx, SourceMiniMax, l.minimaxURL(), credential, bearerHeaders, "")
	case governance.AgentAntigravity:
		return l.listAntigravity(ctx)
	case governance.AgentCodex:
		return l.listCodexCache()
	case governance.AgentOpenCode:
		return l.listOpenCode(ctx, credential)
	case governance.AgentJunie:
		return l.listJunie(ctx, credential)
	case governance.AgentOllama:
		return l.listOllama(ctx)
	}
	return nil, governance.ModelSource{}, fmt.Errorf("the agent %q has no source of models", agent)
}

// listAPI asks a provider which models it offers.
//
// The credential travels in the header of the request and never reaches the
// log: an answer that fails says the status, not the key.
//
// A provider that answers in pages is asked for all of them: a truncated list
// is a list that lies by omission.
//
// A source that answers without models did not answer: the screen offers the
// catalog of pandorx and says why, instead of an empty list that looks like
// the truth.
func (l *Lister) listAPI(ctx context.Context, source, endpoint, credential string, headers func(string) http.Header, query string) ([]governance.ModelOffer, governance.ModelSource, error) {
	if strings.TrimSpace(credential) == "" {
		return nil, governance.ModelSource{}, fmt.Errorf("the query to %s needs a credential", source)
	}
	target := endpoint
	if query != "" {
		target += "?" + query
	}
	models := []governance.ModelOffer{}
	after := ""
	for page := 0; page < maxPages; page++ {
		answer, err := l.queryPage(ctx, source, target, credential, headers, after)
		if err != nil {
			return nil, governance.ModelSource{}, err
		}
		models = append(models, answer.models...)
		if !answer.hasMore || answer.lastID == "" || answer.lastID == after {
			break
		}
		after = answer.lastID
	}
	if len(models) == 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the source %s answered without models", source)
	}
	return models, sourceOf(source), nil
}

// modelPage is one page of the answer of a provider.
type modelPage struct {
	models  []governance.ModelOffer
	hasMore bool
	lastID  string
}

// queryPage asks a provider for one page of its models.
func (l *Lister) queryPage(ctx context.Context, source, endpoint, credential string, headers func(string) http.Header, after string) (modelPage, error) {
	target := endpoint
	if after != "" {
		separator := "?"
		if strings.Contains(target, "?") {
			separator = "&"
		}
		target += separator + "after_id=" + neturl.QueryEscape(after)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return modelPage{}, err
	}
	req.Header = headers(credential)
	resp, err := l.client().Do(req)
	if err != nil {
		return modelPage{}, fmt.Errorf("the query to %s did not answer: %w", source, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return modelPage{}, fmt.Errorf("the query to %s answered %s", source, resp.Status)
	}
	var body struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			ModelInfo   struct {
				Lifecycle string `json:"lifecycle"`
			} `json:"model_info"`
		} `json:"data"`
		HasMore bool   `json:"has_more"`
		LastID  string `json:"last_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return modelPage{}, fmt.Errorf("the answer of %s is not a list of models: %w", source, err)
	}
	page := modelPage{hasMore: body.HasMore, lastID: body.LastID}
	for _, entry := range body.Data {
		if entry.ID == "" {
			continue
		}
		// A model that is on its way out is not one the account should
		// start with: the provider says so in the answer.
		if lifecycle := entry.ModelInfo.Lifecycle; lifecycle != "" && lifecycle != "active" {
			continue
		}
		page.models = append(page.models, governance.ModelOffer{ID: entry.ID, DisplayName: entry.DisplayName})
	}
	return page, nil
}

// listAntigravity asks the agent which models its session offers.
//
// The agent knows: it queries the provider with the session of the person and
// answers with what that session can run.
//
// The query has a deadline: an agent that does not answer cannot leave the
// screen waiting forever.
func (l *Lister) listAntigravity(ctx context.Context) ([]governance.ModelOffer, governance.ModelSource, error) {
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	runner := l.runner()
	out, err := runner(ctx, "agy", "models")
	if err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Antigravity did not answer: %w", err)
	}
	models := []governance.ModelOffer{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		id, name, _ := strings.Cut(line, "\t")
		id = strings.TrimSpace(id)
		// A line that is not an identifier is not a model: the agent
		// announces what it is doing before it answers.
		if id == "" || strings.ContainsAny(id, " \t") {
			continue
		}
		models = append(models, governance.ModelOffer{ID: id, DisplayName: strings.TrimSpace(name)})
	}
	if len(models) == 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Antigravity answered without models")
	}
	return models, sourceOf(SourceAntigravity), nil
}

// listCodexCache reads the list of models that the Codex CLI keeps of the
// API it queries.
//
// The file is the agent's own answer: it says which models the account can
// run and which ones are hidden. It is read only — pandorx never writes in
// the home of an agent.
func (l *Lister) listCodexCache() ([]governance.ModelOffer, governance.ModelSource, error) {
	path := filepath.Join(l.codexHome(), "models_cache.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("read the model cache of Codex: %w", err)
	}
	var body struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the model cache of Codex is not a list of models: %w", err)
	}
	models := []governance.ModelOffer{}
	for _, entry := range body.Models {
		if entry.Slug == "" || !codexLists(entry.Visibility) {
			continue
		}
		models = append(models, governance.ModelOffer{ID: entry.Slug, DisplayName: entry.DisplayName})
	}
	if len(models) == 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the model cache of Codex holds no visible model")
	}
	return models, sourceOf(SourceCodex), nil
}

// codexLists says whether the Codex CLI lists a model.
//
// The CLI hides a model with a visibility of its own. A model it does not
// list is not offered, whatever the word it uses to say so: offering a model
// the account cannot run is the failure this slice exists to fix.
func codexLists(visibility string) bool {
	switch visibility {
	case "", "list":
		return true
	default:
		return false
	}
}

// anthropicURL is where the models of Anthropic are asked for.
func (l *Lister) anthropicURL() string {
	if l.AnthropicURL != "" {
		return l.AnthropicURL
	}
	return anthropicModelsURL
}

// minimaxURL is where the models of MiniMax are asked for.
func (l *Lister) minimaxURL() string {
	if l.MiniMaxURL != "" {
		return l.MiniMaxURL
	}
	return minimaxModelsURL
}

// opencodeURL is where the models of OpenCode Zen are asked for.
func (l *Lister) opencodeURL() string {
	if l.OpenCodeURL != "" {
		return l.OpenCodeURL
	}
	return opencodeModelsURL
}

// listOpenCode queries the local `opencode` CLI first (which includes free
// Zen models without requiring an API key), and falls back to the OpenCode
// Zen HTTP API when a credential is available. Free models are tagged with
// "(Gratis)" and sorted first.
func (l *Lister) listOpenCode(ctx context.Context, credential string) ([]governance.ModelOffer, governance.ModelSource, error) {
	if models, err := l.listOpenCodeCLI(ctx); err == nil && len(models) > 0 {
		return models, sourceOf(SourceOpenCodeCLI), nil
	}
	if strings.TrimSpace(credential) != "" {
		models, src, err := l.listAPI(ctx, SourceOpenCodeAPI, l.opencodeURL(), credential, bearerHeaders, "")
		if err != nil {
			return nil, governance.ModelSource{}, err
		}
		return prioritizeFreeOpenCodeModels(models, nil), src, nil
	}
	return nil, governance.ModelSource{}, fmt.Errorf("the agent OpenCode did not answer and no API credential is configured")
}

// listOpenCodeCLI executes `opencode models --verbose` (falling back to
// `opencode models`) and extracts model IDs, detecting free models ($0.00 /
// -free / opencode/ Zen free models) and placing them first.
func (l *Lister) listOpenCodeCLI(ctx context.Context) ([]governance.ModelOffer, error) {
	cliCtx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	runner := l.runner()
	out, err := runner(cliCtx, "opencode", "models", "--verbose")
	if err != nil {
		out, err = runner(cliCtx, "opencode", "models")
		if err != nil {
			return nil, fmt.Errorf("the agent OpenCode did not answer: %w", err)
		}
	}
	models := parseOpenCodeCLIOutput(string(out))
	if len(models) == 0 {
		return nil, fmt.Errorf("the agent OpenCode answered without models")
	}
	return models, nil
}

// parseOpenCodeCLIOutput parses the output of `opencode models --verbose` or
// `opencode models`. Lines matching `<provider>/<model>` start a model block;
// subsequent indented or metadata lines in `--verbose` mode are inspected for
// zero-cost indicators (`$0.00`, `"input": 0`, `"cost": 0`, `free`).
func parseOpenCodeCLIOutput(raw string) []governance.ModelOffer {
	var rawModels []governance.ModelOffer
	freeByMetadata := map[string]bool{}
	var currentID string

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if isOpenCodeModelID(trimmed) {
			id := trimmed
			if !strings.Contains(id, "/") && strings.HasPrefix(id, "opencode-") {
				id = "opencode/" + strings.TrimPrefix(id, "opencode-")
			}
			currentID = id
			rawModels = append(rawModels, governance.ModelOffer{ID: id})
			continue
		}
		if currentID != "" && lineIndicatesFreeCost(trimmed) {
			freeByMetadata[currentID] = true
		}
	}
	return prioritizeFreeOpenCodeModels(rawModels, freeByMetadata)
}

func isOpenCodeModelID(s string) bool {
	if strings.ContainsAny(s, " \t{}[]\":,") {
		return false
	}
	slash := strings.IndexByte(s, '/')
	if slash <= 0 || slash == len(s)-1 {
		return false
	}
	return true
}

func lineIndicatesFreeCost(line string) bool {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "$0.00") || strings.Contains(lower, "$0/m") || strings.Contains(lower, "$0 /") {
		return true
	}
	if strings.Contains(lower, "\"input\": 0") || strings.Contains(lower, "\"input\":0") {
		if strings.Contains(lower, "\"output\": 0") || strings.Contains(lower, "\"output\":0") {
			return true
		}
	}
	return false
}

func isKnownFreeOpenCodeModel(id string, freeMeta map[string]bool) bool {
	if freeMeta != nil && freeMeta[id] {
		return true
	}
	lower := strings.ToLower(id)
	if strings.HasSuffix(lower, "-free") || strings.Contains(lower, "-free-") || strings.Contains(lower, "/free-") {
		return true
	}
	switch lower {
	case "opencode/big-pickle", "big-pickle",
		"opencode/minimax-m2.5-free", "minimax-m2.5-free",
		"opencode/mimo-v2-pro-free", "mimo-v2-pro-free",
		"opencode/nemotron-3-super-free", "nemotron-3-super-free":
		return true
	}
	return false
}

func prioritizeFreeOpenCodeModels(models []governance.ModelOffer, freeMeta map[string]bool) []governance.ModelOffer {
	var freeList, paidList []governance.ModelOffer
	seen := map[string]bool{}
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(m.DisplayName)
		if isKnownFreeOpenCodeModel(id, freeMeta) {
			if name == "" {
				name = id + " (Gratis)"
			} else if !strings.Contains(strings.ToLower(name), "gratis") && !strings.Contains(strings.ToLower(name), "free") {
				name = name + " (Gratis)"
			} else if !strings.Contains(strings.ToLower(name), "gratis") {
				name = name + " (Gratis)"
			}
			freeList = append(freeList, governance.ModelOffer{ID: id, DisplayName: name})
		} else {
			paidList = append(paidList, governance.ModelOffer{ID: id, DisplayName: name})
		}
	}
	return append(freeList, paidList...)
}

// codexHome is the root of the configuration of Codex.
func (l *Lister) codexHome() string {
	if l.CodexHome != "" {
		return l.CodexHome
	}
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	return filepath.Join(l.home(), ".codex")
}

// home is the home of the person.
func (l *Lister) home() string {
	if l.Home != "" {
		return l.Home
	}
	return os.Getenv("HOME")
}

// client is the client of the API queries.
//
// The fallback carries its own deadline: a client without one would wait for
// a provider that never answers.
func (l *Lister) client() *http.Client {
	if l.HTTPClient != nil {
		return l.HTTPClient
	}
	return &http.Client{Timeout: apiTimeout}
}

// runner is the runner of the commands of the agents.
func (l *Lister) runner() Runner {
	if l.Runner != nil {
		return l.Runner
	}
	return runCommand
}

// sourceOf is the source of a list of models.
func sourceOf(id string) governance.ModelSource {
	label, ok := sourceLabels[id]
	if !ok {
		label = id
	}
	return governance.ModelSource{ID: id, Label: label, Live: true}
}

// anthropicHeaders are the headers of the API of Anthropic.
func anthropicHeaders(credential string) http.Header {
	header := http.Header{}
	header.Set("x-api-key", credential)
	header.Set("anthropic-version", anthropicVersion)
	return header
}

// bearerHeaders are the headers of an API that speaks the dialect of OpenAI.
func bearerHeaders(credential string) http.Header {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+credential)
	return header
}

// runCommand runs a command and returns its standard output.
//
// The wait is bounded twice: the context kills the command when the deadline
// arrives, and the delay gives up on the pipes when the command leaves a
// child behind that keeps them open. Without the second one, a command whose
// child outlives it would hold the screen for as long as the child lives.
func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = waitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), message)
	}
	return stdout.Bytes(), nil
}

func (l *Lister) ollamaURL() string {
	if l.OllamaURL != "" {
		return l.OllamaURL
	}
	if host := os.Getenv("OLLAMA_HOST"); host != "" {
		if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
			return "http://" + host
		}
		return host
	}
	return "http://127.0.0.1:11434"
}

func (l *Lister) listOllama(ctx context.Context) ([]governance.ModelOffer, governance.ModelSource, error) {
	url := l.ollamaURL() + "/api/tags"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, governance.ModelSource{}, err
	}
	resp, err := l.client().Do(req)
	if err != nil {
		return l.listOllamaFallback(ctx)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return l.listOllamaFallback(ctx)
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the answer of Ollama is not a list of models: %w", err)
	}
	offers := make([]governance.ModelOffer, 0, len(body.Models))
	for _, m := range body.Models {
		if m.Name != "" {
			offers = append(offers, governance.ModelOffer{ID: m.Name})
		}
	}
	if len(offers) == 0 {
		return l.listOllamaFallback(ctx)
	}
	return offers, sourceOf(SourceOllama), nil
}

func (l *Lister) listOllamaFallback(ctx context.Context) ([]governance.ModelOffer, governance.ModelSource, error) {
	runner := l.runner()
	out, err := runner(ctx, "ollama", "list")
	if err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Ollama did not answer: %w", err)
	}
	var offers []governance.ModelOffer
	lines := strings.Split(string(out), "\n")
	for i, line := range lines {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] != "" {
			offers = append(offers, governance.ModelOffer{ID: fields[0]})
		}
	}
	if len(offers) == 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Ollama answered without models")
	}
	return offers, sourceOf(SourceOllama), nil
}

// listJunie runs `junie list-models` (optionally passing --auth=<token>),
// strips any startup log banner before the JSON object, and returns model
// offers normalized with the "junie/" prefix.
func (l *Lister) listJunie(ctx context.Context, credential string) ([]governance.ModelOffer, governance.ModelSource, error) {
	cliCtx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()

	args := []string{"list-models"}
	if trimmed := strings.TrimSpace(credential); trimmed != "" {
		args = []string{"--auth=" + trimmed, "list-models"}
	}

	out, err := l.runner()(cliCtx, "junie", args...)
	if err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Junie did not answer: %w", err)
	}

	raw := string(out)
	idx := strings.IndexByte(raw, '{')
	if idx < 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the answer of Junie is not JSON")
	}

	var body struct {
		Models []struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw[idx:]), &body); err != nil {
		return nil, governance.ModelSource{}, fmt.Errorf("the answer of Junie is not a list of models: %w", err)
	}

	offers := make([]governance.ModelOffer, 0, len(body.Models))
	seen := make(map[string]bool, len(body.Models))
	for _, entry := range body.Models {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			continue
		}
		if !strings.HasPrefix(id, "junie/") {
			id = "junie/" + id
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		displayName := strings.TrimSpace(entry.DisplayName)
		if displayName != "" && !strings.HasPrefix(strings.ToLower(displayName), "junie") {
			displayName = "Junie " + displayName
		}
		offers = append(offers, governance.ModelOffer{
			ID:          id,
			DisplayName: displayName,
		})
	}
	if len(offers) == 0 {
		return nil, governance.ModelSource{}, fmt.Errorf("the agent Junie answered without models")
	}
	return offers, sourceOf(SourceJunie), nil
}
