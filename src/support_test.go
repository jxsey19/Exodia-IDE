package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

func TestDartAndGleamLanguageDetectionAndHighlighting(t *testing.T) {
	if got := detectLang("lib/main.dart"); got != "dart" {
		t.Fatalf("detectLang(.dart) = %q", got)
	}
	if got := detectLang("src/app.gleam"); got != "gleam" {
		t.Fatalf("detectLang(.gleam) = %q", got)
	}
	if langName("dart") != "Dart" || langName("gleam") != "Gleam" {
		t.Fatalf("noms de langages inattendus : %q %q", langName("dart"), langName("gleam"))
	}
	for _, id := range []string{"dart", "gleam"} {
		found := false
		for _, l := range languageOrder {
			if l == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s absent de languageOrder", id)
		}
	}
	if got := kindsOf(tokenizeLine("final value = 42; // note", "dart"), "final value = 42; // note"); !strings.Contains(got, "K") || !strings.Contains(got, "N") || !strings.Contains(got, "C") {
		t.Fatalf("coloration Dart inattendue : %q", got)
	}
	dartTokens := tokenizeLine("for (final item in items) {", "dart")
	if dartTokens[0].Kind != TokKeyword {
		t.Fatalf("for Dart non coloré comme mot-clé : %+v", dartTokens)
	}
	gleamLine := "pub fn main() { case x {"
	gt := tokenizeLine(gleamLine, "gleam")
	keywordTexts := []string{}
	for _, tk := range gt {
		if tk.Kind == TokKeyword {
			keywordTexts = append(keywordTexts, gleamLine[tk.Start:tk.Start+tk.Len])
		}
	}
	if strings.Join(keywordTexts, " ") != "pub fn case" {
		t.Fatalf("mots-clés Gleam inattendus : %v (%+v)", keywordTexts, gt)
	}
	if d := tokenizeLine(`let s = "bonjour // pas un commentaire"`, "gleam"); d[2].Kind != TokString {
		t.Fatalf("chaîne Gleam mal tokenisée : %+v", d)
	}
}

