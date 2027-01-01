package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// --- Types LSP ---

type LSPPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type LSPRange struct {
	Start LSPPosition `json:"start"`
	End   LSPPosition `json:"end"`
}

type LSPDiagnostic struct {
	Range    LSPRange `json:"range"`
	Severity int      `json:"severity"` // 1=error, 2=warning, 3=info, 4=hint
	Message  string   `json:"message"`
	Source   string   `json:"source"`
}

type LSPTextEdit struct {
	Range   LSPRange `json:"range"`
	NewText string   `json:"newText"`
}

type LSPCompletionItem struct {
	Label            string          `json:"label"`
	Kind             int             `json:"kind"`
	Detail           string          `json:"detail"`
	Documentation    json.RawMessage `json:"documentation"`
	InsertText       string          `json:"insertText"`
	InsertTextFormat int             `json:"insertTextFormat"`
	SortText         string          `json:"sortText"`
	FilterText       string          `json:"filterText"`
	TextEdit         *LSPTextEdit    `json:"textEdit"`
}

type LSPCompletionList struct {
	IsIncomplete bool                `json:"isIncomplete"`
	Items        []LSPCompletionItem `json:"items"`
}

type LSPMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *LSPError       `json:"error,omitempty"`
}

type LSPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// --- Spécifications des serveurs LSP connus ---

type LSPServerCommand struct {
	Command string
	Args    []string
}

type LSPSpec struct {
	Language    string
	Name        string
	Commands    []LSPServerCommand
	InstallHint string
}

var lspSpecs = []LSPSpec{
	{
		Language: "go", Name: "Go",
		Commands:    []LSPServerCommand{{Command: "gopls"}},
		InstallHint: "go install golang.org/x/tools/gopls@latest",
	},
	{
		Language: "rust", Name: "Rust",
		Commands:    []LSPServerCommand{{Command: "rust-analyzer"}},
		InstallHint: "rustup component add rust-analyzer",
	},
	{
		Language: "c", Name: "C",
		Commands:    []LSPServerCommand{{Command: "clangd", Args: []string{"--log=error"}}},
		InstallHint: "installer clangd / clang-tools",
	},
	{
		Language: "cpp", Name: "C++",
		Commands:    []LSPServerCommand{{Command: "clangd", Args: []string{"--log=error"}}},
		InstallHint: "installer clangd / clang-tools",
	},
	{
		Language: "typescript", Name: "TypeScript",
		Commands:    []LSPServerCommand{{Command: "typescript-language-server", Args: []string{"--stdio"}}},
		InstallHint: "npm install -g typescript typescript-language-server",
	},
	{
		Language: "javascript", Name: "JavaScript",
		Commands:    []LSPServerCommand{{Command: "typescript-language-server", Args: []string{"--stdio"}}},
		InstallHint: "npm install -g typescript typescript-language-server",
	},
	{
		Language: "python", Name: "Python",
		Commands: []LSPServerCommand{
			{Command: "pylsp"},
			{Command: "pyright-langserver", Args: []string{"--stdio"}},
		},
		InstallHint: "pip install python-lsp-server  ou  npm install -g pyright",
	},
	{
		Language: "bash", Name: "Bash",
		Commands:    []LSPServerCommand{{Command: "bash-language-server", Args: []string{"start"}}},
		InstallHint: "npm install -g bash-language-server",
	},
	{
		Language: "zig", Name: "Zig",
		Commands:    []LSPServerCommand{{Command: "zls"}},
		InstallHint: "installer zls",
	},
	{
		Language: "lua", Name: "Lua",
		Commands:    []LSPServerCommand{{Command: "lua-language-server"}},
		InstallHint: "installer lua-language-server",
	},
	{
		Language: "ruby", Name: "Ruby",
		Commands:    []LSPServerCommand{{Command: "solargraph", Args: []string{"stdio"}}},
		InstallHint: "gem install solargraph",
	},
	{
		Language: "java", Name: "Java",
		Commands:    []LSPServerCommand{{Command: "jdtls"}},
		InstallHint: "installer eclipse.jdt.ls (jdtls)",
	},
	{
		Language: "dart", Name: "Dart",
		Commands:    []LSPServerCommand{{Command: "dart", Args: []string{"language-server", "--protocol=lsp"}}},
		InstallHint: "installer le SDK Dart (dart language-server --protocol=lsp)",
	},
	{
		Language: "gleam", Name: "Gleam",
		Commands:    []LSPServerCommand{{Command: "gleam", Args: []string{"lsp"}}},
		InstallHint: "installer Gleam (gleam lsp est intégré)",
	},
}

