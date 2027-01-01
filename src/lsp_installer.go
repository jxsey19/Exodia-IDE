package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- Configuration des serveurs LSP personnalisés / VSIX ----------

type CustomLSPServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Source  string   `json:"source,omitempty"`
}

type CustomLSPConfig struct {
	Servers map[string]CustomLSPServer `json:"servers"`
}

var (
	customLSPMu      sync.Mutex
	customLSPLoaded  bool
	customLSPServers = map[string]CustomLSPServer{}
)

func exodiaDataDir() string {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "exodia")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".local", "share", "exodia")
}

func lspInstallBinDir() string {
	return filepath.Join(exodiaDataDir(), "lsp", "bin")
}

func lspVSIXDir() string {
	return filepath.Join(exodiaDataDir(), "lsp", "vsix")
}

func lspNPMDir() string {
	return filepath.Join(exodiaDataDir(), "lsp", "npm")
}

func lspConfigPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "exodia", "lsp.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "exodia", "lsp.json")
}

func ensureCustomLSPServersLocked() {
	if customLSPLoaded {
		return
	}
	customLSPLoaded = true
	customLSPServers = map[string]CustomLSPServer{}
	data, err := os.ReadFile(lspConfigPath())
	if err != nil {
		return
	}
	var cfg CustomLSPConfig
	if err := json.Unmarshal(data, &cfg); err != nil || cfg.Servers == nil {
		return
	}
	customLSPServers = cfg.Servers
}

func reloadCustomLSPServers() {
	customLSPMu.Lock()
	defer customLSPMu.Unlock()
	customLSPLoaded = false
	ensureCustomLSPServersLocked()
}

func customLSPSnapshot() map[string]CustomLSPServer {
	customLSPMu.Lock()
	defer customLSPMu.Unlock()
	ensureCustomLSPServersLocked()
	out := make(map[string]CustomLSPServer, len(customLSPServers))
	for k, v := range customLSPServers {
		out[k] = v
	}
	return out
}

func lookupCustomLSP(language string) (CustomLSPServer, bool) {
	customLSPMu.Lock()
	defer customLSPMu.Unlock()
	ensureCustomLSPServersLocked()
	s, ok := customLSPServers[language]
	return s, ok
}

func saveCustomLSPServersLocked() error {
	path := lspConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	cfg := CustomLSPConfig{Servers: customLSPServers}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// registerCustomLSP enregistre un serveur LSP pour un langage dans lsp.json.
func registerCustomLSP(language, command string, args []string, source string) error {
	if language == "" {
		return fmt.Errorf("langage manquant")
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return fmt.Errorf("commande vide")
	}
	if p, err := exec.LookPath(command); err == nil {
		command = p
	}
	if abs, err := filepath.Abs(command); err == nil && filepath.IsAbs(command) {
		command = abs
	}
	customLSPMu.Lock()
	defer customLSPMu.Unlock()
	ensureCustomLSPServersLocked()
	customLSPServers[language] = CustomLSPServer{
		Command: command,
		Args:    append([]string(nil), args...),
		Source:  source,
	}
	return saveCustomLSPServersLocked()
}

func removeCustomLSP(language string) error {
	customLSPMu.Lock()
	defer customLSPMu.Unlock()
	ensureCustomLSPServersLocked()
	delete(customLSPServers, language)
	return saveCustomLSPServersLocked()
}

// ---------- Recettes d'installation de serveurs LSP ----------

var lspVSIXRecipes = map[string][]string{
	"lua":    {"sumneko.lua"},
	"java":   {"redhat.java"},
	"python": {"detachhead.basedpyright", "ms-python.vscode-pylance"},
	"cpp":    {"llvm-vs-code-extensions.vscode-clangd"},
	"c":      {"llvm-vs-code-extensions.vscode-clangd"},
	"zig":    {"ziglang.vscode-zig"},
}

func runInstallCommand(tool string, args []string, extraEnv []string, out io.Writer) error {
	bin, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("%s introuvable", tool)
	}
	if out != nil {
		fmt.Fprintf(out, "  $ %s %s\n", tool, strings.Join(args, " "))
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd.Run()
}

func installWithNPM(language string, packages []string, serverBin string, serverArgs []string, out io.Writer) error {
	if _, err := exec.LookPath("npm"); err != nil {
		return fmt.Errorf("npm introuvable")
	}
	prefix := lspNPMDir()
	if err := os.MkdirAll(prefix, 0755); err != nil {
		return err
	}
	args := append([]string{"install", "--prefix", prefix, "--no-audit", "--no-fund"}, packages...)
	if err := runInstallCommand("npm", args, nil, out); err != nil {
		return fmt.Errorf("npm install: %w", err)
	}
	serverPath := filepath.Join(prefix, "node_modules", ".bin", serverBin)
	if _, err := os.Stat(serverPath); err != nil {
		// Repli : certains paquets placent le script dans node_modules/<pkg>/...
		candidates := []string{
			filepath.Join(prefix, "node_modules", "pyright", "index.js"),
			filepath.Join(prefix, "node_modules", "pyright", "dist", "pyright-langserver.js"),
		}
		found := ""
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				found = c
				break
			}
		}
		if found == "" {
			return fmt.Errorf("serveur %s introuvable après installation", serverBin)
		}
		serverPath = found
	}
	command, finalArgs, err := buildServerLaunch(serverPath, serverArgs)
	if err != nil {
		return err
	}
	return registerCustomLSP(language, command, finalArgs, "npm:"+strings.Join(packages, ","))
}

