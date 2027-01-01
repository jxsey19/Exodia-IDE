package main

import (
	"strings"
	"testing"
)

func completionEditorAt(lang, content string, cursor int) *Editor {
	ed := NewEditor()
	ed.SetLanguage(lang)
	ed.InsertText(content)
	if cursor >= 0 {
		ed.cursor = cursor
	}
	return ed
}

func completionAppFor(ed *Editor) *AppState {
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	return s
}

func findCompletionItem(items []LSPCompletionItem, label string) (LSPCompletionItem, bool) {
	for _, it := range items {
		if it.Label == label {
			return it, true
		}
	}
	return LSPCompletionItem{}, false
}

func TestCIncludeContextDetection(t *testing.T) {
	line := "#include <std"
	ctx := detectCIncludeContext(line, 0)
	if ctx == nil || ctx.Kind != "c-include-sys" || ctx.Prefix != "std" || ctx.Start != len("#include <") || ctx.Suffix != ">" {
		t.Fatalf("contexte #include < inattendu : %+v", ctx)
	}
	if got := ctx.insertText(nil, "stdio.h"); got != "stdio.h>" {
		t.Fatalf("insertion en-tête système = %q", got)
	}

	// Avec un délimiteur déjà présent (auto-pair), ne pas le dupliquer.
	ed := completionEditorAt("c", "#include \"\"", len("#include \""))
	ctx = detectCIncludeContext("#include \"", 0)
	if ctx == nil || ctx.Kind != "c-include-local" || ctx.Prefix != "" || ctx.Suffix != "\"" {
		t.Fatalf("contexte #include \" inattendu : %+v", ctx)
	}
	if got := ctx.insertText(ed, "stdio.h"); got != "stdio.h" {
		t.Fatalf("délimiteur dupliqué : %q", got)
	}
	if got := ctx.insertText(nil, "stdio.h"); got != "stdio.h\"" {
		t.Fatalf("fermeture manquante : %q", got)
	}

	// Une ligne déjà fermée n'est plus un contexte d'import.
	if detectCIncludeContext("#include <stdio.h>", 0) != nil {
		t.Fatal("contexte détecté sur un include déjà fermé")
	}
	if detectCIncludeContext("int x = 1;", 0) != nil {
		t.Fatal("contexte détecté hors include")
	}
}

func TestCIncludeCompletionSuggestsAndInsertsSystemHeader(t *testing.T) {
	ed := completionEditorAt("c", "#include <std", -1)
	ctx := completionLibraryContext(ed)
	if ctx == nil || ctx.Kind != "c-include-sys" || ctx.Prefix != "std" {
		t.Fatalf("contexte de complétion C inattendu : %+v", ctx)
	}
	items := completionLocalItems(ed, false)
	stdio, ok := findCompletionItem(items, "stdio.h")
	if !ok {
		t.Fatalf("stdio.h absent des suggestions (%d éléments)", len(items))
	}
	if stdio.InsertText != "stdio.h>" {
		t.Fatalf("InsertText = %q, want stdio.h>", stdio.InsertText)
	}
	if _, ok := findCompletionItem(items, "stdlib.h"); !ok {
		t.Fatal("stdlib.h absent des suggestions système")
	}

	s := completionAppFor(ed)
	s.comp.all = items
	s.refreshCompletionFilter()
	if !s.comp.visible {
		t.Fatal("popup de complétion invisible")
	}
	sel := -1
	for i, it := range s.comp.filtered {
		if it.Label == "stdio.h" {
			sel = i
			break
		}
	}
	if sel < 0 {
		t.Fatalf("stdio.h filtré absent : %+v", s.comp.filtered)
	}
	s.comp.sel = sel
	s.acceptCompletion()
	if got := ed.FullText(); got != "#include <stdio.h>" {
		t.Fatalf("texte après acceptation = %q, want %q", got, "#include <stdio.h>")
	}
	if ed.cursor != len("#include <stdio.h>") {
		t.Fatalf("curseur = %d", ed.cursor)
	}
}

func TestProjectHeaderCompletionLocalInclude(t *testing.T) {
	dir := t.TempDir()
	// Le dossier du fichier courant sert de racine de projet.
	hdr := writeTempFile(t, dir, "include/mon_entete.h", "int x;\n")
	_ = hdr
	file := writeTempFile(t, dir, "main.c", "#include \"\n")
	ed := NewEditor()
	if err := ed.OpenFile(file); err != nil {
		t.Fatal(err)
	}
	ed.cursor = len("#include \"")
	items := completionLocalItems(ed, false)
	if _, ok := findCompletionItem(items, "mon_entete.h"); !ok {
		t.Fatalf("en-tête local absent des suggestions (%d éléments)", len(items))
	}
}