func lspSpecForLanguage(language string) (LSPSpec, bool) {
	for _, sp := range lspSpecs {
		if sp.Language == language {
			return sp, true
		}
	}
	return LSPSpec{}, false
}

// resolveLSPCommand retourne le chemin résolu et la commande à lancer pour un langage.
func resolveLSPCommand(language string) (path, command string, args []string, ok bool) {
	// Les serveurs enregistrés (installation VSIX, npm, go, etc.) sont prioritaires.
	if custom, exists := lookupCustomLSP(language); exists {
		if p, err := exec.LookPath(custom.Command); err == nil {
			return p, custom.Command, append([]string(nil), custom.Args...), true
		}
		return "", custom.Command, append([]string(nil), custom.Args...), false
	}
	sp, found := lspSpecForLanguage(language)
	if !found || len(sp.Commands) == 0 {
		return "", "", nil, false
	}
	for _, cand := range sp.Commands {
		if p, err := exec.LookPath(cand.Command); err == nil {
			return p, cand.Command, append([]string(nil), cand.Args...), true
		}
	}
	first := sp.Commands[0]
	return "", first.Command, append([]string(nil), first.Args...), false
}

// --- Client LSP ---

type LSPClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser

	mu        sync.Mutex
	writeMu   sync.Mutex
	nextID    int
	pending   map[string]chan LSPMessage
	diags     map[string][]LSPDiagnostic
	diagsMu   sync.Mutex
	alive     bool
	rootDir   string
	language  string
	onDiags   func(uri string, diags []LSPDiagnostic)
	closeOnce sync.Once
}

func NewLSPClient(language, rootDir string) *LSPClient {
	return &LSPClient{
		pending:  make(map[string]chan LSPMessage),
		diags:    make(map[string][]LSPDiagnostic),
		rootDir:  rootDir,
		language: language,
	}
}

func (c *LSPClient) commandForLanguage() (string, []string, bool) {
	_, cmd, args, ok := resolveLSPCommand(c.language)
	return cmd, args, ok
}

func (c *LSPClient) Start() error {
	cmdName, args, ok := c.commandForLanguage()
	if !ok {
		return fmt.Errorf("no LSP for %s", c.language)
	}
	if _, err := exec.LookPath(cmdName); err != nil {
		return fmt.Errorf("%s not installed", cmdName)
	}
	cmd := exec.Command(cmdName, args...)
	if c.rootDir != "" {
		cmd.Dir = c.rootDir
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	c.cmd = cmd
	c.stdin = stdin
	c.stdout = stdout
	c.mu.Lock()
	c.alive = true
	c.mu.Unlock()
	go c.readLoop()
	return nil
}

func (c *LSPClient) IsAlive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.alive
}

func (c *LSPClient) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd != nil && c.cmd.Process != nil {
		return c.cmd.Process.Pid
	}
	return 0
}

func (c *LSPClient) failPending() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, ch := range c.pending {
		close(ch)
		delete(c.pending, k)
	}
}

