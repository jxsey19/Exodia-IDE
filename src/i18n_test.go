package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSupportedUILanguages(t *testing.T) {
	want := []string{"fr", "en", "es", "pt", "it", "ru", "ar", "zh"}
	if len(supportedUILanguages) != len(want) {
		t.Fatalf("langues = %d, want %d", len(supportedUILanguages), len(want))
	}
	seen := map[string]bool{}
	for _, opt := range supportedUILanguages {
		seen[opt.Code] = true
		if opt.Name == "" {
			t.Errorf("nom vide pour %s", opt.Code)
		}
	}
	for _, code := range want {
		if !seen[code] {
			t.Errorf("langue manquante : %s", code)
		}
	}
}

func TestTranslationsNonEmpty(t *testing.T) {
	old := uiLanguage
	defer setUILanguage(old)
	keys := []string{
		"Open", "Cancel", "Settings", "Save", "Q: home menu   •   Esc: back",
		"Interface language", "Format on save", "No active LSP server for this file.",
	}
	for _, opt := range supportedUILanguages {
		setUILanguage(opt.Code)
		for _, key := range keys {
			if got := tr(stringsForLang(opt.Code, key), key); got == "" {
				t.Errorf("[%s] traduction vide pour %q", opt.Code, key)
			}
		}
		if opt.Code != "fr" && opt.Code != "en" {
			if _, ok := translations[opt.Code]; !ok {
				t.Errorf("dictionnaire manquant pour %s", opt.Code)
			}
			if got := tr("Ouvrir", "Open"); got == "" || got == "Open" {
				t.Errorf("[%s] « Open » non traduit (%q)", opt.Code, got)
			}
		}
	}
}

// stringsForLang renvoie une clé française plausible pour tester tr ; on
// utilise simplement la chaîne anglaise pour les langues hors fr/en.
func stringsForLang(code, english string) string {
	if code == "fr" {
		switch english {
		case "Open":
			return "Ouvrir"
		case "Cancel":
			return "Annuler"
		case "Settings":
			return "Paramètres"
		case "Save":
			return "Enregistrer"
		case "Q: home menu   •   Esc: back":
			return "Q : menu d'accueil   •   Échap : retour"
		case "Interface language":
			return "Langue de l'interface"
		case "Format on save":
			return "Formater à l'enregistrement"
		case "No active LSP server for this file.":
			return "Aucun serveur LSP actif pour ce fichier."
		}
	}
	return english
}

func TestNormalizeUILanguage(t *testing.T) {
	for _, code := range []string{"fr", "en", "es", "pt", "it", "ru", "ar", "zh"} {
		if normalizeUILanguage(code) != code {
			t.Errorf("normalizeUILanguage(%q) != %q", code, code)
		}
	}
	if normalizeUILanguage("de") != "fr" {
		t.Errorf("langue inconnue devrait retomber sur fr")
	}
}

func TestLoadSettingsUILanguage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "exodia", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"es", "pt", "it", "ru", "ar", "zh"} {
		if err := os.WriteFile(path, []byte("ui_language = \""+code+"\"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if got := loadSettings().UILanguage; got != code {
			t.Errorf("ui_language %q relu comme %q", code, got)
		}
	}
	if err := os.WriteFile(path, []byte("ui_language = \"en_US\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings().UILanguage; got != "en" {
		t.Errorf("en_US relu comme %q", got)
	}
}