func TestDartAndGleamLSPAndFormatterSpecs(t *testing.T) {
	if lspLangForPath("main.dart") != "dart" || lspLangForPath("main.gleam") != "gleam" {
		t.Fatal("mapping LSP par extension incorrect pour Dart/Gleam")
	}
	if lspLanguageForLang("dart") != "dart" || lspLanguageForLang("gleam") != "gleam" {
		t.Fatal("mapping LSP par langage incorrect pour Dart/Gleam")
	}
	sp, ok := lspSpecForLanguage("dart")
	if !ok || len(sp.Commands) == 0 || sp.Commands[0].Command != "dart" {
		t.Fatalf("spec LSP Dart = %+v ok=%v", sp, ok)
	}
	if got := strings.Join(sp.Commands[0].Args, " "); got != "language-server --protocol=lsp" {
		t.Fatalf("arguments LSP Dart = %q", got)
	}
	sp, ok = lspSpecForLanguage("gleam")
	if !ok || len(sp.Commands) == 0 || sp.Commands[0].Command != "gleam" {
		t.Fatalf("spec LSP Gleam = %+v ok=%v", sp, ok)
	}
	if got := strings.Join(sp.Commands[0].Args, " "); got != "lsp" {
		t.Fatalf("arguments LSP Gleam = %q", got)
	}
	if mapVSCodeLanguage("dart") != "dart" || mapVSCodeLanguage("gleam") != "gleam" {
		t.Fatal("mapping VSIX incorrect pour Dart/Gleam")
	}
	for _, lang := range []string{"dart", "gleam"} {
		fsp, ok := formatterSpecForLanguage(lang)
		if !ok || len(fsp.Commands) == 0 {
			t.Fatalf("formateur absent pour %s", lang)
		}
	}
	dartFmt, _ := formatterSpecForLanguage("dart")
	dArgs := dartFmt.Commands[0].Args("main.dart")
	if dartFmt.Commands[0].Command != "dart" || strings.Join(dArgs, " ") != "format" {
		t.Fatalf("formateur Dart inattendu : %s %v", dartFmt.Commands[0].Command, dArgs)
	}
	gleamFmt, _ := formatterSpecForLanguage("gleam")
	gArgs := gleamFmt.Commands[0].Args("main.gleam")
	if gleamFmt.Commands[0].Command != "gleam" || strings.Join(gArgs, " ") != "format --stdin" {
		t.Fatalf("formateur Gleam inattendu : %s %v", gleamFmt.Commands[0].Command, gArgs)
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "lib")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	pubspec := filepath.Join(dir, "pubspec.yaml")
	if err := os.WriteFile(pubspec, []byte("name: demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.dart")
	if err := os.WriteFile(file, []byte("void main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := rootDirForFile(file); got != dir {
		t.Fatalf("rootDirForFile Dart = %q, want %q", got, dir)
	}
}

func TestLocalControlFlowCompletionGoDartGleam(t *testing.T) {
	cases := []struct {
		lang   string
		typed  string
		expect string
	}{
		{"go", "fo", "for"},
		{"go", "sw", "switch"},
		{"go", "if", "if"},
		{"dart", "wh", "while"},
		{"dart", "sw", "switch"},
		{"dart", "fo", "for"},
		{"gleam", "ca", "case"},
		{"python", "wh", "while"},
		{"rust", "ma", "match"},
	}
	for _, c := range cases {
		ed := NewEditor()
		ed.SetLanguage(c.lang)
		ed.InsertText(c.typed)
		s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
		s.comp.editor = ed
		s.scheduleCompletion(ed, 1, "", false, 0)
		s.tickCompletion()
		if !s.comp.visible || len(s.comp.filtered) == 0 {
			t.Fatalf("%s/%q : popup vide", c.lang, c.typed)
		}
		foundKeyword := false
		for _, it := range s.comp.filtered {
			if it.Label == c.expect {
				foundKeyword = true
				break
			}
		}
		if !foundKeyword {
			t.Fatalf("%s/%q : %q absent des suggestions %+v", c.lang, c.typed, c.expect, s.comp.filtered)
		}
	}
}

func TestControlFlowSnippetAcceptReplacesPrefix(t *testing.T) {
	ed := NewEditor()
	ed.SetLanguage("go")
	ed.InsertText("fo")
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	s.scheduleCompletion(ed, 1, "", false, 0)
	s.tickCompletion()
	if !s.comp.visible {
		t.Fatal("popup attendue pour le préfixe fo")
	}
	snippetIdx := -1
	for i, it := range s.comp.filtered {
		if strings.HasPrefix(it.Label, "for i := 0;") {
			snippetIdx = i
			break
		}
	}
	if snippetIdx < 0 {
		t.Fatalf("snippet de boucle for absent : %+v", s.comp.filtered)
	}
	s.comp.sel = snippetIdx
	s.acceptCompletion()
	got := ed.FullText()
	if !strings.HasPrefix(got, "for i := 0; i < n; i++ {") {
		t.Fatalf("snippet inséré inattendu : %q", got)
	}
	if strings.Contains(got, "fo") && !strings.HasPrefix(got, "for") {
		t.Fatalf("préfixe non remplacé : %q", got)
	}
}

func TestNoLocalCompletionAfterMemberAccess(t *testing.T) {
	ed := NewEditor()
	ed.SetLanguage("go")
	ed.InsertText("fmt.Pr")
	items := completionLocalItems(ed, false)
	if len(items) != 0 {
		t.Fatalf("mots-clés locaux proposés après un point : %+v", items[:minInt(3, len(items))])
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestMergeCompletionItemsDeduplicates(t *testing.T) {
	primary := []LSPCompletionItem{{Label: "for", Detail: "lsp"}}
	extra := []LSPCompletionItem{{Label: "for", Detail: "local"}, {Label: "switch"}}
	out := mergeCompletionItems(primary, extra)
	if len(out) != 2 || out[0].Detail != "lsp" || out[1].Label != "switch" {
		t.Fatalf("fusion inattendue : %+v", out)
	}
}

func TestCtrlShiftPNNavigatesCompletionPopup(t *testing.T) {
	ed := NewEditor()
	ed.SetLanguage("go")
	ed.InsertText("fo")
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	s.scheduleCompletion(ed, 1, "", false, 0)
	s.tickCompletion()
	if !s.comp.visible || len(s.comp.filtered) < 2 {
		t.Fatalf("popup avec au moins 2 suggestions attendue : visible=%v n=%d", s.comp.visible, len(s.comp.filtered))
	}
	s.comp.sel = 0
	modShiftCtrl := uint16(sdl.KMOD_CTRL | sdl.KMOD_SHIFT)
	handleKeyDown(s, sdl.K_n, modShiftCtrl)
	if s.comp.sel != 1 {
		t.Fatalf("Ctrl+Shift+N : sel=%d, want 1", s.comp.sel)
	}
	handleKeyDown(s, sdl.K_p, modShiftCtrl)
	if s.comp.sel != 0 {
		t.Fatalf("Ctrl+Shift+P : sel=%d, want 0", s.comp.sel)
	}
	handleKeyDown(s, sdl.K_p, modShiftCtrl)
	if s.comp.sel != len(s.comp.filtered)-1 {
		t.Fatalf("Ctrl+Shift+P au début devrait boucler à la fin : sel=%d", s.comp.sel)
	}
}

func TestCtrlNWithPopupOpenCreatesNewFile(t *testing.T) {
	ed := NewEditor()
	ed.SetLanguage("go")
	ed.InsertText("fo")
	s := &AppState{tabs: []*Tab{{editor: ed, label: "main.go"}}, currentTab: 0}
	s.comp.editor = ed
	s.scheduleCompletion(ed, 1, "", false, 0)
	s.tickCompletion()
	if !s.comp.visible {
		t.Fatal("popup attendue")
	}
	handleKeyDown(s, sdl.K_n, sdl.KMOD_CTRL)
	if len(s.tabs) != 2 {
		t.Fatalf("Ctrl+N devrait créer un onglet : tabs=%d", len(s.tabs))
	}
	if s.currentTab != 1 || s.home || s.comp.visible {
		t.Fatalf("état après Ctrl+N : currentTab=%d home=%v popup=%v", s.currentTab, s.home, s.comp.visible)
	}
}

func TestCtrlNFromHomeCreatesNewFile(t *testing.T) {
	ed := NewEditor()
	s := &AppState{tabs: []*Tab{{editor: ed, label: "notes.txt"}}, currentTab: 0, home: true}
	handleKeyDown(s, sdl.K_n, sdl.KMOD_CTRL)
	if s.home || len(s.tabs) != 2 || s.currentTab != 1 {
		t.Fatalf("Ctrl+N depuis l'accueil : home=%v tabs=%d current=%d", s.home, len(s.tabs), s.currentTab)
	}
}

func TestConfirmDialogLayoutBounds(t *testing.T) {
	dialogs := []*ConfirmDialog{
		{
			title:   "Quitter Exodia",
			message: "3 fichier(s) contiennent des modifications non enregistrées.",
			buttons: []ConfirmButton{
				{label: "Tout enregistrer et quitter", action: "quit_save_all"},
				{label: "Quitter sans enregistrer", action: "quit_discard"},
				{label: "Annuler", action: "cancel"},
			},
		},
		{
			title:   "Fermer l'onglet",
			message: "« un nom de fichier particulièrement long qui doit être renvoyé à la ligne correctement » contient des modifications non enregistrées.",
			buttons: []ConfirmButton{
				{label: "Enregistrer", action: "save"},
				{label: "Ne pas enregistrer", action: "discard"},
				{label: "Annuler", action: "cancel"},
			},
		},
	}
	windows := []struct{ w, h int32 }{{1280, 800}, {640, 480}, {360, 420}, {260, 380}}
	for _, d := range dialogs {
		for _, win := range windows {
			s := &AppState{lineH: 22}
			layout := layoutConfirmDialog(s, d, win.w, win.h)
			m := layout.modal
			if m.X < 0 || m.Y < 0 || m.X+m.W > win.w || m.Y+m.H > win.h {
				t.Fatalf("%dx%d : modal hors fenêtre %+v", win.w, win.h, m)
			}
			if len(layout.btnRects) != len(d.buttons) {
				t.Fatalf("nombre de boutons layout=%d, want %d", len(layout.btnRects), len(d.buttons))
			}
			for i, br := range layout.btnRects {
				if br.X < m.X || br.Y < m.Y || br.X+br.W > m.X+m.W || br.Y+br.H > m.Y+m.H {
					t.Fatalf("%dx%d bouton %d déborde du modal %+v : %+v", win.w, win.h, i, m, br)
				}
				if br.W <= 0 || br.H <= 0 {
					t.Fatalf("bouton %d dégénéré : %+v", i, br)
				}
				for j := 0; j < i; j++ {
					if rectsOverlap(br, layout.btnRects[j]) {
						t.Fatalf("%dx%d boutons %d et %d se chevauchent : %+v %+v", win.w, win.h, i, j, br, layout.btnRects[j])
					}
				}
			}
		}
	}
}

func rectsOverlap(a, b sdl.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func TestConfirmDialogLayoutWithRealFont(t *testing.T) {
	if err := ttf.Init(); err != nil {
		t.Skipf("TTF indisponible : %v", err)
	}
	defer ttf.Quit()
	font, err := loadFont(16)
	if err != nil {
		t.Skipf("police indisponible : %v", err)
	}
	defer font.Close()
	d := &ConfirmDialog{
		title:   "Quitter Exodia",
		message: "3 fichier(s) contiennent des modifications non enregistrées.",
		buttons: []ConfirmButton{
			{label: "Tout enregistrer et quitter", action: "quit_save_all"},
			{label: "Quitter sans enregistrer", action: "quit_discard"},
			{label: "Annuler", action: "cancel"},
		},
	}
	for _, win := range []struct{ w, h int32 }{{1280, 800}, {700, 500}, {420, 400}} {
		s := &AppState{font: font, lineH: 22}
		layout := layoutConfirmDialog(s, d, win.w, win.h)
		m := layout.modal
		for i, br := range layout.btnRects {
			if br.X < m.X || br.Y < m.Y || br.X+br.W > m.X+m.W || br.Y+br.H > m.Y+m.H {
				t.Fatalf("%dx%d : bouton %d déborde du modal %+v : %+v", win.w, win.h, i, m, br)
			}
			if textWidth(font, d.buttons[i].label)+12 > br.W+1 {
				// Le libellé peut être tronqué uniquement si la fenêtre est très étroite.
				if win.w >= 700 {
					t.Fatalf("%dx%d : libellé %q trop large pour le bouton %+v", win.w, win.h, d.buttons[i].label, br)
				}
			}
			for j := 0; j < i; j++ {
				if rectsOverlap(br, layout.btnRects[j]) {
					t.Fatalf("%dx%d : boutons %d et %d se chevauchent", win.w, win.h, i, j)
				}
			}
		}
	}
}