// Boucle de lecture : framing Content-Length et dispatch des messages.
func (c *LSPClient) readLoop() {
	reader := bufio.NewReaderSize(c.stdout, 64*1024)
	for {
		contentLen := 0
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				c.setDead()
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				v := strings.TrimSpace(line[len("Content-Length:"):])
				contentLen, _ = strconv.Atoi(v)
			}
		}
		if contentLen <= 0 || contentLen > 64*1024*1024 {
			continue
		}
		body := make([]byte, contentLen)
		if _, err := io.ReadFull(reader, body); err != nil {
			c.setDead()
			return
		}
		var msg LSPMessage
		if err := json.Unmarshal(body, &msg); err != nil {
			continue
		}
		// Réponse à une requête
		if len(msg.ID) > 0 && msg.Method == "" {
			key := string(msg.ID)
			c.mu.Lock()
			ch, ok := c.pending[key]
			if ok {
				delete(c.pending, key)
			}
			c.mu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}
		// Requête serveur -> client : répondre pour ne pas bloquer le serveur.
		if len(msg.ID) > 0 && msg.Method != "" {
			var result json.RawMessage = json.RawMessage("null")
			switch msg.Method {
			case "workspace/configuration":
				var params struct {
					Items []json.RawMessage `json:"items"`
				}
				if json.Unmarshal(msg.Params, &params) == nil {
					arr := make([]interface{}, len(params.Items))
					b, _ := json.Marshal(arr)
					result = b
				}
			case "workspace/applyEdit":
				result = json.RawMessage(`{"applied":false}`)
			}
			_ = c.send(LSPMessage{ID: msg.ID, Result: result})
			continue
		}
		// Notification publishDiagnostics
		if msg.Method == "textDocument/publishDiagnostics" {
			var params struct {
				URI         string          `json:"uri"`
				Diagnostics []LSPDiagnostic `json:"diagnostics"`
			}
			if err := json.Unmarshal(msg.Params, &params); err == nil {
				c.diagsMu.Lock()
				c.diags[normalizeURI(params.URI)] = params.Diagnostics
				c.diagsMu.Unlock()
				lspDiagsChanged.Store(true)
				c.mu.Lock()
				cb := c.onDiags
				c.mu.Unlock()
				if cb != nil {
					cb(params.URI, params.Diagnostics)
				}
			}
		}
	}
}

func (c *LSPClient) setDead() {
	c.mu.Lock()
	wasAlive := c.alive
	c.alive = false
	c.mu.Unlock()
	if wasAlive {
		c.failPending()
	}
}

func (c *LSPClient) send(msg LSPMessage) error {
	msg.JSONRPC = "2.0"
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	var buf []byte
	buf = append(buf, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))...)
	buf = append(buf, body...)

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	alive := c.alive
	stdin := c.stdin
	c.mu.Unlock()
	if !alive || stdin == nil {
		return fmt.Errorf("lsp dead")
	}
	_, err = stdin.Write(buf)
	return err
}

func (c *LSPClient) requestTimeout(method string, params interface{}, timeout time.Duration) (LSPMessage, error) {
	if !c.IsAlive() {
		return LSPMessage{}, fmt.Errorf("lsp dead")
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	idBytes, _ := json.Marshal(id)
	ch := make(chan LSPMessage, 1)
	c.pending[string(idBytes)] = ch
	c.mu.Unlock()

	var paramsBytes json.RawMessage
	if params != nil {
		paramsBytes, _ = json.Marshal(params)
	}
	if err := c.send(LSPMessage{ID: idBytes, Method: method, Params: paramsBytes}); err != nil {
		c.mu.Lock()
		delete(c.pending, string(idBytes))
		c.mu.Unlock()
		return LSPMessage{}, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case m, ok := <-ch:
		if !ok {
			return LSPMessage{}, fmt.Errorf("lsp closed")
		}
		return m, nil
	case <-timer.C:
		c.mu.Lock()
		delete(c.pending, string(idBytes))
		c.mu.Unlock()
		return LSPMessage{}, fmt.Errorf("lsp timeout")
	}
}

func (c *LSPClient) request(method string, params interface{}) (LSPMessage, error) {
	return c.requestTimeout(method, params, 15*time.Second)
}

func (c *LSPClient) notify(method string, params interface{}) error {
	var paramsBytes json.RawMessage
	if params != nil {
		paramsBytes, _ = json.Marshal(params)
	}
	return c.send(LSPMessage{Method: method, Params: paramsBytes})
}

func (c *LSPClient) Initialize() error {
	rootURI := ""
	workspaceFolders := []map[string]string(nil)
	if c.rootDir != "" {
		rootURI = pathToURI(c.rootDir)
		workspaceFolders = []map[string]string{{
			"uri":  rootURI,
			"name": filepath.Base(c.rootDir),
		}}
	}
	params := map[string]interface{}{
		"processId":        nil,
		"rootUri":          rootURI,
		"workspaceFolders": workspaceFolders,
		"capabilities": map[string]interface{}{
			"textDocument": map[string]interface{}{
				"synchronization": map[string]interface{}{
					"didSave": true,
				},
				"publishDiagnostics": map[string]interface{}{
					"relatedInformation": true,
				},
				"completion": map[string]interface{}{
					"contextSupport": true,
					"completionItem": map[string]interface{}{
						"snippetSupport":          false,
						"commitCharactersSupport": false,
						"documentationFormat":     []string{"plaintext", "markdown"},
						"deprecatedSupport":       false,
						"preselectSupport":        false,
					},
				},
				"formatting": map[string]interface{}{
					"dynamicRegistration": false,
				},
			},
			"workspace": map[string]interface{}{
				"configuration":    true,
				"workspaceFolders": true,
			},
		},
	}
	if _, err := c.requestTimeout("initialize", params, 12*time.Second); err != nil {
		return err
	}
	return c.notify("initialized", map[string]interface{}{})
}

func (c *LSPClient) DidOpen(uri, languageID, text string) error {
	return c.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri":        uri,
			"languageId": languageID,
			"version":    1,
			"text":       text,
		},
	})
}

