package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseVSIXIdentifier(t *testing.T) {
	pub, name, ver, ok := parseVSIXIdentifier("sumneko.lua@3.10.0")
	if !ok || pub != "sumneko" || name != "lua" || ver != "3.10.0" {
		t.Fatalf("got %q %q %q %v", pub, name, ver, ok)
	}
	pub, name, ver, ok = parseVSIXIdentifier("ms-python.python")
	if !ok || pub != "ms-python" || name != "python" || ver != "" {
		t.Fatalf("got %q %q %q %v", pub, name, ver, ok)
	}
	if _, _, _, ok := parseVSIXIdentifier("invalid"); ok {
		t.Fatal("identifiant invalide accepté")
	}
}

func makeTestVSIX(t *testing.T, path string, entries map[string]string, modes map[string]os.FileMode) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if mode, ok := modes[name]; ok {
			h.SetMode(mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExtractVSIXSafety(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "ext.vsix")
	makeTestVSIX(t, zipPath, map[string]string{
		"extension/package.json":     `{"name":"demo"}`,
		"extension/../../evil.txt":   "evil",
		"extension/server/server.sh": "#!/bin/sh\n",
	}, map[string]os.FileMode{
		"extension/server/server.sh": 0755,
	})
	dest := filepath.Join(dir, "out")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := extractVSIX(zipPath, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "package.json")); err != nil {
		t.Fatalf("package.json non extrait : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Fatal("fichier hors du dossier d'extraction créé")
	}
	info, err := os.Stat(filepath.Join(dest, "server", "server.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0111 == 0 {
		t.Fatal("bit exécutable perdu à l'extraction")
	}
}

func TestInstallVSIXLocalAndRegister(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("HOME", tmp)
	oldLang := uiLanguage
	defer func() {
		setUILanguage(oldLang)
		reloadCustomLSPServers()
	}()

	zipPath := filepath.Join(tmp, "clangd-demo.vsix")
	pkg := `{
		"name": "clangd-demo",
		"displayName": "Clangd Demo",
		"publisher": "test",
		"version": "1.2.3",
		"contributes": {"languages": [{"id": "c"}]}
	}`
	script := "#!/bin/sh\nexit 0\n"
	makeTestVSIX(t, zipPath, map[string]string{
		"extension/package.json": pkg,
		"extension/bin/clangd":   script,
		"extension/README.md":    "demo",
	}, map[string]os.FileMode{
		"extension/bin/clangd": 0755,
	})

	if err := InstallVSIX(VSIXInstallOptions{Source: zipPath}); err != nil {
		t.Fatal(err)
	}
	cfg, ok := lookupCustomLSP("c")
	if !ok {
		t.Fatal("serveur LSP non enregistré pour c")
	}
	if !strings.HasSuffix(cfg.Command, filepath.Join("bin", "clangd")) {
		t.Fatalf("commande inattendue : %q", cfg.Command)
	}
	if !strings.HasPrefix(cfg.Source, "vsix:test.clangd-demo@1.2.3") {
		t.Fatalf("source inattendue : %q", cfg.Source)
	}
	if _, err := os.Stat(cfg.Command); err != nil {
		t.Fatalf("binaire extrait absent : %v", err)
	}
	data, err := os.ReadFile(lspConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	var disk CustomLSPConfig
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Servers["c"].Command != cfg.Command {
		t.Fatalf("lsp.json = %+v", disk)
	}
}

func TestStartVSIXImportFromUI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("HOME", tmp)
	oldLang := uiLanguage
	defer func() {
		setUILanguage(oldLang)
		reloadCustomLSPServers()
	}()

	zipPath := filepath.Join(tmp, "ui-demo.vsix")
	pkg := `{"name":"ui-demo","publisher":"test","version":"0.2.0","contributes":{"languages":[{"id":"lua"}]}}`
	makeTestVSIX(t, zipPath, map[string]string{
		"extension/package.json":            pkg,
		"extension/bin/lua-language-server": "#!/bin/sh\nexit 0\n",
	}, map[string]os.FileMode{
		"extension/bin/lua-language-server": 0755,
	})

	s := &AppState{}
	s.startVSIXImport(zipPath)
	deadline := time.Now().Add(5 * time.Second)
	for s.lspInstallCh != nil && time.Now().Before(deadline) {
		s.pollLSPInstall()
		time.Sleep(10 * time.Millisecond)
	}
	if s.lspInstallCh != nil {
		t.Fatal("import VSIX non terminé")
	}
	if s.confirm == nil {
		t.Fatal("aucune confirmation affichée après l'import")
	}
	if _, ok := lookupCustomLSP("lua"); !ok {
		t.Fatal("serveur lua non enregistré après import UI")
	}
	if s.lspInstalling != "" {
		t.Fatalf("état d'installation non réinitialisé : %q", s.lspInstalling)
	}
}

func TestDetectVSIXServerAndLanguageInference(t *testing.T) {
	root := t.TempDir()
	server := filepath.Join(root, "server", "lua-language-server")
	if err := os.MkdirAll(filepath.Dir(server), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(server, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	pkg := &vsixPackageJSON{
		Name: "demo-lua",
		Contributes: struct {
			Languages []struct {
				ID      string   `json:"id"`
				Aliases []string `json:"aliases"`
			} `json:"languages"`
		}{},
	}
	pkg.Contributes.Languages = append(pkg.Contributes.Languages, struct {
		ID      string   `json:"id"`
		Aliases []string `json:"aliases"`
	}{ID: "lua"})
	found, err := detectVSIXServer(root, pkg, "lua")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(found) != filepath.Clean(server) {
		t.Fatalf("serveur détecté = %q, want %q", found, server)
	}
	if lang := inferVSIXLanguage(pkg, "test.demo-lua"); lang != "lua" {
		t.Fatalf("langage inféré = %q", lang)
	}
}