func TestLibraryCompletionPythonGoJS(t *testing.T) {
	// Python : import.
	ed := completionEditorAt("python", "import js", -1)
	items := completionLocalItems(ed, false)
	item, ok := findCompletionItem(items, "json")
	if !ok {
		t.Fatalf("module json absent (%d éléments)", len(items))
	}
	if item.InsertText != "json" {
		t.Fatalf("InsertText Python = %q", item.InsertText)
	}
	s := completionAppFor(ed)
	s.comp.all = items
	s.refreshCompletionFilter()
	for i, it := range s.comp.filtered {
		if it.Label == "json" {
			s.comp.sel = i
			break
		}
	}
	s.acceptCompletion()
	if got := ed.FullText(); got != "import json" {
		t.Fatalf("import Python = %q", got)
	}

	// Go : import entre guillemets (guillemet fermant déjà présent).
	goContent := `import "fm"`
	ed = completionEditorAt("go", goContent, len(`import "fm`))
	items = completionLocalItems(ed, false)
	fmtItem, ok := findCompletionItem(items, "fmt")
	if !ok {
		t.Fatalf("paquet fmt absent (%d éléments)", len(items))
	}
	if fmtItem.InsertText != "fmt" {
		t.Fatalf("InsertText Go (quote existante) = %q", fmtItem.InsertText)
	}
	s = completionAppFor(ed)
	s.comp.all = items
	s.refreshCompletionFilter()
	for i, it := range s.comp.filtered {
		if it.Label == "fmt" {
			s.comp.sel = i
			break
		}
	}
	s.acceptCompletion()
	if got := ed.FullText(); got != `import "fmt"` {
		t.Fatalf("contexte Go = %q", got)
	}

	// Go : import sans guillemets, l'insertion ajoute les guillemets.
	ed = completionEditorAt("go", "import fm", -1)
	if ctx := completionLibraryContext(ed); ctx == nil || ctx.Kind != "go-import-bare" {
		t.Fatalf("contexte Go nu inattendu : %+v", ctx)
	}
	items = completionLocalItems(ed, false)
	fmtItem, _ = findCompletionItem(items, "fmt")
	if fmtItem.InsertText != `"fmt"` {
		t.Fatalf("InsertText Go nu = %q", fmtItem.InsertText)
	}

	// JS : module intégré Node.js.
	ed = completionEditorAt("js", `const fs = require("f")`, len(`const fs = require("f`))
	items = completionLocalItems(ed, false)
	fsItem, ok := findCompletionItem(items, "fs")
	if !ok {
		t.Fatalf("module fs absent (%d éléments)", len(items))
	}
	if fsItem.InsertText != "fs" {
		t.Fatalf("InsertText JS = %q", fsItem.InsertText)
	}
}

func TestLibraryCompletionOtherLanguages(t *testing.T) {
	cases := []struct {
		lang    string
		content string
		cursor  int
		label   string
		want    string
	}{
		{"java", "import java.util.Arr", -1, "java.util.ArrayList", "java.util.ArrayList;"},
		{"rust", "use std::col", -1, "collections", "collections"},
		{"dart", "import 'dart:i", -1, "dart:io", "dart:io'"},
		{"gleam", "import gleam/st", -1, "gleam/string", "gleam/string"},
		{"ruby", `require "js`, -1, "json", `json"`},
		{"lua", `local m = require("m")`, len(`local m = require("m`), "math", "math"},
		{"zig", `const std = @import("s`, -1, "std", `std"`},
		{"csharp", "using System.Col", -1, "System.Collections", "System.Collections;"},
		{"swift", "import Foun", -1, "Foundation", "Foundation"},
		{"php", "use DateTim", -1, "DateTime", "DateTime;"},
	}
	for _, tc := range cases {
		ed := completionEditorAt(tc.lang, tc.content, tc.cursor)
		ctx := completionLibraryContext(ed)
		if ctx == nil {
			t.Errorf("%s : contexte non détecté pour %q", tc.lang, tc.content)
			continue
		}
		items := completionLocalItems(ed, false)
		item, ok := findCompletionItem(items, tc.label)
		if !ok {
			t.Errorf("%s : suggestion %q absente (%d éléments)", tc.lang, tc.label, len(items))
			continue
		}
		if item.InsertText != tc.want {
			t.Errorf("%s : InsertText = %q, want %q", tc.lang, item.InsertText, tc.want)
		}
	}
}

func TestCompletionClosesAfterLeavingImportContext(t *testing.T) {
	ed := completionEditorAt("c", "#include <stdio.h>", -1)
	if completionLibraryContext(ed) != nil {
		t.Fatal("contexte C ne devrait plus exister")
	}
	if got := completionLocalItems(ed, false); len(got) != 0 {
		// Aucun préfixe de mot-clé : pas de popup parasite.
		for _, it := range got {
			if strings.Contains(it.Label, "stdio") || it.Label == "include" {
				t.Fatalf("suggestion parasite après fermeture : %+v", it)
			}
		}
	}
}