func (c *LSPClient) DidChange(uri string, version int, text string) error {
	return c.notify("textDocument/didChange", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri":     uri,
			"version": version,
		},
		"contentChanges": []map[string]interface{}{
			{"text": text},
		},
	})
}

func (c *LSPClient) DidSave(uri string) error {
	return c.notify("textDocument/didSave", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
	})
}

func (c *LSPClient) DidClose(uri string) error {
	return c.notify("textDocument/didClose", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
	})
}

// RequestCompletion demande les suggestions de complétion au serveur LSP.
func (c *LSPClient) RequestCompletion(uri string, line, character, triggerKind int, triggerChar string) ([]LSPCompletionItem, error) {
	params := map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     map[string]interface{}{"line": line, "character": character},
	}
	if triggerKind > 0 {
		ctx := map[string]interface{}{"triggerKind": triggerKind}
		if triggerChar != "" {
			ctx["triggerCharacter"] = triggerChar
		}
		params["context"] = ctx
	}
	msg, err := c.requestTimeout("textDocument/completion", params, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if msg.Error != nil {
		return nil, fmt.Errorf("lsp: %s", msg.Error.Message)
	}
	return parseCompletionResult(msg.Result)
}

func parseCompletionResult(raw json.RawMessage) ([]LSPCompletionItem, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []LSPCompletionItem
	if err := json.Unmarshal(raw, &items); err == nil {
		return items, nil
	}
	var list LSPCompletionList
	if err := json.Unmarshal(raw, &list); err == nil {
		return list.Items, nil
	}
	return nil, fmt.Errorf("résultat de complétion invalide")
}

// RequestFormatting demande un formatage complet du document au serveur LSP.
func (c *LSPClient) RequestFormatting(uri string, tabSize int) ([]LSPTextEdit, error) {
	if tabSize < 1 {
		tabSize = 4
	}
	params := map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"options": map[string]interface{}{
			"tabSize":      tabSize,
			"insertSpaces": true,
		},
	}
	msg, err := c.requestTimeout("textDocument/formatting", params, 8*time.Second)
	if err != nil {
		return nil, err
	}
	if msg.Error != nil {
		return nil, fmt.Errorf("lsp: %s", msg.Error.Message)
	}
	if len(msg.Result) == 0 || string(msg.Result) == "null" {
		return nil, nil
	}
	var edits []LSPTextEdit
	if err := json.Unmarshal(msg.Result, &edits); err != nil {
		return nil, err
	}
	return edits, nil
}

func (c *LSPClient) Shutdown() {
	c.closeOnce.Do(func() {
		if c.IsAlive() {
			_, _ = c.requestTimeout("shutdown", nil, 800*time.Millisecond)
			_ = c.notify("exit", nil)
		}
		c.setDead()
		c.writeMu.Lock()
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		c.writeMu.Unlock()
		if c.cmd != nil && c.cmd.Process != nil {
			done := make(chan struct{})
			go func() {
				_ = c.cmd.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(600 * time.Millisecond):
				_ = c.cmd.Process.Kill()
				<-done
			}
		}
	})
}

