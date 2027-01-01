package main

import (
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// ---------- Autocomplétion LSP ----------

var libIndexReady atomic.Bool

func init() { OnLibraryIndexReady = func() { libIndexReady.Store(true) } }

type completionResult struct {
	seq         int
	editor      *Editor
	prefixStart int
	items       []LSPCompletionItem
	err         error
	explicit    bool
}

type completionState struct {
	editor      *Editor
	all         []LSPCompletionItem
	filtered    []LSPCompletionItem
	sel         int
	scroll      int
	visible     bool
	explicit    bool
	rect        sdl.Rect
	itemRects   []sdl.Rect
	visibleRows int
}

// fuzzySubsequence vérifie si tous les caractères de pattern apparaissent
// dans text, dans le même ordre (correspondance floue simple).
func fuzzySubsequence(text, pattern string) bool {
	if pattern == "" {
		return true
	}
	pi := 0
	for i := 0; i < len(text) && pi < len(pattern); i++ {
		if text[i] == pattern[pi] {
			pi++
		}
	}
	return pi == len(pattern)
}

func isCompletionTriggerChar(r rune) bool {
	switch r {
	case '.', ':', '/', '\\', '<', '>', '@', '#', '"', '\'':
		return true
	}
	return false
}

func (s *AppState) closeCompletion() {
	s.comp.visible = false
	s.comp.all = nil
	s.comp.filtered = nil
	s.comp.sel = 0
	s.comp.scroll = 0
	s.comp.itemRects = s.comp.itemRects[:0]
	s.compPending = false
	s.compSeq++
}

func editorCompletionPrefix(ed *Editor) (string, int) {
	if ed == nil {
		return "", 0
	}
	// Dans un contexte d'import, le préfixe couvre tout le chemin du module
	// (sys/socket.h, java.util, package:foo, std::...) et non seulement le
	// dernier identifiant.
	if ctx := completionLibraryContext(ed); ctx != nil {
		return ctx.Prefix, ctx.Start
	}
	start := ed.CompletionWordStart(ed.cursor)
	if start < 0 {
		start = 0
	}
	if start > ed.cursor {
		start = ed.cursor
	}
	b := ed.buffer.GetRange(start, ed.cursor-start)
	return string(b), start
}

func (s *AppState) completionPrefix(ed *Editor) (string, int) {
	return editorCompletionPrefix(ed)
}

// completionLocalItems fournit les mots-clés et les structures de contrôle
// (boucles, conditions, switch…) du langage courant. Les serveurs LSP
// n'incluent pas toujours ces éléments dans leurs réponses ; on les fusionne
// avec les suggestions du serveur (ou on les affiche seuls sans LSP).
func completionLocalItems(ed *Editor, explicit bool) []LSPCompletionItem {
	if ed == nil {
		return nil
	}
	if ctx := completionLibraryContext(ed); ctx != nil {
		if libs := completionLibraryItems(ed, ctx); len(libs) > 0 {
			return libs
		}
	}
	lang := ed.Language()
	def := languageByID[lang]
	if def == nil || def.ID == "text" {
		return nil
	}
	prefix, start := editorCompletionPrefix(ed)
	if len(prefix) == 0 && !explicit {
		return nil
	}
	// Pas de mots-clés locaux après un accès membre (a.b, a::b, #..., @...).
	if start > 0 {
		prev := string(ed.buffer.GetRange(start-1, 1))
		switch prev {
		case ".", ":", "#", "@":
			return nil
		}
	}
	items := make([]LSPCompletionItem, 0, len(def.Keywords)+8)
	words := make([]string, 0, len(def.Keywords))
	for w := range def.Keywords {
		if w != "" {
			words = append(words, w)
		}
	}
	sort.Strings(words)
	kwDetail := tr("mot-clé", "keyword")
	for _, w := range words {
		items = append(items, LSPCompletionItem{
			Label:      w,
			Kind:       14, // Keyword
			Detail:     kwDetail,
			InsertText: w,
		})
	}
	items = append(items, controlFlowSnippets(lang)...)
	return items
}

func completionSnippet(label, detail, insert string) LSPCompletionItem {
	return LSPCompletionItem{
		Label:      label,
		Kind:       15, // Snippet
		Detail:     detail,
		InsertText: insert,
	}
}

func controlFlowSnippets(lang string) []LSPCompletionItem {
	loop := tr("boucle", "loop")
	cond := tr("condition", "condition")
	sw := tr("aiguillage switch", "switch statement")
	sn := func(label, detail, insert string) LSPCompletionItem {
		return completionSnippet(label, detail, insert)
	}
	switch lang {
	case "go":
		return []LSPCompletionItem{
			sn("for i := 0; i < n; i++ { }", tr("boucle for", "for loop"), "for i := 0; i < n; i++ {\n\t\n}"),
			sn("for i, v := range items { }", tr("boucle range", "range loop"), "for i, v := range items {\n\t\n}"),
			sn("for condition { }", loop, "for condition {\n\t\n}"),
			sn("if condition { }", cond, "if condition {\n\t\n}"),
			sn("if condition { } else { }", tr("condition if/else", "if/else condition"), "if condition {\n\t\n} else {\n\t\n}"),
			sn("if err != nil { }", tr("gestion d'erreur", "error check"), "if err != nil {\n\t\n}"),
			sn("else if condition { }", tr("condition else if", "else if condition"), "else if condition {\n\t\n}"),
			sn("switch value { case ... }", sw, "switch value {\ncase 1:\n\t\n}"),
			sn("switch { case condition: }", tr("aiguillage switch", "switch statement"), "switch {\ncase condition:\n\t\n}"),
		}
	case "dart":
		return []LSPCompletionItem{
			sn("for (var i = 0; i < n; i++) { }", tr("boucle for", "for loop"), "for (var i = 0; i < n; i++) {\n  \n}"),
			sn("for (final item in items) { }", tr("boucle for-in", "for-in loop"), "for (final item in items) {\n  \n}"),
			sn("while (condition) { }", tr("boucle while", "while loop"), "while (condition) {\n  \n}"),
			sn("do { } while (condition);", tr("boucle do-while", "do-while loop"), "do {\n  \n} while (condition);"),
			sn("if (condition) { }", cond, "if (condition) {\n  \n}"),
			sn("if (condition) { } else { }", tr("condition if/else", "if/else condition"), "if (condition) {\n  \n} else {\n  \n}"),
			sn("else if (condition) { }", tr("condition else if", "else if condition"), "else if (condition) {\n  \n}"),
			sn("switch (value) { case ... }", sw, "switch (value) {\n  case 1:\n    \n    break;\n  default:\n    \n}"),
			sn("try { } catch (e) { }", tr("gestion d'erreur", "error handling"), "try {\n  \n} catch (e) {\n  \n}"),
		}
	case "python":
		return []LSPCompletionItem{
			sn("for i in range(n):", tr("boucle for", "for loop"), "for i in range(n):\n    \n"),
			sn("for item in items:", tr("boucle for-in", "for-in loop"), "for item in items:\n    \n"),
			sn("while condition:", tr("boucle while", "while loop"), "while condition:\n    \n"),
			sn("if condition:", cond, "if condition:\n    \n"),
			sn("if condition: else:", tr("condition if/else", "if/else condition"), "if condition:\n    \nelse:\n    \n"),
			sn("elif condition:", tr("condition elif", "elif condition"), "elif condition:\n    \n"),
			sn("match value:", tr("aiguillage match", "match statement"), "match value:\n    case _:\n        \n"),
			sn("try: except Exception as e:", tr("gestion d'erreur", "error handling"), "try:\n    \nexcept Exception as e:\n    \n"),
		}
	case "js", "ts":
		return []LSPCompletionItem{
			sn("for (let i = 0; i < n; i++) { }", tr("boucle for", "for loop"), "for (let i = 0; i < n; i++) {\n  \n}"),
			sn("for (const item of items) { }", tr("boucle for-of", "for-of loop"), "for (const item of items) {\n  \n}"),
			sn("while (condition) { }", tr("boucle while", "while loop"), "while (condition) {\n  \n}"),
			sn("do { } while (condition);", tr("boucle do-while", "do-while loop"), "do {\n  \n} while (condition);"),
			sn("if (condition) { }", cond, "if (condition) {\n  \n}"),
			sn("if (condition) { } else { }", tr("condition if/else", "if/else condition"), "if (condition) {\n  \n} else {\n  \n}"),
			sn("else if (condition) { }", tr("condition else if", "else if condition"), "else if (condition) {\n  \n}"),
			sn("switch (value) { case ... }", sw, "switch (value) {\n  case value:\n    \n    break;\n  default:\n    break;\n}"),
			sn("try { } catch (e) { }", tr("gestion d'erreur", "error handling"), "try {\n  \n} catch (e) {\n  \n}"),
		}
	case "rust":
		return []LSPCompletionItem{
			sn("for item in items { }", tr("boucle for", "for loop"), "for item in items {\n    \n}"),
			sn("while condition { }", tr("boucle while", "while loop"), "while condition {\n    \n}"),
			sn("loop { }", tr("boucle infinie", "infinite loop"), "loop {\n    \n}"),
			sn("if condition { }", cond, "if condition {\n    \n}"),
			sn("if condition { } else { }", tr("condition if/else", "if/else condition"), "if condition {\n    \n} else {\n    \n}"),
			sn("match value { }", tr("aiguillage match", "match statement"), "match value {\n    _ => {}\n}"),
		}
	case "zig":
		return []LSPCompletionItem{
			sn("for (items) |item| { }", tr("boucle for", "for loop"), "for (items) |item| {\n    \n}"),
			sn("while (condition) { }", tr("boucle while", "while loop"), "while (condition) {\n    \n}"),
			sn("if (condition) { }", cond, "if (condition) {\n    \n}"),
			sn("if (condition) { } else { }", tr("condition if/else", "if/else condition"), "if (condition) {\n    \n} else {\n    \n}"),
			sn("switch (value) { }", sw, "switch (value) {\n    else => {},\n}"),
		}
	case "kotlin":
		return []LSPCompletionItem{
			sn("for (item in items) { }", tr("boucle for", "for loop"), "for (item in items) {\n    \n}"),
			sn("while (condition) { }", tr("boucle while", "while loop"), "while (condition) {\n    \n}"),
			sn("if (condition) { } else { }", tr("condition if/else", "if/else condition"), "if (condition) {\n    \n} else {\n    \n}"),
			sn("when (value) { }", tr("aiguillage when", "when statement"), "when (value) {\n    else -> {}\n}"),
		}
	case "swift":
		return []LSPCompletionItem{
			sn("for item in items { }", tr("boucle for", "for loop"), "for item in items {\n    \n}"),
			sn("while condition { }", tr("boucle while", "while loop"), "while condition {\n    \n}"),
			sn("if condition { } else { }", tr("condition if/else", "if/else condition"), "if condition {\n    \n} else {\n    \n}"),
			sn("switch value { case ... }", sw, "switch value {\ncase .a:\n    \n}"),
		}
	case "ruby":
		return []LSPCompletionItem{
			sn("if condition ... end", cond, "if condition\n  \nend"),
			sn("if condition ... else ... end", tr("condition if/else", "if/else condition"), "if condition\n  \nelse\n  \nend"),
			sn("unless condition ... end", tr("condition unless", "unless condition"), "unless condition\n  \nend"),
			sn("while condition ... end", tr("boucle while", "while loop"), "while condition\n  \nend"),
			sn("case value when ... end", sw, "case value\nwhen value\n  \nend"),
			sn("each do |item| ... end", tr("boucle each", "each loop"), "each do |item|\n  \nend"),
		}
	case "lua":
		return []LSPCompletionItem{
			sn("for i = 1, n do ... end", tr("boucle for", "for loop"), "for i = 1, n do\n  \nend"),
			sn("for k, v in pairs(t) do ... end", tr("boucle for-in", "for-in loop"), "for k, v in pairs(t) do\n  \nend"),
			sn("while condition do ... end", tr("boucle while", "while loop"), "while condition do\n  \nend"),
			sn("if condition then ... end", cond, "if condition then\n  \nend"),
			sn("if condition then ... else ... end", tr("condition if/else", "if/else condition"), "if condition then\n  \nelse\n  \nend"),
		}
	case "shell":
		return []LSPCompletionItem{
			sn("if [ condition ]; then ... fi", cond, "if [ condition ]; then\n  \nfi"),
			sn("for item in *; do ... done", tr("boucle for", "for loop"), "for item in *; do\n  \ndone"),
			sn("while condition; do ... done", tr("boucle while", "while loop"), "while condition; do\n  \ndone"),
			sn("case $value in ... esac", sw, "case $value in\n  *)\n    \n    ;;\nesac"),
		}
	case "php":
		return []LSPCompletionItem{
			sn("foreach ($items as $item) { }", tr("boucle foreach", "foreach loop"), "foreach ($items as $item) {\n    \n}"),
			sn("for ($i = 0; $i < $n; $i++) { }", tr("boucle for", "for loop"), "for ($i = 0; $i < $n; $i++) {\n    \n}"),
			sn("while ($condition) { }", tr("boucle while", "while loop"), "while ($condition) {\n    \n}"),
			sn("if ($condition) { } else { }", tr("condition if/else", "if/else condition"), "if ($condition) {\n    \n} else {\n    \n}"),
			sn("switch ($value) { case ... }", sw, "switch ($value) {\n    case 1:\n        \n        break;\n}"),
		}
	case "gleam":
		return []LSPCompletionItem{
			sn("case value { ... }", tr("aiguillage case", "case expression"), "case value {\n  pattern -> result\n}"),
			sn("case value { True -> ... False -> ... }", tr("aiguillage booléen", "boolean case"), "case value {\n  True -> \n  False -> \n}"),
			sn("fn name(args) { }", tr("fonction", "function"), "fn name(args) {\n  \n}"),
			sn("pub fn name(args) { }", tr("fonction publique", "public function"), "pub fn name(args) {\n  \n}"),
			sn("type Name { }", tr("type personnalisé", "custom type"), "type Name {\n  Name(field: Type)\n}"),
			sn("use value <- result", tr("expression use", "use expression"), "use value <- result"),
		}
	case "c", "cpp", "csharp", "java":
		return []LSPCompletionItem{
			sn("for (int i = 0; i < n; i++) { }", tr("boucle for", "for loop"), "for (int i = 0; i < n; i++) {\n    \n}"),
			sn("while (condition) { }", tr("boucle while", "while loop"), "while (condition) {\n    \n}"),
			sn("do { } while (condition);", tr("boucle do-while", "do-while loop"), "do {\n    \n} while (condition);"),
			sn("if (condition) { }", cond, "if (condition) {\n    \n}"),
			sn("if (condition) { } else { }", tr("condition if/else", "if/else condition"), "if (condition) {\n    \n} else {\n    \n}"),
			sn("switch (value) { case ... }", sw, "switch (value) {\n    case 1:\n        break;\n    default:\n        break;\n}"),
		}
	}
	return nil
}

// mergeCompletionItems fusionne les suggestions LSP et locales sans doublons
// (les éléments du serveur sont prioritaires).
func mergeCompletionItems(primary, extra []LSPCompletionItem) []LSPCompletionItem {
	if len(extra) == 0 {
		return primary
	}
	seen := make(map[string]bool, len(primary)+len(extra))
	out := make([]LSPCompletionItem, 0, len(primary)+len(extra))
	add := func(it LSPCompletionItem) {
		label := strings.ToLower(strings.TrimSpace(it.Label))
		if label == "" || seen[label] {
			return
		}
		seen[label] = true
		out = append(out, it)
	}
	for _, it := range primary {
		add(it)
	}
	for _, it := range extra {
		add(it)
	}
	return out
}

// scheduleCompletion programme une requête de complétion après un court délai.
func (s *AppState) scheduleCompletion(ed *Editor, triggerKind int, triggerChar string, explicit bool, delay time.Duration) {
	if ed == nil || len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		return
	}
	if s.tabs[s.currentTab].editor != ed {
		return
	}
	s.compSeq++
	s.compPending = true
	s.compAt = time.Now().Add(delay)
	s.compTriggerKind = triggerKind
	s.compTriggerChar = triggerChar
	s.compExplicit = explicit
}

