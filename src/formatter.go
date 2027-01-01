package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// ---------- Formateurs de code ----------

type FormatterCommand struct {
	Command string
	Args    func(path string) []string
}

type FormatterSpec struct {
	Language    string
	Name        string
	Commands    []FormatterCommand
	InstallHint string
}

// formatterSpecs liste les formateurs externes supportés par langage.
// Le premier outil installé est utilisé.
var formatterSpecs = []FormatterSpec{
	{
		Language: "go", Name: "Go",
		Commands: []FormatterCommand{
			{Command: "goimports"},
			{Command: "gofmt"},
		},
		InstallHint: "gofmt (fourni avec Go) ou go install golang.org/x/tools/cmd/goimports@latest",
	},
	{
		Language: "rust", Name: "Rust",
		Commands: []FormatterCommand{
			{Command: "rustfmt", Args: func(string) []string { return []string{"--edition", "2021", "--emit", "stdout"} }},
		},
		InstallHint: "rustup component add rustfmt",
	},
	{
		Language: "c", Name: "C",
		Commands: []FormatterCommand{
			{Command: "clang-format", Args: func(path string) []string { return []string{"--assume-filename=" + path} }},
		},
		InstallHint: "installer clang-format (paquet clang-tools)",
	},
	{
		Language: "cpp", Name: "C++",
		Commands: []FormatterCommand{
			{Command: "clang-format", Args: func(path string) []string { return []string{"--assume-filename=" + path} }},
		},
		InstallHint: "installer clang-format (paquet clang-tools)",
	},
	{
		Language: "python", Name: "Python",
		Commands: []FormatterCommand{
			{Command: "black", Args: func(string) []string { return []string{"-q", "-"} }},
			{Command: "ruff", Args: func(string) []string { return []string{"format", "--quiet", "-"} }},
			{Command: "autopep8", Args: func(string) []string { return []string{"-"} }},
		},
		InstallHint: "pip install black  ou  pip install ruff",
	},
	{
		Language: "js", Name: "JavaScript",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
		},
		InstallHint: "npm install -g prettier",
	},
	{
		Language: "ts", Name: "TypeScript",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
		},
		InstallHint: "npm install -g prettier",
	},
	{
		Language: "json", Name: "JSON",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
			{Command: "jq", Args: func(string) []string { return []string{"."} }},
		},
		InstallHint: "npm install -g prettier  ou  installer jq",
	},
	{
		Language: "css", Name: "CSS",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
		},
		InstallHint: "npm install -g prettier",
	},
	{
		Language: "html", Name: "HTML",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
		},
		InstallHint: "npm install -g prettier",
	},
	{
		Language: "yaml", Name: "YAML",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
			{Command: "yamlfmt", Args: func(string) []string { return []string{"-"} }},
		},
		InstallHint: "npm install -g prettier  ou  go install github.com/google/yamlfmt/cmd/yamlfmt@latest",
	},
	{
		Language: "markdown", Name: "Markdown",
		Commands: []FormatterCommand{
			{Command: "prettier", Args: func(path string) []string { return []string{"--stdin-filepath", path} }},
		},
		InstallHint: "npm install -g prettier",
	},
	{
		Language: "xml", Name: "XML",
		Commands: []FormatterCommand{
			{Command: "xmllint", Args: func(string) []string { return []string{"--format", "-"} }},
		},
		InstallHint: "installer libxml2 (xmllint)",
	},
	{
		Language: "shell", Name: "Shell",
		Commands: []FormatterCommand{
			{Command: "shfmt", Args: func(string) []string { return nil }},
		},
		InstallHint: "go install mvdan.cc/sh/v3/cmd/shfmt@latest",
	},
	{
		Language: "zig", Name: "Zig",
		Commands: []FormatterCommand{
			{Command: "zig", Args: func(string) []string { return []string{"fmt", "--stdin"} }},
		},
		InstallHint: "installer Zig (zig fmt est intégré)",
	},
	{
		Language: "lua", Name: "Lua",
		Commands: []FormatterCommand{
			{Command: "stylua", Args: func(string) []string { return []string{"-"} }},
		},
		InstallHint: "cargo install stylua",
	},
	{
		Language: "java", Name: "Java",
		Commands: []FormatterCommand{
			{Command: "google-java-format", Args: func(string) []string { return []string{"-"} }},
		},
		InstallHint: "installer google-java-format",
	},
	{
		Language: "dart", Name: "Dart",
		Commands: []FormatterCommand{
			{Command: "dart", Args: func(string) []string { return []string{"format"} }},
			{Command: "dartfmt", Args: func(string) []string { return nil }},
		},
		InstallHint: "installer le SDK Dart (dart format est intégré)",
	},
	{
		Language: "gleam", Name: "Gleam",
		Commands: []FormatterCommand{
			{Command: "gleam", Args: func(string) []string { return []string{"format", "--stdin"} }},
		},
		InstallHint: "installer Gleam (gleam format est intégré)",
	},
}