func (c *LSPClient) GetDiagnostics(uri string) []LSPDiagnostic {
	c.diagsMu.Lock()
	defer c.diagsMu.Unlock()
	d := c.diags[uri]
	out := make([]LSPDiagnostic, len(d))
	copy(out, d)
	return out
}

func (c *LSPClient) SetDiagCallback(fn func(uri string, diags []LSPDiagnostic)) {
	c.mu.Lock()
	c.onDiags = fn
	c.mu.Unlock()
}

func (c *LSPClient) LanguageID() string {
	return lspDidOpenLanguageID(c.language)
}

// lspDidOpenLanguageID convertit l'identifiant interne vers le languageId
// attendu par les serveurs LSP (protocole textDocument/didOpen).
func lspDidOpenLanguageID(language string) string {
	switch language {
	case "bash":
		return "shellscript"
	case "c":
		return "c"
	case "cpp":
		return "cpp"
	case "javascript":
		return "javascript"
	case "typescript":
		return "typescript"
	default:
		return language
	}
}

// --- Gestionnaire LSP ---

type LSPServerStatus struct {
	Language     string
	Name         string
	Command      string
	Args         []string
	ResolvedPath string
	Installed    bool
	Running      bool
	Busy         bool
	Restarting   bool
	Error        string
	RootDir      string
	PID          int
	InstallHint  string
}

type LSPManager struct {
	mu         sync.Mutex
	startMu    sync.Mutex
	clients    map[string]*LSPClient
	errors     map[string]string
	starting   map[string]bool
	stopping   map[string]bool
	restarting map[string]bool
	roots      map[string]string
}

func NewLSPManager() *LSPManager {
	return &LSPManager{
		clients:    make(map[string]*LSPClient),
		errors:     make(map[string]string),
		starting:   make(map[string]bool),
		stopping:   make(map[string]bool),
		restarting: make(map[string]bool),
		roots:      make(map[string]string),
	}
}

var lspManager = NewLSPManager()

func (m *LSPManager) spawn(language, rootDir string) (*LSPClient, error) {
	c := NewLSPClient(language, rootDir)
	if err := c.Start(); err != nil {
		return nil, err
	}
	if err := c.Initialize(); err != nil {
		c.Shutdown()
		return nil, err
	}
	return c, nil
}

func (m *LSPManager) getOrStart(language, rootDir string) *LSPClient {
	if language == "" {
		return nil
	}
	m.mu.Lock()
	if c := m.clients[language]; c != nil {
		if c.IsAlive() {
			m.mu.Unlock()
			return c
		}
		delete(m.clients, language)
		m.mu.Unlock()
		go c.Shutdown()
	} else {
		m.mu.Unlock()
	}

	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	if c := m.clients[language]; c != nil && c.IsAlive() {
		m.mu.Unlock()
		return c
	}
	m.starting[language] = true
	m.mu.Unlock()

	c, err := m.spawn(language, rootDir)

	m.mu.Lock()
	m.starting[language] = false
	if err != nil {
		m.errors[language] = err.Error()
		c = nil
	} else {
		m.clients[language] = c
		m.roots[language] = rootDir
		delete(m.errors, language)
	}
	m.mu.Unlock()
	return c
}

func (m *LSPManager) RestartAsync(language, rootDir string) {
	m.mu.Lock()
	if m.restarting[language] {
		m.mu.Unlock()
		return
	}
	m.restarting[language] = true
	old := m.clients[language]
	delete(m.clients, language)
	delete(m.errors, language)
	m.mu.Unlock()

	go func() {
		m.startMu.Lock()
		defer m.startMu.Unlock()
		if old != nil {
			old.Shutdown()
		}
		m.mu.Lock()
		m.starting[language] = true
		m.mu.Unlock()
		c, err := m.spawn(language, rootDir)
		m.mu.Lock()
		m.starting[language] = false
		m.restarting[language] = false
		if err != nil {
			m.errors[language] = err.Error()
		} else {
			m.clients[language] = c
			m.roots[language] = rootDir
			delete(m.errors, language)
		}
		m.mu.Unlock()
	}()
}