// tickCompletion lance la requête arrivée à échéance (ou applique les
// complétions locales quand aucun serveur LSP n'est disponible).
func (s *AppState) tickCompletion() {
	// Un index de bibliothèques vient d'arriver : actualise les suggestions.
	if libIndexReady.Swap(false) && len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
		if ed := s.tabs[s.currentTab].editor; completionLibraryContext(ed) != nil {
			s.scheduleCompletion(ed, 1, "", false, 0)
		}
	}
	if !s.compPending || time.Now().Before(s.compAt) {
		return
	}
	s.compPending = false
	if len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		return
	}
	ed := s.tabs[s.currentTab].editor
	lsp, uri := ed.lspSnapshot()
	line, char := ed.LSPCursorPosition()
	_, prefixStart := s.completionPrefix(ed)
	explicit := s.compExplicit
	localItems := completionLocalItems(ed, explicit)
	if lsp == nil || uri == "" {
		if len(localItems) == 0 {
			if explicit {
				lang := ed.Language()
				msg := tr("Aucun serveur LSP actif pour ce fichier.", "No active LSP server for this file.")
				if lang != "" {
					msg += "\n" + tr("Langage : ", "Language: ") + langName(lang)
				}
				s.alert(tr("Autocomplétion", "Autocompletion"), msg)
			}
			return
		}
		_, curStart := s.completionPrefix(ed)
		if curStart != prefixStart {
			return
		}
		s.comp.editor = ed
		s.comp.all = localItems
		s.comp.explicit = explicit
		s.comp.sel = 0
		s.comp.scroll = 0
		s.refreshCompletionFilter()
		return
	}
	seq := s.compSeq
	kind := s.compTriggerKind
	tchar := s.compTriggerChar
	ch := make(chan completionResult, 1)
	s.compCh = ch
	go func() {
		items, err := lsp.RequestCompletion(uri, line, char, kind, tchar)
		ch <- completionResult{
			seq:         seq,
			editor:      ed,
			prefixStart: prefixStart,
			items:       items,
			err:         err,
			explicit:    explicit,
		}
	}()
}

