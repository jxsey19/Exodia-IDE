package main

import "testing"

func TestApplyLSPTextEdits(t *testing.T) {
	text := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
	edits := []LSPTextEdit{
		{
			Range:   LSPRange{Start: LSPPosition{Line: 2, Character: 0}, End: LSPPosition{Line: 2, Character: 11}},
			NewText: "func main()",
		},
		{
			Range:   LSPRange{Start: LSPPosition{Line: 3, Character: 1}, End: LSPPosition{Line: 3, Character: 8}},
			NewText: "fmt.Println",
		},
	}
	got := applyLSPTextEdits(text, edits)
	want := "package main\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	if got != want {
		t.Fatalf("applyLSPTextEdits:\ngot  %q\nwant %q", got, want)
	}
}

func TestApplyLSPTextEditsUTF16(t *testing.T) {
	text := "a😀b\nsecond\n"
	// "a😀b" : a = 1 unit, 😀 = 2 units, b = 1 unit.
	edits := []LSPTextEdit{{
		Range:   LSPRange{Start: LSPPosition{Line: 0, Character: 1}, End: LSPPosition{Line: 0, Character: 3}},
		NewText: "X",
	}}
	got := applyLSPTextEdits(text, edits)
	want := "aXb\nsecond\n"
	if got != want {
		t.Fatalf("UTF-16 edit: got %q want %q", got, want)
	}
}

func TestApplyLSPTextEditsEmpty(t *testing.T) {
	text := "abc"
	if got := applyLSPTextEdits(text, nil); got != text {
		t.Fatalf("empty edits changed text: %q", got)
	}
}

func TestResolveFormatterUnknownLanguage(t *testing.T) {
	_, _, _, ok, hint := resolveFormatter("text", "a.txt")
	if ok || hint != "" {
		t.Fatalf("expected no formatter for text, got ok=%v hint=%q", ok, hint)
	}
}

func TestFormatterSpecsUniqueLanguages(t *testing.T) {
	seen := map[string]bool{}
	for _, sp := range formatterSpecs {
		if seen[sp.Language] {
			t.Fatalf("duplicate formatter language %q", sp.Language)
		}
		seen[sp.Language] = true
		if len(sp.Commands) == 0 {
			t.Fatalf("formatter %q has no commands", sp.Language)
		}
	}
}
