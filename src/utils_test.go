package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestURIRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fichier avec espaces.go")
	uri := pathToURI(path)
	if got := uriToPath(uri); got != path {
		t.Fatalf("uri=%q got=%q want=%q", uri, got, path)
	}
	if got := pathToURI(path); len(got) < 7 || got[:7] != "file://" {
		t.Fatalf("uri=%q", got)
	}
}

func TestLSPlangMapping(t *testing.T) {
	if lspLangForPath("main.go") != "go" {
		t.Fatal("go")
	}
	if lspLangForPath("app.ts") != "typescript" {
		t.Fatal("ts")
	}
	if lspLanguageForLang("rust") != "rust" {
		t.Fatal("rust")
	}
	if lspLanguageForLang("text") != "" {
		t.Fatal("text")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	s := Settings{
		FontSize:         20,
		TabWidth:         2,
		Autosave:         false,
		AutosaveInterval: 45,
		ThemeIndex:       2,
		UILanguage:       "en",
	}
	saveSettings(s)
	loaded := loadSettings()
	if loaded != s {
		t.Fatalf("got %+v want %+v", loaded, s)
	}
	if configPath() != filepath.Join(dir, "exodia", "config.toml") {
		t.Fatalf("path=%q", configPath())
	}
}

func TestFileTreeLazy(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0755)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("x"), 0644)
	ft := NewFileTree(dir)
	// Par défaut, les dossiers ne sont pas dépliés (pas de scan massif).
	if len(ft.entries) != 2 {
		t.Fatalf("entries=%+v", ft.entries)
	}
	if ft.entries[0].name != "sub" || !ft.entries[0].isDir {
		t.Fatalf("tri dossiers d'abord: %+v", ft.entries[0])
	}
	ft.ToggleDir(ft.entries[0].path)
	if len(ft.entries) != 4 {
		t.Fatalf("après expand entries=%+v", ft.entries)
	}
	if ft.entries[1].name != "deep" || !ft.entries[1].isDir || ft.entries[1].depth != 1 {
		t.Fatalf("entrée dépliée=%+v", ft.entries[1])
	}
	if ft.entries[2].name != "b.txt" || ft.entries[2].depth != 1 {
		t.Fatalf("entrée dépliée=%+v", ft.entries[2])
	}
	ft.ToggleDir(ft.entries[0].path)
	if len(ft.entries) != 2 {
		t.Fatalf("après collapse entries=%+v", ft.entries)
	}
}

func TestThemeContrast(t *testing.T) {
	for _, th := range Themes {
		c := contrastText(th.Accent)
		if c.R == th.Accent.R && c.G == th.Accent.G && c.B == th.Accent.B {
			t.Fatalf("thème %s: texte identique au fond", th.Name)
		}
	}
}
