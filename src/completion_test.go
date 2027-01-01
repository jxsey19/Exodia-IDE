package main

import "testing"

func newCompletionApp(t *testing.T, text string) (*AppState, *Editor) {
	t.Helper()
	ed := NewEditor()
	ed.InsertText(text)
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	return s, ed
}

func TestAcceptCompletionReplacesPrefix(t *testing.T) {
	s, ed := newCompletionApp(t, "fmt.Pr")
	s.comp.filtered = []LSPCompletionItem{{Label: "Println", InsertText: "Println"}}
	s.comp.visible = true
	s.acceptCompletion()
	if got := ed.FullText(); got != "fmt.Println" {
		t.Fatalf("texte = %q, want %q", got, "fmt.Println")
	}
	if s.comp.visible {
		t.Fatal("la popup devrait être fermée après acceptation")
	}
	if ed.cursor != len("fmt.Println") {
		t.Fatalf("curseur = %d, want %d", ed.cursor, len("fmt.Println"))
	}
}

func TestAcceptCompletionSnippet(t *testing.T) {
	s, ed := newCompletionApp(t, "pri")
	s.comp.filtered = []LSPCompletionItem{{
		Label:            "println",
		InsertText:       "println(${1:x})",
		InsertTextFormat: 2,
	}}
	s.comp.visible = true
	s.acceptCompletion()
	if got := ed.FullText(); got != "println(x)" {
		t.Fatalf("texte = %q, want %q", got, "println(x)")
	}
}

func TestAcceptCompletionStaleTextEditRange(t *testing.T) {
	s, ed := newCompletionApp(t, "fmt.Pr")
	// Le serveur a calculé sa plage pour un préfixe plus court (« r »).
	s.comp.filtered = []LSPCompletionItem{{
		Label: "Println",
		TextEdit: &LSPTextEdit{
			Range:   LSPRange{Start: LSPPosition{Line: 0, Character: 5}, End: LSPPosition{Line: 0, Character: 6}},
			NewText: "Println",
		},
	}}
	s.comp.visible = true
	s.acceptCompletion()
	if got := ed.FullText(); got != "fmt.Println" {
		t.Fatalf("texte = %q, want %q", got, "fmt.Println")
	}
}

func TestAcceptCompletionTextEditEndBeforeCursor(t *testing.T) {
	s, ed := newCompletionApp(t, "fmt.Prx")
	s.comp.filtered = []LSPCompletionItem{{
		Label: "Println",
		TextEdit: &LSPTextEdit{
			Range:   LSPRange{Start: LSPPosition{Line: 0, Character: 4}, End: LSPPosition{Line: 0, Character: 5}},
			NewText: "Println",
		},
	}}
	s.comp.visible = true
	s.acceptCompletion()
	if got := ed.FullText(); got != "fmt.Println" {
		t.Fatalf("texte = %q, want %q", got, "fmt.Println")
	}
}

func TestCompletionFilteringFuzzy(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("prnt")
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	s.comp.all = []LSPCompletionItem{
		{Label: "println"},
		{Label: "append"},
	}
	s.refreshCompletionFilter()
	if !s.comp.visible || len(s.comp.filtered) != 1 || s.comp.filtered[0].Label != "println" {
		t.Fatalf("filtrage flou inattendu : %+v", s.comp.filtered)
	}
}

func TestStripSnippet(t *testing.T) {
	cases := []struct{ in, want string }{
		{"fmt.Println($0)", "fmt.Println()"},
		{"func ${1:name}(${2:args}) {\n\t$0\n}", "func name(args) {\n\t\n}"},
		{"${1|foo,bar|}", "foo"},
		{"plain", "plain"},
		{"cost \\$5", "cost $5"},
	}
	for _, c := range cases {
		if got := stripSnippet(c.in); got != c.want {
			t.Errorf("stripSnippet(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCompletionFiltering(t *testing.T) {
	ed := NewEditor()
	ed.InsertText("pri")
	s := &AppState{tabs: []*Tab{{editor: ed}}, currentTab: 0}
	s.comp.editor = ed
	s.comp.all = []LSPCompletionItem{
		{Label: "println"},
		{Label: "print"},
		{Label: "append"},
		{Label: "printf", FilterText: "printf"},
	}
	s.refreshCompletionFilter()
	if !s.comp.visible || len(s.comp.filtered) != 3 {
		t.Fatalf("expected 3 matching items, got visible=%v n=%d", s.comp.visible, len(s.comp.filtered))
	}
	if s.comp.filtered[0].Label != "println" && s.comp.filtered[0].Label != "print" {
		// Les correspondances par préfixe doivent précéder les correspondances internes.
		for i, it := range s.comp.filtered {
			if it.Label == "println" || it.Label == "print" || it.Label == "printf" {
				t.Fatalf("prefix item at unexpected index %d: %+v", i, s.comp.filtered)
			}
		}
	}
	// "pri" préfixe println/print/printf, donc append ne doit pas passer.
	for _, it := range s.comp.filtered {
		if it.Label == "append" {
			t.Fatalf("append should not match prefix pri")
		}
	}
}

func TestNavigateBack(t *testing.T) {
	ed1 := NewEditor()
	ed2 := NewEditor()
	tab1 := &Tab{editor: ed1, label: "a"}
	tab2 := &Tab{editor: ed2, label: "b"}
	s := &AppState{tabs: []*Tab{tab1, tab2}, currentTab: 1}
	s.pushTabHistory(tab1)
	s.navigateBack()
	if s.currentTab != 0 {
		t.Fatalf("expected previous tab index 0, got %d", s.currentTab)
	}
}
