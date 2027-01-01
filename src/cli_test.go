package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseCLIOpenPaths(t *testing.T) {
	opts, err := parseCLI([]string{"main.go", "--folder", "projet", "-f", "a.txt", "--line=42"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"main.go", "projet", "a.txt"}
	if !reflect.DeepEqual(opts.OpenPaths, want) {
		t.Fatalf("OpenPaths = %v, want %v", opts.OpenPaths, want)
	}
	if opts.Line != 42 {
		t.Fatalf("Line = %d, want 42", opts.Line)
	}
}

func TestParseCLILSPOptions(t *testing.T) {
	opts, err := parseCLI([]string{"--lsp-install", "go,rust", "python", "--vsix", "pub.ext", "--lang", "lua", "--server-arg", "--stdio"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opts.LSPInstall, []string{"go", "rust", "python"}) {
		t.Fatalf("LSPInstall = %v", opts.LSPInstall)
	}
	if opts.VSIXSource != "pub.ext" || opts.VSIXLang != "lua" {
		t.Fatalf("VSIX options = %+v", opts)
	}
	if !reflect.DeepEqual(opts.VSIXArgs, []string{"--stdio"}) {
		t.Fatalf("VSIXArgs = %v", opts.VSIXArgs)
	}
}

func TestParseCLIErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--inconnu"},
		{"--line", "0"},
		{"--file"},
		{"--lsp-install"},
		{"--vsix"},
	} {
		if _, err := parseCLI(args); err == nil {
			t.Errorf("parseCLI(%v) : erreur attendue", args)
		}
	}
}

func TestHandleCLIHelpAndVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	_, handled, code := handleCLI([]string{"--help"}, &out, &errBuf)
	if !handled || code != 0 {
		t.Fatalf("--help : handled=%v code=%d", handled, code)
	}
	if !strings.Contains(out.String(), "exodia --file main.go --line 42") {
		t.Fatalf("aide incomplète : %q", out.String())
	}
	out.Reset()
	_, handled, code = handleCLI([]string{"--version"}, &out, &errBuf)
	if !handled || code != 0 || !strings.Contains(out.String(), exodiaVersion) {
		t.Fatalf("--version : handled=%v code=%d out=%q", handled, code, out.String())
	}
}

func TestOpenPathsFromCLI(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("ligne1\nligne2\nligne3\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s := &AppState{}
	openPathsFromCLI(s, CLIOptions{OpenPaths: []string{dir, file + ":2"}})
	if s.fileTree == nil || s.fileTree.root != dir {
		t.Fatalf("dossier non ouvert : %+v", s.fileTree)
	}
	if len(s.tabs) != 1 {
		t.Fatalf("onglets = %d, want 1 (pas d'onglet vide en plus du fichier)", len(s.tabs))
	}
	ed := s.tabs[s.currentTab].editor
	if ed.path != file {
		t.Fatalf("fichier courant = %q, want %q", ed.path, file)
	}
	if ed.CursorLine() != 1 {
		t.Fatalf("ligne curseur = %d, want 1 (ligne 2)", ed.CursorLine())
	}
	for _, tab := range s.tabs {
		tab.editor.detachLSP()
	}
}

func TestSplitPathLine(t *testing.T) {
	cases := []struct {
		in   string
		path string
		line int
		ok   bool
	}{
		{"main.go:42", "main.go", 42, true},
		{"/tmp/a:b.go:7", "/tmp/a:b.go", 7, true},
		{"main.go", "", 0, false},
		{"main.go:abc", "", 0, false},
		{":12", "", 0, false},
	}
	for _, c := range cases {
		p, l, ok := splitPathLine(c.in)
		if p != c.path || l != c.line || ok != c.ok {
			t.Errorf("splitPathLine(%q) = (%q,%d,%v), want (%q,%d,%v)", c.in, p, l, ok, c.path, c.line, c.ok)
		}
	}
}