func installWithGo(language, module, binary string, out io.Writer) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go introuvable")
	}
	binDir := lspInstallBinDir()
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}
	if err := runInstallCommand("go", []string{"install", module}, []string{"GOBIN=" + binDir}, out); err != nil {
		return fmt.Errorf("go install: %w", err)
	}
	binPath := filepath.Join(binDir, binary)
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	if _, err := os.Stat(binPath); err != nil {
		return fmt.Errorf("binaire %s introuvable dans %s", binary, binDir)
	}
	return registerCustomLSP(language, binPath, nil, "go:"+module)
}

func installRustAnalyzer(out io.Writer) error {
	if _, err := exec.LookPath("rustup"); err != nil {
		return fmt.Errorf("rustup introuvable")
	}
	if err := runInstallCommand("rustup", []string{"component", "add", "rust-analyzer"}, nil, out); err != nil {
		return fmt.Errorf("rustup: %w", err)
	}
	pathCmd := exec.Command("rustup", "which", "rust-analyzer")
	outBytes, err := pathCmd.Output()
	path := strings.TrimSpace(string(outBytes))
	if err != nil || path == "" {
		if p, e := exec.LookPath("rust-analyzer"); e == nil {
			path = p
		} else {
			return fmt.Errorf("rust-analyzer introuvable après installation")
		}
	}
	return registerCustomLSP("rust", path, nil, "rustup")
}

