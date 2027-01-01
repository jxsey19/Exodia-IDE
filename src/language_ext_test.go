package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLanguageExtensionCanonical(t *testing.T) {
	cases := map[string]string{
		"":           ".txt",
		"text":       ".txt",
		"go":         ".go",
		"python":     ".py",
		"dart":       ".dart",
		"gleam":      ".gleam",
		"c":          ".c",
		"cpp":        ".cpp",
		"js":         ".js",
		"html":       ".html",
		"json":       ".json",
		"markdown":   ".md",
		"dockerfile": ".dockerfile",
	}
	for lang, want := range cases {
		if got := languageExtension(lang); got != want {
			t.Errorf("languageExtension(%q) = %q, want %q", lang, got, want)
		}
	}
	if got := detectLang("projet.dockerfile"); got != "dockerfile" {
		t.Errorf("detectLang(projet.dockerfile) = %q", got)
	}
}

func TestApplyLanguageChoiceUntitledUpdatesLabelImmediately(t *testing.T) {
	ed := NewEditor()
	tab := &Tab{editor: ed, label: "untitled-1.txt"}
	s := &AppState{tabs: []*Tab{tab}, currentTab: 0}

	s.applyLanguageChoice("go")
	if tab.label != "untitled-1.go" {
		t.Fatalf("libellé après Go = %q, want untitled-1.go", tab.label)
	}
	if ed.path != "" || !ed.isUntitled {
		t.Fatalf("un fichier non enregistré ne doit pas devenir un chemin réel : path=%q untitled=%v", ed.path, ed.isUntitled)
	}
	if ed.Language() != "go" || ed.LanguageName() != "Go" {
		t.Fatalf("langue = %q (%q)", ed.Language(), ed.LanguageName())
	}
	s.startSaveAs(ed)
	if s.inputMode != "save" || s.inputBuffer != "untitled-1.go" {
		t.Fatalf("Enregistrer sous propose %q (mode %q)", s.inputBuffer, s.inputMode)
	}

	s.applyLanguageChoice("text")
	if tab.label != "untitled-1.txt" || ed.Language() != "text" {
		t.Fatalf("retour texte = label %q langue %q", tab.label, ed.Language())
	}
	s.applyLanguageChoice("dart")
	if tab.label != "untitled-1.dart" || ed.Language() != "dart" {
		t.Fatalf("Dart = label %q langue %q", tab.label, ed.Language())
	}
	s.applyLanguageChoice("")
	if tab.label != "untitled-1.txt" {
		t.Fatalf("Auto sur un fichier non enregistré : label %q", tab.label)
	}
}

func TestApplyLanguageChoiceRenamesSavedFileImmediately(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(oldPath, []byte("bonjour"), 0644); err != nil {
		t.Fatal(err)
	}
	ed := NewEditor()
	if err := ed.OpenFile(oldPath); err != nil {
		t.Fatal(err)
	}
	ed.InsertText(" monde")
	tab := &Tab{editor: ed, label: filepath.Base(oldPath)}
	s := &AppState{tabs: []*Tab{tab}, currentTab: 0}

	s.applyLanguageChoice("markdown")
	if s.confirm != nil {
		t.Fatalf("alerte inattendue : %+v", s.confirm)
	}
	newPath := filepath.Join(dir, "notes.md")
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("l'ancien fichier existe toujours : %v", err)
	}
	content, err := os.ReadFile(newPath)
	if err != nil || string(content) != "bonjour" {
		t.Fatalf("nouveau fichier %q contenu=%q err=%v", newPath, content, err)
	}
	if ed.path != newPath || tab.label != "notes.md" {
		t.Fatalf("chemin=%q label=%q", ed.path, tab.label)
	}
	if ed.Language() != "markdown" {
		t.Fatalf("langue=%q", ed.Language())
	}
	if !ed.modified {
		t.Fatal("l'état modifié ne doit pas être perdu par le renommage")
	}

	// Sélectionner Auto conserve le chemin et l'extension actuels.
	s.applyLanguageChoice("")
	if ed.path != newPath || tab.label != "notes.md" {
		t.Fatalf("Auto a modifié le fichier : path=%q label=%q", ed.path, tab.label)
	}
	if ed.Language() != "markdown" {
		t.Fatalf("Auto sur notes.md : langue=%q", ed.Language())
	}
}

func TestApplyLanguageChoiceRenameConflictKeepsOldFile(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "main.txt")
	newPath := filepath.Join(dir, "main.md")
	if err := os.WriteFile(oldPath, []byte("ancien"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("existant"), 0644); err != nil {
		t.Fatal(err)
	}
	ed := NewEditor()
	if err := ed.OpenFile(oldPath); err != nil {
		t.Fatal(err)
	}
	tab := &Tab{editor: ed, label: "main.txt"}
	s := &AppState{tabs: []*Tab{tab}, currentTab: 0}

	s.applyLanguageChoice("markdown")
	if s.confirm == nil {
		t.Fatal("une alerte devrait signaler le conflit de renommage")
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("l'ancien fichier doit rester : %v", err)
	}
	content, err := os.ReadFile(newPath)
	if err != nil || string(content) != "existant" {
		t.Fatalf("le fichier existant a été écrasé : %q %v", content, err)
	}
	if ed.path != oldPath || tab.label != "main.txt" {
		t.Fatalf("chemin=%q label=%q", ed.path, tab.label)
	}
	if ed.Language() != "" {
		t.Fatalf("la langue ne doit pas changer en cas d'échec : %q", ed.Language())
	}
}

