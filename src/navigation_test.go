package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestEditorEscapeReturnsHomeAndKeepsTab(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("contenu")
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0}
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if !s.home {
		t.Fatal("Échap dans l'éditeur (sans sélection ni historique) devrait afficher l'accueil")
	}
	if len(s.tabs) != 1 || s.tabs[0].editor.FullText() != "contenu" {
		t.Fatal("l'onglet et son contenu doivent être conservés")
	}
}

func TestEditorEscapeClearsSelectionBeforeHome(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("selection")
	ed.SelectAll()
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0}
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if ed.HasSelection() {
		t.Fatal("Échap devrait d'abord effacer la sélection")
	}
	if s.home {
		t.Fatal("l'accueil ne doit pas s'afficher lorsqu'une sélection est effacée")
	}
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if !s.home {
		t.Fatal("le deuxième Échap devrait revenir à l'accueil")
	}
}

func TestEscapeNavigatesBackThenHome(t *testing.T) {
	ed1 := NewEditor()
	ed1.InsertText("un")
	ed2 := NewEditor()
	ed2.InsertText("deux")
	t1 := &Tab{editor: ed1, label: "a.txt"}
	t2 := &Tab{editor: ed2, label: "b.txt"}
	s := &AppState{tabs: []*Tab{t1, t2}, currentTab: 1}
	s.switchTab(0)
	// switchTab a placé t2 dans l'historique ; on revient à t2 puis à l'accueil.
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if s.currentTab != 1 || s.home {
		t.Fatalf("premier Échap : currentTab=%d home=%v", s.currentTab, s.home)
	}
	// Revenir une nouvelle fois ne trouve plus d'historique : accueil.
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if !s.home {
		t.Fatal("Échap sans historique devrait afficher l'accueil")
	}
}

func TestHomeIgnoresEditorInput(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("abc")
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, home: true}
	handleTextInput(s, "x")
	handleKeyDown(s, sdl.K_BACKSPACE, 0)
	handleKeyDown(s, sdl.K_RETURN, 0)
	if got := ed.FullText(); got != "abc" {
		t.Fatalf("l'éditeur caché a été modifié : %q", got)
	}
}

func TestHomeLeavesOnTabOrNewFile(t *testing.T) {
	ed := NewEditor()
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, home: true}
	s.switchTab(0)
	if s.home {
		t.Fatal("cliquer sur l'onglet courant depuis l'accueil doit rouvrir l'éditeur")
	}

	s.showHome()
	s.newTab()
	if s.home || len(s.tabs) != 2 {
		t.Fatalf("nouveau fichier : home=%v tabs=%d", s.home, len(s.tabs))
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "ouvert.txt")
	if err := os.WriteFile(path, []byte("ok\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s.showHome()
	s.openFileInTab(path)
	if s.home {
		t.Fatal("ouvrir un fichier doit quitter l'accueil")
	}
}

func TestShowHomeClearsTransientUIButKeepsTabs(t *testing.T) {
	ed := NewEditor()
	s := &AppState{
		tabs:            []*Tab{{editor: ed, label: "notes.txt"}},
		currentTab:      0,
		picker:          &FilePicker{Mode: "file", Dir: t.TempDir()},
		panel:           PanelSettings,
		inputMode:       "find",
		inputBuffer:     "abc",
		langPicker:      true,
		ctxVisible:      true,
		terminalFocused: true,
	}
	s.showHome()
	if !s.home {
		t.Fatal("home devrait être actif")
	}
	if s.picker != nil || s.langPicker || s.confirm != nil || s.ctxVisible || s.panel != PanelNone || s.inputMode != "" || s.inputBuffer != "" || s.terminalFocused {
		t.Fatalf("états transitoires non nettoyés : %+v", s)
	}
	if len(s.tabs) != 1 {
		t.Fatal("les onglets doivent être conservés")
	}
}

func TestClosingLastTabReturnsHome(t *testing.T) {
	s := &AppState{tabs: []*Tab{{editor: NewEditor(), label: "x"}}, currentTab: 0}
	s.closeTabActually(0)
	if !s.home || len(s.tabs) != 0 {
		t.Fatalf("fermer le dernier onglet devrait revenir à l'accueil (home=%v tabs=%d)", s.home, len(s.tabs))
	}
}

func TestOpeningFolderLeavesHome(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	s := &AppState{home: true}
	s.setFileTreeFromPath(dir)
	if s.home {
		t.Fatal("ouvrir un dossier doit quitter l'accueil")
	}
	if s.fileTree == nil || s.panel != PanelFiles || len(s.tabs) != 1 {
		t.Fatalf("état inattendu après ouverture du dossier : tree=%v panel=%v tabs=%d", s.fileTree, s.panel, len(s.tabs))
	}
}

func TestStaleSuppressTextDoesNotSwallowNextChar(t *testing.T) {
	ed := NewEditor()
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, suppressText: true}
	// Une touche non textuelle arrive : le drapeau doit être réinitialisé.
	handleKeyDown(s, sdl.K_LEFT, 0)
	handleTextInput(s, "a")
	if got := ed.FullText(); got != "a" {
		t.Fatalf("le caractère suivant a été avalé : %q", got)
	}
}

