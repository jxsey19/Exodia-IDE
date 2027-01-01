package main

import (
	"path/filepath"
	"testing"
)

func kindsOf(toks []Token, line string) string {
	out := ""
	for _, tk := range toks {
		if tk.Start < 0 || tk.Start+tk.Len > len(line) {
			continue
		}
		ch := "."
		switch tk.Kind {
		case TokKeyword:
			ch = "K"
		case TokString:
			ch = "S"
		case TokComment:
			ch = "C"
		case TokNumber:
			ch = "N"
		case TokType:
			ch = "T"
		}
		out += ch
	}
	return out
}

func TestDetectLang(t *testing.T) {
	cases := map[string]string{
		"main.go":     "go",
		"script.py":   "python",
		"app.tsx":     "ts",
		"index.js":    "js",
		"style.css":   "css",
		"data.json":   "json",
		"config.yaml": "yaml",
		"Cargo.toml":  "toml",
		"README.md":   "markdown",
		"Makefile":    "makefile",
		"Dockerfile":  "dockerfile",
		"unknown.xyz": "",
		"foo_test.rs": "rust",
		"header.h":    "c",
		"impl.hpp":    "cpp",
		"page.html":   "html",
		"query.sql":   "sql",
		"run.sh":      "shell",
		"Main.java":   "java",
		"Program.cs":  "csharp",
	}
	for p, want := range cases {
		if got := detectLang(p); got != want {
			t.Errorf("detectLang(%q)=%q want %q", p, got, want)
		}
	}
	if got := detectLang(filepath.Join("dir", "Dockerfile")); got != "dockerfile" {
		t.Errorf("Dockerfile path got %q", got)
	}
}

func TestTokenizerBasics(t *testing.T) {
	line := `func main() { // comment`
	toks := tokenizeLine(line, "go")
	// func -> keyword, main -> default, { -> default, // comment -> comment
	if len(toks) == 0 {
		t.Fatal("no tokens")
	}
	if toks[0].Kind != TokKeyword || line[toks[0].Start:toks[0].Start+toks[0].Len] != "func" {
		t.Fatalf("first token: %+v", toks[0])
	}
	last := toks[len(toks)-1]
	if last.Kind != TokComment || line[last.Start:last.Start+last.Len] != "// comment" {
		t.Fatalf("last token: %+v", last)
	}
	// plain text: un seul token
	toks = tokenizeLine("func main() {}", "")
	if len(toks) != 1 || toks[0].Kind != TokDefault || toks[0].Len != len("func main() {}") {
		t.Fatalf("plain tokens: %+v", toks)
	}
	// nombres + chaînes + types
	line = `var x int = 0x2A + "hi\n" + Foo`
	toks = tokenizeLine(line, "go")
	hasNum, hasStr, hasType := false, false, false
	for _, tk := range toks {
		seg := line[tk.Start : tk.Start+tk.Len]
		if tk.Kind == TokNumber && seg == "0x2A" {
			hasNum = true
		}
		if tk.Kind == TokString && seg == `"hi\n"` {
			hasStr = true
		}
		if tk.Kind == TokType && seg == "Foo" {
			hasType = true
		}
	}
	if !hasNum || !hasStr || !hasType {
		t.Fatalf("num=%v str=%v type=%v toks=%+v", hasNum, hasStr, hasType, toks)
	}
}

func TestTokenizerMultilineState(t *testing.T) {
	st := LineState{}
	line := "/* debut"
	toks, st := tokenizeLineState(line, "c", st)
	if !st.InBlock {
		t.Fatal("devrait être en commentaire bloc")
	}
	if len(toks) != 1 || toks[0].Kind != TokComment {
		t.Fatalf("toks=%+v", toks)
	}
	line = "suite */ int x;"
	toks, st = tokenizeLineState(line, "c", st)
	if st.InBlock {
		t.Fatal("commentaire bloc devrait être fermé")
	}
	if toks[0].Kind != TokComment || line[toks[0].Start:toks[0].Start+toks[0].Len] != "suite */" {
		t.Fatalf("premier tok=%+v", toks[0])
	}
	foundInt := false
	for _, tk := range toks {
		if tk.Kind == TokKeyword && line[tk.Start:tk.Start+tk.Len] == "int" {
			foundInt = true
		}
	}
	if !foundInt {
		t.Fatalf("int après commentaire non coloré: %+v", toks)
	}

	// Python triple quote
	st = LineState{}
	_, st = tokenizeLineState(`x = """bonjour`, "python", st)
	if st.InMulti != `"""` {
		t.Fatalf("state=%+v", st)
	}
	toks, st = tokenizeLineState(`fin""" + 1`, "python", st)
	if st.InMulti != "" {
		t.Fatalf("state=%+v", st)
	}
	if toks[0].Kind != TokString {
		t.Fatalf("toks=%+v", toks)
	}

	// Go raw string
	_, st = tokenizeLineState("s := `ligne1", "go", LineState{})
	if st.InMulti != "`" {
		t.Fatalf("state=%+v", st)
	}
	_, st = tokenizeLineState("ligne2`", "go", st)
	if st.InMulti != "" {
		t.Fatalf("state=%+v", st)
	}
}

func TestTokenizerLanguageRules(t *testing.T) {
	// Python # commentaire
	line := `# comment`
	toks := tokenizeLine(line, "python")
	if len(toks) != 1 || toks[0].Kind != TokComment {
		t.Fatalf("python comment: %+v", toks)
	}
	// SQL insensible à la casse
	line = "SELECT * FROM users -- comment"
	toks = tokenizeLine(line, "sql")
	if toks[0].Kind != TokKeyword || line[toks[0].Start:toks[0].Start+toks[0].Len] != "SELECT" {
		t.Fatalf("sql token: %+v", toks[0])
	}
	// Dockerfile minuscule
	line = "from alpine"
	toks = tokenizeLine(line, "dockerfile")
	if toks[0].Kind != TokKeyword {
		t.Fatalf("dockerfile: %+v", toks)
	}
	// C directive
	line = "#include <stdio.h>"
	toks = tokenizeLine(line, "c")
	if toks[0].Kind != TokKeyword || line[toks[0].Start:toks[0].Start+toks[0].Len] != "#include" {
		t.Fatalf("c directive: %+v", toks[0])
	}
	// JSON
	line = `{"a": true, "n": null, "v": 42}`
	toks = tokenizeLine(line, "json")
	kw, str, num := 0, 0, 0
	for _, tk := range toks {
		switch tk.Kind {
		case TokKeyword:
			kw++
		case TokString:
			str++
		case TokNumber:
			num++
		}
	}
	if kw != 2 || str != 3 || num != 1 {
		t.Fatalf("json kw=%d str=%d num=%d toks=%+v", kw, str, num, toks)
	}
}

func TestEditorLineStateCacheInvalidation(t *testing.T) {
	e := NewEditor()
	e.InsertText("/* a\nb\nc")
	lang := "c"
	states := e.EnsureLineStates(lang, 2)
	if len(states) < 3 || !states[1].InBlock || !states[2].InBlock {
		t.Fatalf("states=%+v", states)
	}
	// supprime le début du commentaire sur la ligne 0
	e.MoveDocStart(false)
	e.DeleteForward()
	e.DeleteForward()
	if e.LineText(0) != " a" {
		t.Fatalf("line0=%q", e.LineText(0))
	}
	states = e.EnsureLineStates(lang, 2)
	if len(states) < 3 {
		t.Fatalf("states=%+v", states)
	}
	if states[1].InBlock || states[2].InBlock {
		t.Fatalf("cache non invalidé: %+v", states)
	}
}