func (s *AppState) pollCompletion() {
	if s.compCh == nil {
		return
	}
	select {
	case res := <-s.compCh:
		s.compCh = nil
		if res.seq != s.compSeq {
			return
		}
		if res.editor == nil || len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
			return
		}
		if s.tabs[s.currentTab].editor != res.editor {
			return
		}
		// Vérifie que le curseur n'a pas changé de contexte depuis la requête.
		if _, curStart := s.completionPrefix(res.editor); curStart != res.prefixStart {
			return
		}
		localItems := completionLocalItems(res.editor, res.explicit)
		if res.err != nil {
			if len(localItems) == 0 {
				if res.explicit {
					s.alert(tr("Autocomplétion", "Autocompletion"), res.err.Error())
				}
				return
			}
		}
		items := mergeCompletionItems(res.items, localItems)
		if len(items) == 0 {
			return
		}
		s.comp.editor = res.editor
		s.comp.all = items
		s.comp.explicit = res.explicit
		s.comp.sel = 0
		s.comp.scroll = 0
		s.refreshCompletionFilter()
	default:
	}
}

// refreshCompletionFilter recompute la liste filtrée à partir du préfixe courant.
func (s *AppState) refreshCompletionFilter() {
	ed := s.comp.editor
	if ed == nil {
		s.comp.visible = false
		s.comp.filtered = nil
		return
	}
	prefix, _ := s.completionPrefix(ed)
	p := strings.ToLower(prefix)
	type scored struct {
		item  LSPCompletionItem
		score int
	}
	scoredItems := make([]scored, 0, len(s.comp.all))
	for _, it := range s.comp.all {
		label := it.Label
		filterText := it.FilterText
		if filterText == "" {
			filterText = label
		}
		ll := strings.ToLower(label)
		lf := strings.ToLower(filterText)
		score := -1
		switch {
		case p == "" || ll == p || lf == p:
			score = 0
		case strings.HasPrefix(ll, p) || strings.HasPrefix(lf, p):
			score = 1
		case strings.Contains(ll, p) || strings.Contains(lf, p):
			score = 2
		case fuzzySubsequence(ll, p) || fuzzySubsequence(lf, p):
			score = 3
		}
		if score >= 0 {
			scoredItems = append(scoredItems, scored{item: it, score: score})
		}
	}
	sort.SliceStable(scoredItems, func(i, j int) bool {
		a, b := scoredItems[i], scoredItems[j]
		if a.score != b.score {
			return a.score < b.score
		}
		sa, sb := a.item.SortText, b.item.SortText
		if sa != "" && sb != "" && sa != sb {
			return sa < sb
		}
		if len(a.item.Label) != len(b.item.Label) {
			return len(a.item.Label) < len(b.item.Label)
		}
		return a.item.Label < b.item.Label
	})
	filtered := make([]LSPCompletionItem, len(scoredItems))
	for i, sc := range scoredItems {
		filtered[i] = sc.item
	}
	s.comp.filtered = filtered
	if len(filtered) == 0 {
		s.comp.visible = false
		s.comp.itemRects = s.comp.itemRects[:0]
		return
	}
	if s.comp.sel >= len(filtered) {
		s.comp.sel = 0
	}
	if s.comp.sel < 0 {
		s.comp.sel = 0
	}
	if s.comp.scroll > s.comp.sel {
		s.comp.scroll = s.comp.sel
	}
	s.comp.visible = true
}