// InstallLanguageServer installe un serveur LSP pour un langage donné.
func InstallLanguageServer(language string, out io.Writer) error {
	language = strings.ToLower(strings.TrimSpace(language))
	switch language {
	case "ts":
		language = "typescript"
	case "js":
		language = "javascript"
	case "shell", "sh":
		language = "bash"
	}
	// Vérifie aussi les alias inverses dans les recettes/commandes.
	if _, cmd, _, ok := resolveLSPCommand(language); ok {
		if out != nil {
			fmt.Fprintf(out, "%s : déjà installé (%s)\n", language, cmd)
		}
		return nil
	}
	if out != nil {
		fmt.Fprintf(out, "Installation du serveur LSP pour %s…\n", language)
	}
	switch language {
	case "go":
		return installWithGo("go", "golang.org/x/tools/gopls@latest", "gopls", out)
	case "rust":
		return installRustAnalyzer(out)
	case "typescript", "javascript":
		return installWithNPM(language, []string{"typescript", "typescript-language-server"}, "typescript-language-server", []string{"--stdio"}, out)
	case "python":
		if err := installWithNPM("python", []string{"pyright"}, "pyright-langserver", []string{"--stdio"}, out); err == nil {
			return nil
		}
	case "bash":
		return installWithNPM("bash", []string{"bash-language-server"}, "bash-language-server", []string{"start"}, out)
	case "ruby":
		if _, err := exec.LookPath("gem"); err == nil {
			if err := runInstallCommand("gem", []string{"install", "--user-install", "solargraph"}, nil, out); err == nil {
				if p, e := exec.LookPath("solargraph"); e == nil {
					return registerCustomLSP("ruby", p, []string{"stdio"}, "gem:solargraph")
				}
			}
		}
	case "c", "cpp":
		if p, err := exec.LookPath("clangd"); err == nil {
			return registerCustomLSP(language, p, nil, "system")
		}
		return fmt.Errorf("clangd introuvable. Installez le paquet clang-tools (clangd) via votre gestionnaire de paquets.")
	case "zig":
		if p, err := exec.LookPath("zls"); err == nil {
			return registerCustomLSP("zig", p, nil, "system")
		}
	case "java":
		if p, err := exec.LookPath("jdtls"); err == nil {
			return registerCustomLSP("java", p, nil, "system")
		}
	case "lua":
		if p, err := exec.LookPath("lua-language-server"); err == nil {
			return registerCustomLSP("lua", p, nil, "system")
		}
	case "dart":
		if p, err := exec.LookPath("dart"); err == nil {
			return registerCustomLSP("dart", p, []string{"language-server", "--protocol=lsp"}, "system")
		}
		return fmt.Errorf("dart introuvable. Installez le SDK Dart (https://dart.dev/get-dart).")
	case "gleam":
		if p, err := exec.LookPath("gleam"); err == nil {
			return registerCustomLSP("gleam", p, []string{"lsp"}, "system")
		}
		return fmt.Errorf("gleam introuvable. Installez Gleam (https://gleam.run/getting-started/installing/).")
	}
	// Tentatives via extensions VS Code (.vsix) publiées sur Open VSX / Marketplace.
	if ids := lspVSIXRecipes[language]; len(ids) > 0 {
		var errs []string
		for _, id := range ids {
			if out != nil {
				fmt.Fprintf(out, "Tentative via VSIX %s…\n", id)
			}
			err := InstallVSIX(VSIXInstallOptions{Source: id, Language: language, Out: out})
			if err == nil {
				return nil
			}
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
		}
		if language == "python" {
			return fmt.Errorf("installation automatique impossible (%s). Installez black/ruff ou Python LSP via pipx.", strings.Join(errs, "; "))
		}
		return fmt.Errorf("installation automatique impossible (%s)", strings.Join(errs, "; "))
	}
	switch language {
	case "typescript", "javascript":
		return fmt.Errorf("npm est requis pour installer typescript-language-server")
	case "go":
		return fmt.Errorf("go est requis pour installer gopls")
	case "rust":
		return fmt.Errorf("rustup est requis pour installer rust-analyzer")
	case "python":
		return fmt.Errorf("installez python-lsp-server (pipx install python-lsp-server) ou pyright")
	default:
		return fmt.Errorf("aucune recette d'installation pour %s", language)
	}
}

func RunLSPInstaller(languages []string) error {
	seen := map[string]bool{}
	var errs []string
	for _, l := range languages {
		l = strings.TrimSpace(strings.ToLower(l))
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		if l == "all" {
			for _, sp := range lspSpecs {
				if seen[sp.Language] {
					continue
				}
				seen[sp.Language] = true
				if err := InstallLanguageServer(sp.Language, os.Stdout); err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", sp.Language, err))
				}
			}
			continue
		}
		if err := InstallLanguageServer(l, os.Stdout); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", l, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("certaines installations ont échoué:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

// ---------- Installation via extensions VSIX de VS Code ----------

type VSIXInstallOptions struct {
	Source     string // fichier .vsix, URL, ou publisher.name[@version]
	Language   string
	ServerPath string
	ServerArgs []string
	Out        io.Writer
}

type vsixPackageJSON struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"displayName"`
	Publisher   string          `json:"publisher"`
	Version     string          `json:"version"`
	Bin         json.RawMessage `json:"bin"`
	Contributes struct {
		Languages []struct {
			ID      string   `json:"id"`
			Aliases []string `json:"aliases"`
		} `json:"languages"`
	} `json:"contributes"`
}

func parseVSIXIdentifier(src string) (publisher, name, version string, ok bool) {
	id := src
	if at := strings.LastIndex(id, "@"); at > 0 {
		version = id[at+1:]
		id = id[:at]
	}
	parts := strings.SplitN(id, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", false
	}
	return parts[0], parts[1], version, true
}

func fetchOpenVSXDownload(publisher, name, version string) (string, string, error) {
	url := fmt.Sprintf("https://open-vsx.org/api/%s/%s", publisher, name)
	if version != "" {
		url += "/" + version
	}
	client := &http.Client{Timeout: 25 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Exodia-IDE/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("Open VSX HTTP %d", resp.StatusCode)
	}
	var meta struct {
		Version string `json:"version"`
		Files   struct {
			Download string `json:"download"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return "", "", err
	}
	if meta.Files.Download == "" {
		return "", "", fmt.Errorf("URL de téléchargement absente pour %s.%s", publisher, name)
	}
	ver := meta.Version
	if ver == "" {
		ver = version
	}
	return meta.Files.Download, ver, nil
}