func TestPickerQEventSequenceDoesNotTypeQOrSwallowNextChar(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("bonjour")
	s := &AppState{
		tabs:       []*Tab{{editor: ed, label: "notes.txt"}},
		currentTab: 0,
		picker:     &FilePicker{Mode: "file", Dir: t.TempDir()},
	}
	// Séquence SDL réelle : KeyDown(q) puis TextInput("q").
	handleKeyDown(s, sdl.K_q, 0)
	handleTextInput(s, "q")
	if !s.home || s.picker != nil {
		t.Fatalf("q dans le sélecteur : home=%v picker=%v", s.home, s.picker)
	}
	if got := ed.FullText(); got != "bonjour" {
		t.Fatalf("le q du sélecteur a modifié l'éditeur : %q", got)
	}
	// Revenir à l'onglet puis taper : le caractère ne doit pas être avalé.
	s.switchTab(0)
	handleKeyDown(s, sdl.K_SPACE, 0)
	handleTextInput(s, "x")
	if got := ed.FullText(); got != "bonjourx" {
		t.Fatalf("caractère suivant perdu après q : %q", got)
	}
}

func TestEscapeInPanelThenEditorHome(t *testing.T) {
	ed := NewEditor()
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, panel: PanelSettings}
	// Premier Échap : ferme le panneau sans quitter l'éditeur.
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if s.panel != PanelNone || s.home {
		t.Fatalf("Échap panneau : panel=%v home=%v", s.panel, s.home)
	}
	// Deuxième Échap : retour à l'accueil (pas d'historique).
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if !s.home {
		t.Fatal("Échap suivant devrait revenir à l'accueil")
	}
}

func TestEscapeInHomeStaysHome(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("abc")
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, home: true}
	handleKeyDown(s, sdl.K_ESCAPE, 0)
	if !s.home {
		t.Fatal("Échap sur l'accueil ne doit pas rouvrir l'éditeur")
	}
	if got := ed.FullText(); got != "abc" {
		t.Fatalf("Échap sur l'accueil a modifié l'éditeur : %q", got)
	}
}

func TestShowHomeResetsPendingActions(t *testing.T) {
	s := &AppState{
		tabs:                  []*Tab{{editor: NewEditor(), label: "x"}},
		currentTab:            0,
		pendingAfterSaveClose: 3,
		pendingCloseTab:       2,
		pendingQuitSave:       true,
		dragging:              true,
		ctxVisible:            true,
		comp:                  completionState{visible: true},
	}
	s.showHome()
	if s.pendingAfterSaveClose != -1 || s.pendingCloseTab != -1 || s.pendingQuitSave || s.dragging || s.ctxVisible {
		t.Fatalf("champs transitoires non réinitialisés : %+v", s)
	}
	if s.comp.visible {
		t.Fatal("popup de complétion encore visible sur l'accueil")
	}
}