func TestEmbeddedLogoDecodes(t *testing.T) {
	img, err := decodeLogoImage()
	if err != nil {
		t.Fatalf("décodage du logo embarqué : %v", err)
	}
	b := img.Bounds()
	if b.Dx() < 64 || b.Dy() < 64 {
		t.Fatalf("logo trop petit : %v", b)
	}
	hasOpaque := false
	for y := b.Min.Y; y < b.Max.Y && !hasOpaque; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0 {
				hasOpaque = true
				break
			}
		}
	}
	if !hasOpaque {
		t.Fatal("le logo embarqué semble entièrement transparent")
	}
	s := &AppState{logoW: int32(b.Dx()), logoH: int32(b.Dy())}
	w, h := s.logoDrawSize(64)
	if h != 64 || w <= 0 {
		t.Fatalf("dimensions logo = %dx%d", w, h)
	}
	if w*h > 0 && (w < 40 || w > 90) {
		t.Fatalf("proportions du logo inattendues : %dx%d", w, h)
	}
}

func TestConfirmDialogWithLogoStaysInsideModal(t *testing.T) {
	d := &ConfirmDialog{
		title:    "Quitter",
		message:  "3 fichier(s) contiennent des modifications non enregistrées.",
		showLogo: true,
		buttons: []ConfirmButton{
			{label: "Tout enregistrer et quitter", action: "quit_save_all"},
			{label: "Quitter sans enregistrer", action: "quit_discard"},
			{label: "Annuler", action: "cancel"},
		},
	}
	for _, win := range []struct{ w, h int32 }{{1280, 800}, {700, 500}, {400, 420}, {260, 380}} {
		s := &AppState{lineH: 22, logoW: 462, logoH: 512}
		layout := layoutConfirmDialog(s, d, win.w, win.h)
		m := layout.modal
		if m.X < 0 || m.Y < 0 || m.X+m.W > win.w || m.Y+m.H > win.h {
			t.Fatalf("%dx%d : modal hors fenêtre %+v", win.w, win.h, m)
		}
		if layout.logoW <= 0 || layout.logoH <= 0 {
			t.Fatalf("%dx%d : logo attendu dans le dialogue", win.w, win.h)
		}
		if layout.titleX <= m.X || layout.titleX >= m.X+m.W {
			t.Fatalf("%dx%d : titre hors modal titleX=%d modal=%+v", win.w, win.h, layout.titleX, m)
		}
		for i, br := range layout.btnRects {
			if br.X < m.X || br.Y < m.Y || br.X+br.W > m.X+m.W || br.Y+br.H > m.Y+m.H {
				t.Fatalf("%dx%d : bouton %d déborde %+v / %+v", win.w, win.h, i, m, br)
			}
			for j := 0; j < i; j++ {
				if rectsOverlap(br, layout.btnRects[j]) {
					t.Fatalf("%dx%d : boutons %d et %d se chevauchent", win.w, win.h, i, j)
				}
			}
		}
	}
}

func TestProgrammingLanguageWording(t *testing.T) {
	old := uiLanguage
	defer setUILanguage(old)
	for _, lang := range []string{"fr", "en"} {
		setUILanguage(lang)
		title := tr("Changer le langage de programmation", "Change programming language")
		hint := tr("Ctrl+Shift+L : changer le langage de programmation   •   Ctrl+Shift+O : ouvrir un dossier",
			"Ctrl+Shift+L: change programming language   •   Ctrl+Shift+O: open folder")
		if lang == "fr" {
			if !strings.Contains(strings.ToLower(title), "langage de programmation") || !strings.Contains(strings.ToLower(hint), "langage de programmation") {
				t.Fatalf("libellé français attendu : %q / %q", title, hint)
			}
			if strings.Contains(strings.ToLower(title), "langue du fichier") || strings.Contains(strings.ToLower(hint), "langue du fichier") {
				t.Fatalf("ancien libellé « langue du fichier » encore présent : %q / %q", title, hint)
			}
		} else if !strings.Contains(strings.ToLower(title), "programming language") || !strings.Contains(strings.ToLower(hint), "programming language") {
			t.Fatalf("libellé anglais attendu : %q / %q", title, hint)
		}
	}
	setUILanguage("es")
	if got := tr("Change programming language", "Change programming language"); !strings.Contains(strings.ToLower(got), "programación") {
		t.Fatalf("traduction espagnole manquante : %q", got)
	}
}

func TestConfirmQuitUsesLogoInsteadOfAppName(t *testing.T) {
	s := &AppState{tabs: []*Tab{{editor: func() *Editor { e := NewEditor(); e.InsertText("x"); return e }(), label: "untitled-1.txt"}}}
	s.tabs[0].editor.modified = true
	s.requestQuit()
	if s.confirm == nil {
		t.Fatal("dialogue de sortie attendu")
	}
	if !s.confirm.showLogo {
		t.Fatal("le dialogue de sortie doit afficher le logo")
	}
	if strings.Contains(strings.ToLower(s.confirm.title), "exodia") {
		t.Fatalf("le nom Exodia ne doit plus apparaître dans le dialogue : %q", s.confirm.title)
	}
	// Vérifie aussi que la géométrie est saine avec de vraies dimensions de logo.
	s.logoW, s.logoH = 462, 512
	s.lineH = 22
	layout := layoutConfirmDialog(s, s.confirm, 1280, 800)
	for i, br := range layout.btnRects {
		if br.X < layout.modal.X || br.X+br.W > layout.modal.X+layout.modal.W {
			t.Fatalf("bouton %d hors modal : %+v / %+v", i, br, layout.modal)
		}
	}
}