func formatterSpecForLanguage(language string) (FormatterSpec, bool) {
	for _, sp := range formatterSpecs {
		if sp.Language == language {
			return sp, true
		}
	}
	return FormatterSpec{}, false
}

// resolveFormatter choisit le premier formateur installé pour un langage.
func resolveFormatter(language, path string) (name, bin string, args []string, ok bool, hint string) {
	sp, found := formatterSpecForLanguage(language)
	if !found {
		return "", "", nil, false, ""
	}
	hint = sp.InstallHint
	for _, cand := range sp.Commands {
		if p, err := exec.LookPath(cand.Command); err == nil {
			var a []string
			if cand.Args != nil {
				a = cand.Args(path)
			}
			return cand.Command, p, a, true, hint
		}
	}
	if len(sp.Commands) > 0 {
		c := sp.Commands[0]
		if c.Args != nil {
			args = c.Args(path)
		}
		return c.Command, "", args, false, hint
	}
	return "", "", nil, false, hint
}

// formatterPlaceholderPath fabrique un chemin factice pour les formateurs
// qui en ont besoin (clang-format, prettier) quand le fichier n'est pas nommé.
func formatterPlaceholderPath(ed *Editor, language string) string {
	if ed != nil && ed.path != "" {
		return ed.path
	}
	ext := ""
	if def, ok := languageByID[language]; ok && len(def.Exts) > 0 {
		ext = def.Exts[0]
	}
	if ext == "" {
		ext = ".txt"
	}
	return "untitled" + ext
}

func runExternalFormatter(bin string, args []string, input string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return "", fmt.Errorf("%s", msg)
	}
	out := stdout.String()
	out = strings.ReplaceAll(out, "\r\n", "\n")
	return out, nil
}

// ---------- Application des édits LSP au texte ----------