func (m *LSPManager) StopAsync(language string) {
	m.mu.Lock()
	if m.stopping[language] {
		m.mu.Unlock()
		return
	}
	m.stopping[language] = true
	old := m.clients[language]
	delete(m.clients, language)
	delete(m.errors, language)
	m.mu.Unlock()
	go func() {
		if old != nil {
			old.Shutdown()
		}
		m.mu.Lock()
		m.stopping[language] = false
		m.mu.Unlock()
	}()
}

func (m *LSPManager) stopSync(language string) {
	m.mu.Lock()
	m.stopping[language] = true
	old := m.clients[language]
	delete(m.clients, language)
	delete(m.errors, language)
	m.mu.Unlock()
	if old != nil {
		old.Shutdown()
	}
	m.mu.Lock()
	m.stopping[language] = false
	m.mu.Unlock()
}

func (m *LSPManager) IsBusy(language string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.starting[language] || m.stopping[language] || m.restarting[language]
}

func (m *LSPManager) StatusSnapshot() []LSPServerStatus {
	m.mu.Lock()
	clients := make(map[string]*LSPClient, len(m.clients))
	for k, v := range m.clients {
		clients[k] = v
	}
	errorsCopy := make(map[string]string, len(m.errors))
	for k, v := range m.errors {
		errorsCopy[k] = v
	}
	roots := make(map[string]string, len(m.roots))
	for k, v := range m.roots {
		roots[k] = v
	}
	starting := make(map[string]bool, len(m.starting))
	for k, v := range m.starting {
		starting[k] = v
	}
	stopping := make(map[string]bool, len(m.stopping))
	for k, v := range m.stopping {
		stopping[k] = v
	}
	restarting := make(map[string]bool, len(m.restarting))
	for k, v := range m.restarting {
		restarting[k] = v
	}
	m.mu.Unlock()

	out := make([]LSPServerStatus, 0, len(lspSpecs)+4)
	seen := map[string]bool{}
	for _, sp := range lspSpecs {
		seen[sp.Language] = true
		path, cmd, args, ok := resolveLSPCommand(sp.Language)
		st := LSPServerStatus{
			Language:     sp.Language,
			Name:         sp.Name,
			Command:      cmd,
			Args:         args,
			ResolvedPath: path,
			Installed:    ok,
			Error:        errorsCopy[sp.Language],
			RootDir:      roots[sp.Language],
			InstallHint:  sp.InstallHint,
			Restarting:   restarting[sp.Language],
		}
		if c := clients[sp.Language]; c != nil && c.IsAlive() {
			st.Running = true
			st.PID = c.PID()
		}
		st.Busy = starting[sp.Language] || stopping[sp.Language] || restarting[sp.Language]
		out = append(out, st)
	}
	// Serveurs personnalisés (VSIX, npm, etc.) pour des langages hors spécifications.
	customLSPMu.Lock()
	ensureCustomLSPServersLocked()
	customCopy := make(map[string]CustomLSPServer, len(customLSPServers))
	for k, v := range customLSPServers {
		customCopy[k] = v
	}
	customLSPMu.Unlock()
	langs := make([]string, 0, len(customCopy))
	for l := range customCopy {
		if !seen[l] {
			langs = append(langs, l)
		}
	}
	sort.Strings(langs)
	for _, lang := range langs {
		custom := customCopy[lang]
		path, cmd, args, ok := resolveLSPCommand(lang)
		st := LSPServerStatus{
			Language:     lang,
			Name:         langName(lang),
			Command:      cmd,
			Args:         args,
			ResolvedPath: path,
			Installed:    ok,
			Error:        errorsCopy[lang],
			RootDir:      roots[lang],
			InstallHint:  "VSIX: " + custom.Source,
		}
		if c := clients[lang]; c != nil && c.IsAlive() {
			st.Running = true
			st.PID = c.PID()
		}
		st.Busy = starting[lang] || stopping[lang] || restarting[lang]
		out = append(out, st)
	}
	return out
}