// afterEditorTyped est appelée après l'insertion de texte dans l'éditeur.
func (s *AppState) afterEditorTyped(ed *Editor, txt string) {
	if ed == nil || len(txt) == 0 {
		return
	}
	r, _ := utf8.DecodeLastRuneInString(txt)
	if r == ' ' {
		if s.comp.visible && s.comp.editor == ed {
			s.closeCompletion()
		}
		if completionLibraryContext(ed) != nil {
			s.scheduleCompletion(ed, 2, " ", false, 25*time.Millisecond)
		}
		return
	}
	if s.comp.visible && s.comp.editor == ed {
		if len(txt) == 1 && isCompletionIdentRune(r) {
			s.refreshCompletionFilter()
			// Rafraîchit aussi les suggestions serveur en arrière-plan.
			s.scheduleCompletion(ed, 1, "", false, 140*time.Millisecond)
			return
		}
		s.closeCompletion()
	}
	if isCompletionTriggerChar(r) {
		s.scheduleCompletion(ed, 2, string(r), false, 25*time.Millisecond)
		return
	}
	if isCompletionIdentRune(r) {
		prefix, _ := s.completionPrefix(ed)
		if len(prefix) >= 1 {
			s.scheduleCompletion(ed, 1, "", false, 120*time.Millisecond)
		}
	}
}

