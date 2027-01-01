package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func newPickerApp(t *testing.T, dir string, withTab bool) *AppState {
	t.Helper()
	s := &AppState{}
	if withTab {
		ed := NewEditor()
		ed.InsertText("bonjour")
		s.tabs = []*Tab{{editor: ed, label: "notes.txt"}}
		s.currentTab = 0
	}
	inputs := filepath.Join(dir, "sub")
	if err := os.MkdirAll(inputs, 0755); err != nil {
		t.Fatal(err)
	}
	s.picker = &FilePicker{Mode: "file", Dir: inputs}
	return s
}

func TestPickerQReturnsHome(t *testing.T) {
	s := newPickerApp(t, t.TempDir(), false)
	s.pickerKeyDown(sdl.K_q, 0)
	if s.picker != nil {
		t.Fatal("q devrait fermer le sélecteur")
	}
	if !s.home {
		t.Fatal("q devrait afficher l'écran d'accueil")
	}
	if !s.suppressText {
		t.Fatal("le texte 'q' ne doit pas être inséré après la fermeture")
	}
}

func TestPickerQReturnsHomeWithOpenTabs(t *testing.T) {
	s := newPickerApp(t, t.TempDir(), true)
	s.pickerKeyDown(sdl.K_q, 0)
	if s.picker != nil || !s.home {
		t.Fatalf("q devrait revenir à l'accueil (picker=%v home=%v)", s.picker, s.home)
	}
	if len(s.tabs) != 1 || s.tabs[0].editor.FullText() != "bonjour" {
		t.Fatal("q ne doit pas fermer ni modifier les onglets ouverts")
	}
}

func TestPickerEscapeReturnsHomeImmediately(t *testing.T) {
	s := newPickerApp(t, t.TempDir(), false)
	s.pickerKeyDown(sdl.K_ESCAPE, 0)
	if s.picker != nil || !s.home {
		t.Fatalf("Échap devrait fermer le sélecteur et revenir à l'accueil (picker=%v home=%v)", s.picker, s.home)
	}
	if s.tabs != nil {
		t.Fatal("Échap depuis l'accueil ne doit pas créer d'onglet")
	}
}

func TestPickerEscapeInPathEditStaysInPicker(t *testing.T) {
	s := newPickerApp(t, t.TempDir(), false)
	s.picker.PathEdit = true
	s.picker.PathBuf = "/tmp/abc"
	s.pickerKeyDown(sdl.K_ESCAPE, 0)
	if s.picker == nil {
		t.Fatal("le premier Échap doit seulement annuler l'édition du chemin")
	}
	if s.picker.PathEdit {
		t.Fatal("PathEdit devrait être désactivé")
	}
	if s.picker.PathBuf != s.picker.Dir {
		t.Fatalf("PathBuf = %q, want %q", s.picker.PathBuf, s.picker.Dir)
	}
	if s.home {
		t.Fatal("l'accueil ne doit pas s'afficher tant que le sélecteur est ouvert")
	}
}

func TestPickerQWhileEditingPath(t *testing.T) {
	s := newPickerApp(t, t.TempDir(), false)
	s.picker.Mode = "folder"
	s.picker.PathEdit = true
	s.picker.PathBuf = "/tmp"
	s.pickerKeyDown(sdl.K_q, 0)
	if s.picker == nil {
		t.Fatal("q pendant l'édition du chemin ne doit pas fermer le sélecteur")
	}
	if s.home {
		t.Fatal("q pendant l'édition du chemin ne doit pas afficher l'accueil")
	}
}