func lineStartOffsets(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func offsetForUTF16Position(text string, starts []int, line, character int) int {
	if len(starts) == 0 {
		return 0
	}
	if line < 0 {
		line = 0
	}
	if line >= len(starts) {
		return len(text)
	}
	start := starts[line]
	end := len(text)
	if line+1 < len(starts) {
		end = starts[line+1]
	}
	// Exclut le saut de ligne final de la ligne.
	if end > start && end <= len(text) && text[end-1] == '\n' {
		end--
	}
	if character < 0 {
		character = 0
	}
	idx := start
	units := 0
	for idx < end && units < character {
		r, size := utf8.DecodeRuneInString(text[idx:end])
		u := 1
		if r > 0xFFFF {
			u = 2
		}
		if units+u > character {
			break
		}
		units += u
		idx += size
	}
	return idx
}

// applyLSPTextEdits applique des TextEdits LSP à un texte brut.
func applyLSPTextEdits(text string, edits []LSPTextEdit) string {
	if len(edits) == 0 {
		return text
	}
	starts := lineStartOffsets(text)
	type byteEdit struct {
		start, end int
		newText    string
	}
	converted := make([]byteEdit, 0, len(edits))
	for _, e := range edits {
		s := offsetForUTF16Position(text, starts, e.Range.Start.Line, e.Range.Start.Character)
		en := offsetForUTF16Position(text, starts, e.Range.End.Line, e.Range.End.Character)
		if en < s {
			s, en = en, s
		}
		converted = append(converted, byteEdit{start: s, end: en, newText: e.NewText})
	}
	sort.SliceStable(converted, func(i, j int) bool {
		if converted[i].start != converted[j].start {
			return converted[i].start > converted[j].start
		}
		return converted[i].end > converted[j].end
	})
	lastStart := len(text) + 1
	for _, e := range converted {
		if e.start < 0 {
			e.start = 0
		}
		if e.end > len(text) {
			e.end = len(text)
		}
		if e.start > e.end {
			continue
		}
		if e.end > lastStart {
			continue // chevauchement : on ignore l'édit le plus ancien
		}
		text = text[:e.start] + e.newText + text[e.end:]
		lastStart = e.start
	}
	return text
}

// ---------- Formatage asynchrone dans l'application ----------

type formatResult struct {
	editor        *Editor
	source        string
	formatted     string
	formatterName string
	err           error
	saveAfter     bool
	explicit      bool
}

// formatCurrentDocument lance le formatage du document courant.
// Retourne true si une opération asynchrone a été lancée.
func (s *AppState) formatCurrentDocument() bool {
	return s.startFormatting(false, true)
}

func (s *AppState) startFormatting(saveAfter, explicit bool) bool {
	if len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		return false
	}
	tab := s.tabs[s.currentTab]
	ed := tab.editor
	if s.formatting {
		return false
	}
	lang := ed.Language()
	path := formatterPlaceholderPath(ed, lang)
	name, bin, args, hasExternal, hint := resolveFormatter(lang, path)
	lsp, uri := ed.lspSnapshot()
	if lsp == nil && !hasExternal {
		if explicit {
			msg := fmt.Sprintf(tr("Aucun formateur installé pour %s.", "No formatter installed for %s."), langName(lang))
			if hint != "" {
				msg += "\n\n" + tr("Installation : ", "Install: ") + hint
			}
			if lang == "text" || lang == "" {
				msg = tr("Ce fichier n'a pas de formateur associé.", "This file has no associated formatter.")
			}
			s.alert(tr("Formatage", "Formatting"), msg)
		}
		return false
	}
	source := ed.FullText()
	ch := make(chan formatResult, 1)
	s.formatCh = ch
	s.formatting = true
	tabWidth := s.tabWidth
	go func() {
		res := formatResult{
			editor:    ed,
			source:    source,
			formatted: source,
			saveAfter: saveAfter,
			explicit:  explicit,
		}
		done := false
		var lspErr error
		if lsp != nil && lsp.IsAlive() && uri != "" {
			edits, err := lsp.RequestFormatting(uri, tabWidth)
			if err == nil {
				res.formatted = applyLSPTextEdits(source, edits)
				res.formatterName = "LSP"
				done = true
			} else {
				lspErr = err
			}
		}
		if !done && hasExternal {
			out, err := runExternalFormatter(bin, args, source)
			if err != nil {
				res.err = fmt.Errorf("%s: %s", name, err.Error())
			} else {
				res.formatted = out
				res.formatterName = name
			}
			done = true
		}
		if !done {
			if lspErr != nil {
				res.err = lspErr
			} else if hasExternal {
				res.err = fmt.Errorf("%s: %s", name, tr("échec du formatage", "formatting failed"))
			} else {
				res.err = fmt.Errorf("%s: %s", name, tr("non installé", "not installed"))
			}
		}
		ch <- res
	}()
	return true
}

func (s *AppState) pollFormatter() {
	if s.formatCh == nil {
		return
	}
	select {
	case res := <-s.formatCh:
		s.formatCh = nil
		s.formatting = false
		s.applyFormatResult(res)
	default:
	}
}

func (s *AppState) applyFormatResult(res formatResult) {
	ed := res.editor
	alive := false
	for _, tab := range s.tabs {
		if tab.editor == ed {
			alive = true
			break
		}
	}
	if !alive {
		return
	}
	if res.err != nil {
		if res.saveAfter {
			s.saveEditorRaw(ed)
		}
		if res.explicit {
			title := tr("Erreur de formatage", "Formatting error")
			s.alert(title, res.err.Error())
		}
		return
	}
	if ed.FullText() != res.source {
		// Le document a changé pendant le formatage : on ne l'écrase pas.
		if res.saveAfter {
			s.saveEditorRaw(ed)
		} else if res.explicit {
			s.alert(tr("Formatage", "Formatting"), tr("Le document a été modifié pendant le formatage ; réessayez.", "The document changed during formatting; please retry."))
		}
		return
	}
	if res.formatted != res.source {
		ed.ReplaceAllFormatted(res.formatted)
		ed.NotifyChange()
	}
	if res.saveAfter {
		s.saveEditorRaw(ed)
	}
}

// saveEditorRaw enregistre l'éditeur sans repasser par le formatage.
func (s *AppState) saveEditorRaw(ed *Editor) {
	if ed == nil || ed.path == "" || ed.isUntitled {
		return
	}
	if err := ed.Save(ed.path); err != nil {
		s.alert(tr("Erreur d'enregistrement", "Save error"), err.Error())
		return
	}
	s.savedAt = time.Now()
	ed.NotifySave()
	for _, tab := range s.tabs {
		if tab.editor == ed {
			tab.label = filepath.Base(ed.path)
			break
		}
	}
	s.notifyGitChanged()
}