func fetchMarketplaceDownload(publisher, name string) (string, string, error) {
	query := map[string]interface{}{
		"filters": []map[string]interface{}{{
			"criteria":   []map[string]interface{}{{"filterType": 7, "value": publisher + "." + name}},
			"pageSize":   1,
			"pageNumber": 1,
		}},
		"flags": 914,
	}
	body, _ := json.Marshal(query)
	client := &http.Client{Timeout: 25 * time.Second}
	req, err := http.NewRequest(http.MethodPost,
		"https://marketplace.visualstudio.com/_apis/public/gallery/extensionquery", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/json;api-version=3.0-preview.1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Exodia-IDE/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("Marketplace HTTP %d", resp.StatusCode)
	}
	var result struct {
		Results []struct {
			Extensions []struct {
				Versions []struct {
					Version string `json:"version"`
					Files   []struct {
						AssetType string `json:"assetType"`
						Source    string `json:"source"`
					} `json:"files"`
				} `json:"versions"`
			} `json:"extensions"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", "", err
	}
	if len(result.Results) == 0 || len(result.Results[0].Extensions) == 0 || len(result.Results[0].Extensions[0].Versions) == 0 {
		return "", "", fmt.Errorf("extension %s.%s introuvable", publisher, name)
	}
	v := result.Results[0].Extensions[0].Versions[0]
	for _, f := range v.Files {
		if strings.Contains(strings.ToLower(f.AssetType), "vsixpackage") || strings.HasSuffix(strings.ToLower(f.Source), ".vsix") {
			return f.Source, v.Version, nil
		}
	}
	return "", "", fmt.Errorf("paquet VSIX introuvable pour %s.%s", publisher, name)
}

func downloadToFile(url, dest string) error {
	client := &http.Client{Timeout: 120 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Exodia-IDE/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("téléchargement HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func extractVSIX(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("VSIX invalide: %w", err)
	}
	defer r.Close()
	cleanDest := filepath.Clean(dest)
	for _, f := range r.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.TrimPrefix(name, "extension/")
		if name == "" || name == "." || strings.HasSuffix(name, "/") {
			continue
		}
		rel := filepath.Clean(filepath.FromSlash(name))
		if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			continue
		}
		target := filepath.Join(cleanDest, rel)
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			continue
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		// Ignore les liens symboliques pour éviter toute sortie du dossier.
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func mapVSCodeLanguage(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	switch id {
	case "go":
		return "go"
	case "rust":
		return "rust"
	case "c":
		return "c"
	case "cpp", "c++":
		return "cpp"
	case "python":
		return "python"
	case "javascript", "javascriptreact":
		return "javascript"
	case "typescript", "typescriptreact":
		return "typescript"
	case "shellscript", "shell", "bash":
		return "bash"
	case "lua":
		return "lua"
	case "java":
		return "java"
	case "zig":
		return "zig"
	case "ruby":
		return "ruby"
	case "php":
		return "php"
	case "json", "jsonc":
		return "json"
	case "css", "scss", "less":
		return "css"
	case "html":
		return "html"
	case "yaml":
		return "yaml"
	case "xml":
		return "xml"
	case "markdown":
		return "markdown"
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

func inferVSIXLanguage(pkg *vsixPackageJSON, source string) string {
	for _, l := range pkg.Contributes.Languages {
		if mapped := mapVSCodeLanguage(l.ID); mapped != "" {
			return mapped
		}
	}
	text := strings.ToLower(pkg.Name + " " + pkg.DisplayName + " " + source)
	for _, pair := range []struct{ needle, lang string }{
		{"golang", "go"}, {"rust", "rust"}, {"clangd", "cpp"}, {"cpp", "cpp"}, {"python", "python"},
		{"pyright", "python"}, {"pylsp", "python"}, {"typescript", "typescript"},
		{"javascript", "javascript"}, {"lua", "lua"}, {"java", "java"}, {"zig", "zig"},
		{"ruby", "ruby"}, {"bash", "bash"}, {"shell", "bash"}, {"php", "php"},
		{"dart", "dart"}, {"gleam", "gleam"},
	} {
		if strings.Contains(text, pair.needle) {
			return pair.lang
		}
	}
	return ""
}

func knownServerNames() map[string]bool {
	names := []string{
		"gopls", "rust-analyzer", "clangd", "pyright-langserver", "basedpyright-langserver",
		"pylsp", "typescript-language-server", "tsserver", "lua-language-server", "zls",
		"jdtls", "bash-language-server", "solargraph", "sourcekit-lsp", "intelephense",
		"vscode-json-language-server", "vscode-css-language-server", "vscode-html-language-server",
		"yaml-language-server", "tailwindcss-language-server", "marksman", "terraform-ls",
		"ruff", "pyright-langserver.js", "basedpyright-langserver.js", "typescript-language-server.js",
		"dart", "gleam",
	}
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func parseBinField(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var single string
	if json.Unmarshal(raw, &single) == nil && single != "" {
		return []string{single}
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) == nil {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]string, 0, len(m))
		for _, k := range keys {
			out = append(out, m[k])
		}
		return out
	}
	return nil
}

func detectVSIXServer(root string, pkg *vsixPackageJSON, language string) (string, error) {
	// 1. Champs "bin" du package.json s'il s'agit d'un serveur npm.
	for _, rel := range parseBinField(pkg.Bin) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		base := strings.ToLower(filepath.Base(p))
		if _, err := os.Stat(p); err == nil {
			if strings.Contains(base, "server") || strings.Contains(base, "lang") {
				return p, nil
			}
		}
	}
	// 2. Recherche dans l'arborescence de l'extension.
	known := knownServerNames()
	var candidates []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".git" || name == ".github" || name == ".vscode-test" {
				return filepath.SkipDir
			}
			return nil
		}
		base := info.Name()
		lower := strings.ToLower(base)
		match := known[lower]
		if !match && strings.HasPrefix(lower, "rust-analyzer") && !strings.HasSuffix(lower, ".js") {
			match = true
		}
		if !match && (strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".mjs") || strings.HasSuffix(lower, ".cjs")) {
			slashPath := strings.ToLower(filepath.ToSlash(path))
			if (strings.Contains(lower, "langserver") || strings.Contains(lower, "language-server")) &&
				(strings.Contains(slashPath, "server") || strings.Contains(slashPath, "lib") || strings.Contains(slashPath, "out")) {
				match = true
			}
		}
		if match {
			candidates = append(candidates, path)
		}
		return nil
	})
	if len(candidates) == 0 {
		return "", fmt.Errorf("aucun serveur détecté dans l'extension ; utilisez --server <chemin relatif dans l'extension>")
	}
	// Préfère les binaires natifs exécutables, puis les scripts.
	sort.SliceStable(candidates, func(i, j int) bool {
		fi, _ := os.Stat(candidates[i])
		fj, _ := os.Stat(candidates[j])
		ei := fi != nil && fi.Mode()&0111 != 0
		ej := fj != nil && fj.Mode()&0111 != 0
		if ei != ej {
			return ei
		}
		di := strings.Count(filepath.ToSlash(candidates[i]), "/")
		dj := strings.Count(filepath.ToSlash(candidates[j]), "/")
		if di != dj {
			return di < dj
		}
		return candidates[i] < candidates[j]
	})
	return candidates[0], nil
}

func buildServerLaunch(serverPath string, extraArgs []string) (string, []string, error) {
	info, err := os.Stat(serverPath)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("%s est un dossier, pas un exécutable", serverPath)
	}
	lower := strings.ToLower(filepath.Base(serverPath))
	args := make([]string, 0, 2+len(extraArgs))
	command := serverPath
	if strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".mjs") || strings.HasSuffix(lower, ".cjs") {
		node, err := exec.LookPath("node")
		if err != nil {
			return "", nil, fmt.Errorf("node est requis pour lancer %s", filepath.Base(serverPath))
		}
		command = node
		args = append(args, serverPath)
	}
	if extraArgs == nil || len(extraArgs) == 0 {
		lowerPath := strings.ToLower(filepath.ToSlash(serverPath))
		switch {
		case strings.Contains(lower, "bash-language-server"):
			args = append(args, "start")
		case strings.Contains(lower, "typescript-language-server"):
			args = append(args, "--stdio")
		case strings.Contains(lower, "pyright-langserver") || strings.Contains(lower, "basedpyright-langserver"):
			args = append(args, "--stdio")
		case strings.Contains(lower, "yaml-language-server"):
			args = append(args, "--stdio")
		case strings.Contains(lower, "vscode-") && strings.Contains(lower, "language-server"):
			args = append(args, "--stdio")
		case strings.Contains(lower, "solargraph"):
			args = append(args, "stdio")
		case strings.Contains(lower, "ruff") || strings.Contains(lowerPath, "/ruff"):
			args = append(args, "server")
		}
	} else {
		args = append(args, extraArgs...)
	}
	// Certains binaires n'ont pas le bit exécutable après extraction.
	if command == serverPath {
		_ = os.Chmod(serverPath, info.Mode().Perm()|0755)
	}
	return command, args, nil
}

func InstallVSIX(opts VSIXInstallOptions) error {
	out := opts.Out
	source := strings.TrimSpace(opts.Source)
	if source == "" {
		return fmt.Errorf("source VSIX vide")
	}
	var zipPath string
	var cleanup func()
	var sourceID, version string
	if st, err := os.Stat(source); err == nil && !st.IsDir() {
		zipPath = source
	} else if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		tmp, err := os.CreateTemp("", "exodia-*.vsix")
		if err != nil {
			return err
		}
		tmp.Close()
		zipPath = tmp.Name()
		cleanup = func() { _ = os.Remove(zipPath) }
		if out != nil {
			fmt.Fprintf(out, "Téléchargement de %s…\n", source)
		}
		if err := downloadToFile(source, zipPath); err != nil {
			cleanup()
			return err
		}
	} else {
		publisher, name, wantVersion, ok := parseVSIXIdentifier(source)
		if !ok {
			return fmt.Errorf("source invalide : indiquez un fichier .vsix, une URL ou publisher.extension")
		}
		sourceID = publisher + "." + name
		url, ver, err := fetchOpenVSXDownload(publisher, name, wantVersion)
		if err != nil {
			url, ver, err = fetchMarketplaceDownload(publisher, name)
			if err != nil {
				return fmt.Errorf("téléchargement de %s impossible : %v", sourceID, err)
			}
		}
		version = ver
		tmp, err := os.CreateTemp("", "exodia-*.vsix")
		if err != nil {
			return err
		}
		tmp.Close()
		zipPath = tmp.Name()
		cleanup = func() { _ = os.Remove(zipPath) }
		if out != nil {
			fmt.Fprintf(out, "Téléchargement de %s %s…\n", sourceID, version)
		}
		if err := downloadToFile(url, zipPath); err != nil {
			cleanup()
			return err
		}
	}
	if cleanup != nil {
		defer cleanup()
	}

	root := lspVSIXDir()
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(root, ".extract-")
	if err != nil {
		return err
	}
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()
	if out != nil {
		fmt.Fprintln(out, "Extraction de l'extension…")
	}
	if err := extractVSIX(zipPath, tmpDir); err != nil {
		return err
	}
	pkgPath := filepath.Join(tmpDir, "package.json")
	pkgData, err := os.ReadFile(pkgPath)
	if err != nil {
		return fmt.Errorf("package.json introuvable dans l'extension VSIX")
	}
	var pkg vsixPackageJSON
	if err := json.Unmarshal(pkgData, &pkg); err != nil {
		return fmt.Errorf("package.json invalide : %w", err)
	}
	if pkg.Version == "" {
		pkg.Version = "0.0.0"
	}
	id := sourceID
	if pkg.Publisher != "" && pkg.Name != "" {
		id = pkg.Publisher + "." + pkg.Name
	} else if id == "" {
		id = pkg.Name
	}
	if version == "" {
		version = pkg.Version
	}
	safeID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id+"-"+version)
	finalDir := filepath.Join(root, safeID)
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(tmpDir, finalDir); err != nil {
		return err
	}
	keepTmp = true // tmpDir a été déplacé ; ne pas supprimer finalDir

	language := mapVSCodeLanguage(opts.Language)
	if language == "" {
		language = inferVSIXLanguage(&pkg, id)
	}
	if language == "" {
		return fmt.Errorf("langage non détecté pour %s ; précisez --lang <langage>", id)
	}
	var serverPath string
	if opts.ServerPath != "" {
		if filepath.IsAbs(opts.ServerPath) {
			serverPath = opts.ServerPath
		} else {
			serverPath = filepath.Join(finalDir, filepath.FromSlash(opts.ServerPath))
		}
		if _, err := os.Stat(serverPath); err != nil {
			return fmt.Errorf("--server %s introuvable dans l'extension", opts.ServerPath)
		}
	} else {
		serverPath, err = detectVSIXServer(finalDir, &pkg, language)
		if err != nil {
			return err
		}
	}
	command, args, err := buildServerLaunch(serverPath, opts.ServerArgs)
	if err != nil {
		return err
	}
	if err := registerCustomLSP(language, command, args, fmt.Sprintf("vsix:%s@%s", id, version)); err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintf(out, "Installé : %s %s (%s)\n  langage : %s\n  serveur : %s %s\n  config  : %s\n",
			id, version, finalDir, language, command, strings.Join(args, " "), lspConfigPath())
	}
	return nil
}

// ---------- Installation asynchrone depuis l'interface ----------

type lspInstallResult struct {
	language string
	source   string
	log      string
	err      error
}

func logTail(log string, maxLines int) string {
	log = strings.TrimSpace(log)
	if log == "" {
		return ""
	}
	lines := strings.Split(log, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > 1200 {
		out = out[len(out)-1200:]
	}
	return out
}

func (s *AppState) startLSPInstall(language string) {
	if language == "" {
		return
	}
	if s.lspInstallCh != nil {
		s.alert(tr("Installation LSP", "LSP installation"),
			tr("Une installation est déjà en cours.", "An installation is already in progress."))
		return
	}
	if _, _, _, ok := resolveLSPCommand(language); ok {
		return
	}
	ch := make(chan lspInstallResult, 1)
	s.lspInstallCh = ch
	s.lspInstalling = language
	s.lspInstallLog = ""
	go func() {
		var buf bytes.Buffer
		err := InstallLanguageServer(language, &buf)
		ch <- lspInstallResult{language: language, log: buf.String(), err: err}
	}()
}

func (s *AppState) startVSIXImport(source string) {
	source = strings.TrimSpace(source)
	if source == "" {
		return
	}
	if s.lspInstallCh != nil {
		s.alert(tr("Installation LSP", "LSP installation"),
			tr("Une installation est déjà en cours.", "An installation is already in progress."))
		return
	}
	ch := make(chan lspInstallResult, 1)
	s.lspInstallCh = ch
	s.lspInstalling = "VSIX"
	s.lspInstallLog = ""
	before := customLSPSnapshot()
	go func() {
		var buf bytes.Buffer
		err := InstallVSIX(VSIXInstallOptions{Source: source, Out: &buf})
		lang := ""
		if err == nil {
			reloadCustomLSPServers()
			after := customLSPSnapshot()
			for l, v := range after {
				b, ok := before[l]
				if !ok || b.Command != v.Command || b.Source != v.Source || strings.Join(b.Args, "\x00") != strings.Join(v.Args, "\x00") {
					lang = l
					break
				}
			}
		}
		ch <- lspInstallResult{language: lang, source: source, log: buf.String(), err: err}
	}()
}

func (s *AppState) pollLSPInstall() {
	if s.lspInstallCh == nil {
		return
	}
	select {
	case res := <-s.lspInstallCh:
		s.lspInstallCh = nil
		s.lspInstalling = ""
		s.lspInstallLog = res.log
		reloadCustomLSPServers()
		if res.err != nil {
			msg := res.err.Error()
			if tail := logTail(res.log, 8); tail != "" {
				msg += "\n\n" + tail
			}
			s.alert(tr("Installation LSP", "LSP installation"), msg)
			return
		}
		if res.language != "" {
			for _, tab := range s.tabs {
				ed := tab.editor
				if ed == nil || ed.path == "" || ed.hasLSP() {
					continue
				}
				if ed.lspLanguageID() == res.language {
					ed.AttachLSP(rootDirForFile(ed.path))
				}
			}
		}
		var msg string
		if res.source != "" {
			msg = fmt.Sprintf(tr("Extension VSIX installée pour %s.", "VSIX extension installed for %s."), langName(res.language))
		} else {
			msg = fmt.Sprintf(tr("Serveur LSP installé pour %s.", "LSP server installed for %s."), langName(res.language))
		}
		if tail := logTail(res.log, 5); tail != "" {
			msg += "\n\n" + tail
		}
		s.alert(tr("Installation LSP", "LSP installation"), msg)
	default:
	}
}