func (m *LSPManager) ErrorFor(language string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.errors[language]
}

func (m *LSPManager) ErrorsSnapshot() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(m.errors))
	for k, v := range m.errors {
		out[k] = v
	}
	return out
}

func (m *LSPManager) ShutdownAll() {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	clients := make([]*LSPClient, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.clients = make(map[string]*LSPClient)
	m.errors = make(map[string]string)
	m.starting = make(map[string]bool)
	m.stopping = make(map[string]bool)
	m.restarting = make(map[string]bool)
	m.mu.Unlock()
	for _, c := range clients {
		c.Shutdown()
	}
}

func GetOrStartLSP(language, rootDir string) *LSPClient {
	return lspManager.getOrStart(language, rootDir)
}

func LSPErrorFor(language string) string {
	return lspManager.ErrorFor(language)
}

func LSPErrorsSnapshot() map[string]string {
	return lspManager.ErrorsSnapshot()
}

func ShutdownAllLSP() {
	lspManager.ShutdownAll()
}

// --- Utils ---

// lspDiagsChanged signale à la boucle principale de nouveaux diagnostics.
var lspDiagsChanged atomic.Bool

// normalizeURI gomme les différences d'encodage entre serveurs et éditeur.
func normalizeURI(uri string) string {
	if !strings.HasPrefix(uri, "file:") {
		return uri
	}
	return pathToURI(uriToPath(uri))
}

func pathToURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	return u.String()
}

func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return strings.TrimPrefix(uri, "file://")
	}
	return u.Path
}

func lspLangForPath(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".c", ".h":
		return "c"
	case ".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx":
		return "cpp"
	case ".rs":
		return "rust"
	case ".go":
		return "go"
	case ".zig", ".zon":
		return "zig"
	case ".py", ".pyw":
		return "python"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".sh", ".bash", ".zsh":
		return "bash"
	case ".rb":
		return "ruby"
	case ".lua":
		return "lua"
	case ".java":
		return "java"
	case ".json", ".jsonc":
		return "json"
	case ".css", ".scss", ".less":
		return "css"
	case ".html", ".htm":
		return "html"
	case ".yaml", ".yml":
		return "yaml"
	case ".xml", ".svg":
		return "xml"
	case ".md", ".markdown":
		return "markdown"
	case ".php":
		return "php"
	case ".cs":
		return "csharp"
	case ".kt", ".kts":
		return "kotlin"
	case ".swift":
		return "swift"
	case ".dart":
		return "dart"
	case ".gleam":
		return "gleam"
	}
	return ""
}

func lspLanguageForLang(lang string) string {
	switch lang {
	case "c":
		return "c"
	case "cpp":
		return "cpp"
	case "rust":
		return "rust"
	case "go":
		return "go"
	case "zig":
		return "zig"
	case "python":
		return "python"
	case "js":
		return "javascript"
	case "ts":
		return "typescript"
	case "shell":
		return "bash"
	case "ruby":
		return "ruby"
	case "lua":
		return "lua"
	case "java":
		return "java"
	case "json":
		return "json"
	case "css":
		return "css"
	case "html":
		return "html"
	case "yaml":
		return "yaml"
	case "xml":
		return "xml"
	case "markdown":
		return "markdown"
	case "php":
		return "php"
	case "csharp":
		return "csharp"
	case "kotlin":
		return "kotlin"
	case "swift":
		return "swift"
	case "dart":
		return "dart"
	case "gleam":
		return "gleam"
	}
	return ""
}

func rootDirForFile(path string) string {
	dir := filepath.Dir(path)
	markers := []string{
		"go.mod", "go.work", "Cargo.toml", "build.zig", "CMakeLists.txt", "compile_commands.json",
		"pyproject.toml", "setup.py", "requirements.txt", "package.json", "tsconfig.json",
		"pubspec.yaml", "gleam.toml", "Gemfile", "pom.xml", "build.gradle", "Package.swift", ".git",
	}
	cur := dir
	for i := 0; i < 8; i++ {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(cur, m)); err == nil {
				return cur
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dir
}