// afterEditorEditForCompletion met à jour la popup après suppression / édition.
func (s *AppState) afterEditorEditForCompletion(ed *Editor) {
	if ed == nil {
		return
	}
	if s.comp.visible && s.comp.editor == ed {
		s.refreshCompletionFilter()
		if !s.comp.visible {
			prefix, _ := s.completionPrefix(ed)
			if prefix != "" {
				s.scheduleCompletion(ed, 1, "", false, 120*time.Millisecond)
			}
		}
		return
	}
	prefix, _ := s.completionPrefix(ed)
	if len(prefix) >= 1 {
		s.scheduleCompletion(ed, 1, "", false, 120*time.Millisecond)
	}
}

func (s *AppState) completionMove(delta int) {
	n := len(s.comp.filtered)
	if n == 0 {
		s.closeCompletion()
		return
	}
	sel := s.comp.sel + delta
	if sel < 0 {
		sel = n - 1
	}
	if sel >= n {
		sel = 0
	}
	s.comp.sel = sel
}

func (s *AppState) completionPage(delta int) {
	n := len(s.comp.filtered)
	if n == 0 {
		s.closeCompletion()
		return
	}
	rows := s.comp.visibleRows
	if rows < 1 {
		rows = 8
	}
	sel := s.comp.sel + delta*rows
	if sel < 0 {
		sel = 0
	}
	if sel >= n {
		sel = n - 1
	}
	s.comp.sel = sel
}

// stripSnippet transforme un snippet LSP simple en texte brut insérable.
func stripSnippet(s string) string {
	if !strings.ContainsAny(s, "$\\") {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			out.WriteByte(s[i+1])
			i += 2
			continue
		}
		if c == '$' && i+1 < len(s) {
			next := s[i+1]
			if next == '{' {
				j := strings.IndexByte(s[i+2:], '}')
				if j >= 0 {
					inner := s[i+2 : i+2+j]
					if strings.HasPrefix(inner, "TM_") {
						// Variable de transformation : ignorée.
						inner = ""
					} else {
						// Sépare l'index du placeholder du reste (${1:...}, ${1|a,b|}, ${1}).
						k := 0
						for k < len(inner) && inner[k] >= '0' && inner[k] <= '9' {
							k++
						}
						rest := inner[k:]
						switch {
						case strings.HasPrefix(rest, ":"):
							inner = rest[1:]
						case strings.HasPrefix(rest, "|") && strings.HasSuffix(rest, "|") && len(rest) >= 2:
							inner = strings.Split(rest[1:len(rest)-1], ",")[0]
						case k > 0:
							inner = ""
						}
					}
					out.WriteString(inner)
					i = i + 2 + j + 1
					continue
				}
			} else if next >= '0' && next <= '9' {
				i += 2
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					i++
				}
				continue
			}
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

func (s *AppState) acceptCompletion() {
	ed := s.comp.editor
	if ed == nil || len(s.comp.filtered) == 0 || s.comp.sel < 0 || s.comp.sel >= len(s.comp.filtered) {
		s.closeCompletion()
		return
	}
	if len(s.tabs) == 0 || s.tabs[s.currentTab].editor != ed {
		s.closeCompletion()
		return
	}
	item := s.comp.filtered[s.comp.sel]
	_, prefixStart := s.completionPrefix(ed)
	cursor := ed.cursor
	text := item.InsertText
	if text == "" {
		text = item.Label
	}
	if item.InsertTextFormat == 2 {
		text = stripSnippet(text)
	}
	start := -1
	end := -1
	if item.TextEdit != nil {
		if item.InsertTextFormat == 2 {
			text = stripSnippet(item.TextEdit.NewText)
		} else {
			text = item.TextEdit.NewText
		}
		start = ed.OffsetForLSPPosition(item.TextEdit.Range.Start.Line, item.TextEdit.Range.Start.Character)
		end = ed.OffsetForLSPPosition(item.TextEdit.Range.End.Line, item.TextEdit.Range.End.Character)
		// Plage incohérente ou passée derrière le curseur : repli sur le préfixe.
		if start < 0 || end < 0 || end < start || start > cursor {
			start = prefixStart
			end = cursor
		} else {
			// Les lettres déjà tapées avant le curseur doivent être remplacées :
			// le TextEdit du serveur peut avoir été calculé pour un préfixe plus court.
			if start > prefixStart {
				start = prefixStart
			}
			if end < cursor {
				end = cursor
			}
		}
	}
	if start < 0 || end < 0 {
		start = prefixStart
		end = cursor
	}
	if start > end {
		start, end = end, start
	}
	s.closeCompletion()
	ed.ReplaceRange(start, end, text)
	ed.EnsureCursorVisible(s.visibleLines)
	ed.NotifyChange()
	// Après un dossier (sys/), propose aussitôt son contenu.
	if strings.HasSuffix(text, "/") {
		s.scheduleCompletion(ed, 2, "/", false, 25*time.Millisecond)
	}
}

func (s *AppState) completionMouseDown(x, y int32, button uint8) bool {
	if !s.comp.visible || button != sdl.BUTTON_LEFT {
		return false
	}
	if !hit(s.comp.rect, x, y) {
		s.closeCompletion()
		return false
	}
	for i, r := range s.comp.itemRects {
		if hit(r, x, y) {
			s.comp.sel = s.comp.scroll + i
			if s.comp.sel >= len(s.comp.filtered) {
				s.comp.sel = len(s.comp.filtered) - 1
			}
			s.acceptCompletion()
			return true
		}
	}
	return true
}

func (s *AppState) completionWheel(amount int32) bool {
	if !s.comp.visible || amount == 0 {
		return false
	}
	if !hit(s.comp.rect, s.mouseX, s.mouseY) {
		return false
	}
	maxScroll := len(s.comp.filtered) - s.comp.visibleRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.comp.scroll -= int(amount * 3)
	if s.comp.scroll < 0 {
		s.comp.scroll = 0
	}
	if s.comp.scroll > maxScroll {
		s.comp.scroll = maxScroll
	}
	return true
}

func completionKindGlyph(kind int) (string, sdl.Color) {
	switch kind {
	case 2, 3, 4: // Method, Function, Constructor
		return "ƒ", currentTheme.Accent
	case 5, 10: // Field, Property
		return "▪", currentTheme.Type
	case 6: // Variable
		return "x", currentTheme.String
	case 7, 8, 22, 25: // Class, Interface, Struct, TypeParameter
		return "T", currentTheme.Type
	case 9, 17, 19: // Module, File, Folder
		return "▸", currentTheme.TextDim
	case 13, 20, 21: // Enum, EnumMember, Constant
		return "E", currentTheme.Number
	case 14: // Keyword
		return "K", currentTheme.Keyword
	case 15: // Snippet
		return "S", currentTheme.String
	case 24: // Operator
		return "±", currentTheme.Warning
	default:
		return "•", currentTheme.TextDim
	}
}

func (s *AppState) drawCompletion(r *sdl.Renderer) {
	if !s.comp.visible || len(s.comp.filtered) == 0 || s.font == nil {
		return
	}
	items := s.comp.filtered
	rowH := s.lineH + 4
	maxRows := 8
	// Réduit la hauteur si l'écran est petit, sans mémoriser une taille trop
	// petite qui resterait bloquée après un filtrage.
	availBelow := (s.winH - STATUSBAR_H - BOTTOMTABS_H - 4) - (s.cursorRect.Y + s.cursorRect.H + 2)
	availAbove := s.cursorRect.Y - (TOPBAR_H + FILEBAR_H + 2)
	avail := availBelow
	if availAbove > avail {
		avail = availAbove
	}
	if maxBySpace := int((avail - 8) / rowH); maxBySpace > 0 && maxBySpace < maxRows {
		maxRows = maxBySpace
	}
	if maxRows > len(items) {
		maxRows = len(items)
	}
	if maxRows < 1 {
		maxRows = 1
	}
	if s.comp.scroll < 0 {
		s.comp.scroll = 0
	}
	if s.comp.sel < s.comp.scroll {
		s.comp.scroll = s.comp.sel
	}
	if s.comp.sel >= s.comp.scroll+maxRows {
		s.comp.scroll = s.comp.sel - maxRows + 1
	}
	maxScroll := len(items) - maxRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if s.comp.scroll > maxScroll {
		s.comp.scroll = maxScroll
	}
	start := s.comp.scroll
	end := start + maxRows
	if end > len(items) {
		end = len(items)
	}
	s.comp.visibleRows = end - start

	// Largeur de la popup en fonction des libellés.
	w := int32(240)
	for i := start; i < end; i++ {
		tw := textWidth(s.font, items[i].Label) + 80
		if items[i].Detail != "" {
			tw += textWidth(s.font, items[i].Detail) + 12
			if tw > 420 {
				tw = 420
			}
		}
		if tw > w {
			w = tw
		}
	}
	if w > 460 {
		w = 460
	}
	if w > s.winW-16 {
		w = s.winW - 16
	}
	if w < 160 {
		w = 160
	}
	h := int32(end-start)*rowH + 8

	x := s.cursorRect.X
	y := s.cursorRect.Y + s.cursorRect.H + 2
	if y+h > s.winH-STATUSBAR_H-BOTTOMTABS_H-4 {
		y = s.cursorRect.Y - h - 2
	}
	if y < TOPBAR_H+FILEBAR_H+2 {
		y = TOPBAR_H + FILEBAR_H + 2
	}
	if x+w > s.winW-8 {
		x = s.winW - w - 8
	}
	if x < 8 {
		x = 8
	}
	rect := sdl.Rect{X: x, Y: y, W: w, H: h}
	s.comp.rect = rect

	drawShadowRect(r, rect, RADIUS_SM, 110)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, rect, RADIUS_SM)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, rect, RADIUS_SM)

	s.comp.itemRects = s.comp.itemRects[:0]
	oldClip := saveRenderClip(r)
	clip := sdl.Rect{X: rect.X + 2, Y: rect.Y + 3, W: rect.W - 4, H: rect.H - 6}
	_ = r.SetClipRect(&clip)
	for idx := start; idx < end; idx++ {
		row := idx - start
		it := items[idx]
		rr := sdl.Rect{X: rect.X + 3, Y: rect.Y + 4 + int32(row)*rowH, W: rect.W - 6, H: rowH}
		s.comp.itemRects = append(s.comp.itemRects, rr)
		if idx == s.comp.sel {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, rr, 4)
		}
		glyph, gcol := completionKindGlyph(it.Kind)
		txtCol := currentTheme.Text
		sameCol := currentTheme.TextDim
		if idx == s.comp.sel {
			txtCol = contrastText(currentTheme.Accent)
			gcol = txtCol
			sameCol = txtCol
		}
		drawText(r, s.font, rr.X+8, rr.Y+2, glyph, gcol)
		label := it.Label
		maxLabelW := rr.W - 38
		if it.Detail != "" {
			maxLabelW = rr.W - 140
		}
		if maxLabelW < 40 {
			maxLabelW = 40
		}
		label = truncateToWidth(s.font, label, maxLabelW)
		drawText(r, s.font, rr.X+26, rr.Y+2, label, txtCol)
		if it.Detail != "" {
			lw := textWidth(s.font, label)
			detail := truncateToWidth(s.font, it.Detail, rr.W-lw-40)
			drawText(r, s.font, rr.X+26+lw+10, rr.Y+2, detail, sameCol)
		}
	}
	restoreRenderClip(r, oldClip)

	if maxScroll > 0 {
		trackH := rect.H - 8
		thumbH := trackH * int32(maxRows) / int32(len(items))
		if thumbH < 14 {
			thumbH = 14
		}
		thumbY := rect.Y + 4 + (trackH-thumbH)*int32(s.comp.scroll)/int32(maxScroll)
		setColor(r, currentTheme.Accent)
		fillRoundRect(r, sdl.Rect{X: rect.X + rect.W - 5, Y: thumbY, W: 3, H: thumbH}, 2)
	}
}

func truncateToWidth(font *ttf.Font, text string, maxW int32) string {
	if maxW <= 0 || font == nil {
		return ""
	}
	if textWidth(font, text) <= maxW {
		return text
	}
	// Coupe par runes et ajoute une ellipsis.
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + "…"
		if textWidth(font, cand) <= maxW {
			return cand
		}
	}
	return "…"
}
