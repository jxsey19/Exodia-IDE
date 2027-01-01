package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type UndoOp struct {
	pos          int
	deletedText  string
	insertedText string
	cursorBefore int
	cursorAfter  int
}

type Editor struct {
	buffer     *Buffer
	path       string
	modified   bool
	isUntitled bool

	cursor     int
	anchor     int
	desiredCol int
	scrollY    int

	lineStarts []int

	// Langage forcé manuellement ("" = détection automatique par extension).
	lang string

	// Cache d'états de lignes pour la coloration syntaxique.
	syntaxLang string
	lineStates []LineState

	undoStack []UndoOp
	redoStack []UndoOp

	lastSaveTime time.Time

	lspMu       sync.Mutex
	lspClient   *LSPClient
	lspURI      string
	lspSyncCh   chan string
	lspStarting bool
	lspPending  *string
	lspVersion  int
	lspGen      uint64
}

func NewEditor() *Editor {
	return &Editor{
		buffer:       NewBuffer(),
		isUntitled:   true,
		lineStarts:   []int{0},
		lastSaveTime: time.Now(),
	}
}

func (e *Editor) Language() string {
	if e.lang != "" {
		return e.lang
	}
	return detectLang(e.path)
}

func (e *Editor) LanguageName() string {
	return langName(e.Language())
}

// SetLanguage force le langage du document ("" = auto).
func (e *Editor) SetLanguage(id string) {
	if e.lang == id {
		return
	}
	e.lang = id
	e.resetSyntax()
	e.detachLSP()
	e.AttachLSP(e.lspRootDir())
}

// SetLanguageAndPath force la langue et met à jour le chemin du document en
// une seule opération (renommage d'extension), sans réattacher le LSP deux fois.
func (e *Editor) SetLanguageAndPath(id, path string) {
	if e.lang == id && e.path == path {
		return
	}
	e.lang = id
	if path != "" {
		e.path = path
		e.isUntitled = false
	}
	e.resetSyntax()
	e.detachLSP()
	e.AttachLSP(e.lspRootDir())
}

// ---------- Index de lignes ----------

func (e *Editor) RebuildLineIndex() {
	content := e.buffer.GetRange(0, e.buffer.size)
	starts := make([]int, 0, len(e.lineStarts)+8)
	if cap(e.lineStarts) > 0 {
		starts = e.lineStarts[:0]
	}
	starts = append(starts, 0)
	for i, b := range content {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	e.lineStarts = starts
}

func (e *Editor) lineIndexAt(pos int) int {
	if pos < 0 {
		pos = 0
	}
	lo, hi := 0, len(e.lineStarts)
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if e.lineStarts[mid] <= pos {
			lo = mid
		} else {
			hi = mid
		}
	}
	if lo < 0 {
		lo = 0
	}
	return lo
}

func (e *Editor) CursorLine() int {
	return e.lineIndexAt(e.cursor)
}

// CursorCol retourne la colonne en runes (pas en octets) du curseur.
func (e *Editor) CursorCol() int {
	return e.columnAt(e.cursor)
}

func (e *Editor) columnAt(pos int) int {
	line := e.lineIndexAt(pos)
	start := e.lineStarts[line]
	if pos > e.buffer.size {
		pos = e.buffer.size
	}
	if pos <= start {
		return 0
	}
	return utf8.RuneCount(e.buffer.GetRange(start, pos-start))
}

func (e *Editor) LineEnd(line int) int {
	if line < 0 || line >= len(e.lineStarts) {
		return e.buffer.size
	}
	if line+1 < len(e.lineStarts) {
		return e.lineStarts[line+1] - 1
	}
	return e.buffer.size
}

func (e *Editor) LineText(line int) string {
	if line < 0 || line >= len(e.lineStarts) {
		return ""
	}
	s := e.lineStarts[line]
	en := e.LineEnd(line)
	if en <= s {
		return ""
	}
	return string(e.buffer.GetRange(s, en-s))
}

func (e *Editor) lineBytes(line int) []byte {
	if line < 0 || line >= len(e.lineStarts) {
		return nil
	}
	s := e.lineStarts[line]
	en := e.LineEnd(line)
	if en <= s {
		return nil
	}
	return e.buffer.GetRange(s, en-s)
}

func (e *Editor) markEdit(pos int) {
	if pos < 0 {
		pos = 0
	}
	if pos > e.buffer.size {
		pos = e.buffer.size
	}
	line := e.lineIndexAt(pos)
	e.invalidateLineStatesFrom(line)
}

// ---------- Runes / déplacements ----------

func (e *Editor) prevRunePos(pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos > e.buffer.size {
		pos = e.buffer.size
	}
	pos--
	for pos > 0 {
		b := e.buffer.CharAt(pos)
		if b&0xC0 != 0x80 {
			break
		}
		pos--
	}
	return pos
}

func (e *Editor) nextRunePos(pos int) int {
	if pos < 0 {
		pos = 0
	}
	if pos >= e.buffer.size {
		return e.buffer.size
	}
	pos++
	for pos < e.buffer.size {
		b := e.buffer.CharAt(pos)
		if b&0xC0 != 0x80 {
			break
		}
		pos++
	}
	return pos
}

func (e *Editor) HasSelection() bool { return e.cursor != e.anchor }

func (e *Editor) SelectionRange() (int, int) {
	if e.anchor <= e.cursor {
		return e.anchor, e.cursor
	}
	return e.cursor, e.anchor
}

func (e *Editor) syncDesiredCol() {
	e.desiredCol = e.columnAt(e.cursor)
}

func (e *Editor) posAtColumn(line, col int) int {
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		return e.buffer.size
	}
	if col < 0 {
		col = 0
	}
	start := e.lineStarts[line]
	end := e.LineEnd(line)
	pos := start
	c := 0
	for pos < end && c < col {
		pos = e.nextRunePos(pos)
		c++
	}
	if pos > end {
		pos = end
	}
	return pos
}

// ---------- Undo / Redo ----------

func (e *Editor) pushUndo(op UndoOp) {
	e.undoStack = append(e.undoStack, op)
	if len(e.undoStack) > 2000 {
		copy(e.undoStack, e.undoStack[len(e.undoStack)-2000:])
		e.undoStack = e.undoStack[:2000]
	}
	e.redoStack = e.redoStack[:0]
}

func (e *Editor) applyReverse(op UndoOp) {
	if len(op.insertedText) > 0 {
		e.buffer.Delete(op.pos, len(op.insertedText))
	}
	if len(op.deletedText) > 0 {
		e.buffer.Insert(op.pos, []byte(op.deletedText))
	}
}

func (e *Editor) applyForward(op UndoOp) {
	if len(op.deletedText) > 0 {
		e.buffer.Delete(op.pos, len(op.deletedText))
	}
	if len(op.insertedText) > 0 {
		e.buffer.Insert(op.pos, []byte(op.insertedText))
	}
}

func (e *Editor) Undo() {
	if len(e.undoStack) == 0 {
		return
	}
	op := e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	e.markEdit(op.pos)
	e.applyReverse(op)
	e.cursor = op.cursorBefore
	if e.cursor < 0 || e.cursor > e.buffer.size {
		e.cursor = op.pos
	}
	e.anchor = e.cursor
	e.redoStack = append(e.redoStack, op)
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func (e *Editor) Redo() {
	if len(e.redoStack) == 0 {
		return
	}
	op := e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	e.markEdit(op.pos)
	e.applyForward(op)
	e.cursor = op.cursorAfter
	if e.cursor < 0 || e.cursor > e.buffer.size {
		e.cursor = op.pos + len(op.insertedText)
	}
	e.anchor = e.cursor
	e.undoStack = append(e.undoStack, op)
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

// ---------- Insertions / suppressions ----------

func (e *Editor) InsertText(text string) {
	if len(text) == 0 {
		return
	}
	cursorBefore := e.cursor
	if e.HasSelection() {
		s, en := e.SelectionRange()
		deleted := string(e.buffer.GetRange(s, en-s))
		e.markEdit(s)
		e.buffer.Delete(s, en-s)
		e.buffer.Insert(s, []byte(text))
		e.cursor = s + len(text)
		e.anchor = e.cursor
		e.pushUndo(UndoOp{pos: s, deletedText: deleted, insertedText: text, cursorBefore: cursorBefore, cursorAfter: e.cursor})
	} else {
		pos := e.cursor
		e.markEdit(pos)
		e.buffer.Insert(pos, []byte(text))
		e.cursor = pos + len(text)
		e.anchor = e.cursor
		e.pushUndo(UndoOp{pos: pos, insertedText: text, cursorBefore: cursorBefore, cursorAfter: e.cursor})
	}
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

// insertWithCursor insère du texte et place le curseur à un offset donné dans
// le texte inséré (utile pour l'auto-indentation et les paires de caractères).
func (e *Editor) insertWithCursor(text string, cursorOffset int) {
	if len(text) == 0 {
		return
	}
	if cursorOffset < 0 {
		cursorOffset = 0
	}
	if cursorOffset > len(text) {
		cursorOffset = len(text)
	}
	cursorBefore := e.cursor
	pos := e.cursor
	deleted := ""
	if e.HasSelection() {
		s, en := e.SelectionRange()
		deleted = string(e.buffer.GetRange(s, en-s))
		pos = s
	}
	e.markEdit(pos)
	if deleted != "" {
		e.buffer.Delete(pos, len(deleted))
	}
	e.buffer.Insert(pos, []byte(text))
	e.cursor = pos + cursorOffset
	e.anchor = e.cursor
	e.pushUndo(UndoOp{pos: pos, deletedText: deleted, insertedText: text, cursorBefore: cursorBefore, cursorAfter: e.cursor})
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func (e *Editor) DeleteBack() {
	if e.HasSelection() {
		s, en := e.SelectionRange()
		deleted := string(e.buffer.GetRange(s, en-s))
		cursorBefore := e.cursor
		e.markEdit(s)
		e.buffer.Delete(s, en-s)
		e.cursor = s
		e.anchor = s
		e.pushUndo(UndoOp{pos: s, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: s})
	} else if e.cursor > 0 {
		prev := e.prevRunePos(e.cursor)
		// Supprime une paire vide ( ) { } [ ] " " ' ' d'un seul geste.
		if prev != e.cursor && e.cursor < e.buffer.size {
			p := e.buffer.CharAt(prev)
			n := e.buffer.CharAt(e.cursor)
			if (p == '(' && n == ')') || (p == '{' && n == '}') || (p == '[' && n == ']') ||
				(p == '"' && n == '"') || (p == '\'' && n == '\'') {
				next := e.nextRunePos(e.cursor)
				deleted := string(e.buffer.GetRange(prev, next-prev))
				cursorBefore := e.cursor
				e.markEdit(prev)
				e.buffer.Delete(prev, next-prev)
				e.cursor = prev
				e.anchor = prev
				e.pushUndo(UndoOp{pos: prev, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: prev})
				e.modified = true
				e.RebuildLineIndex()
				e.syncDesiredCol()
				return
			}
		}
		deleted := string(e.buffer.GetRange(prev, e.cursor-prev))
		cursorBefore := e.cursor
		e.markEdit(prev)
		e.buffer.Delete(prev, e.cursor-prev)
		e.cursor = prev
		e.anchor = prev
		e.pushUndo(UndoOp{pos: prev, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: prev})
	} else {
		return
	}
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func isWordSep(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '/', '\\', '.', ',', ';', ':', '(', ')', '{', '}', '[', ']',
		'"', '\'', '`', '+', '-', '*', '=', '<', '>', '!', '&', '|', '?', '%', '^', '~', '@', '#':
		return true
	}
	return false
}

func (e *Editor) DeleteWordBack() {
	if e.HasSelection() {
		e.DeleteBack()
		return
	}
	if e.cursor == 0 {
		return
	}
	pos := e.cursor
	for pos > 0 {
		p := e.prevRunePos(pos)
		if !isWordSep(e.buffer.CharAt(p)) {
			break
		}
		pos = p
	}
	for pos > 0 {
		p := e.prevRunePos(pos)
		if isWordSep(e.buffer.CharAt(p)) {
			break
		}
		pos = p
	}
	if pos == e.cursor {
		pos = e.prevRunePos(e.cursor)
	}
	deleted := string(e.buffer.GetRange(pos, e.cursor-pos))
	cursorBefore := e.cursor
	e.markEdit(pos)
	e.buffer.Delete(pos, e.cursor-pos)
	e.cursor = pos
	e.anchor = pos
	e.pushUndo(UndoOp{pos: pos, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: pos})
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func (e *Editor) DeleteWordForward() {
	if e.HasSelection() {
		e.DeleteBack()
		return
	}
	if e.cursor >= e.buffer.size {
		return
	}
	end := e.cursor
	for end < e.buffer.size && !isWordSep(e.buffer.CharAt(end)) {
		end = e.nextRunePos(end)
	}
	for end < e.buffer.size && isWordSep(e.buffer.CharAt(end)) && e.buffer.CharAt(end) != '\n' {
		end = e.nextRunePos(end)
	}
	deleted := string(e.buffer.GetRange(e.cursor, end-e.cursor))
	cursorBefore := e.cursor
	e.markEdit(e.cursor)
	e.buffer.Delete(e.cursor, end-e.cursor)
	e.pushUndo(UndoOp{pos: e.cursor, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: e.cursor})
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func (e *Editor) DeleteForward() {
	if e.HasSelection() {
		s, en := e.SelectionRange()
		deleted := string(e.buffer.GetRange(s, en-s))
		cursorBefore := e.cursor
		e.markEdit(s)
		e.buffer.Delete(s, en-s)
		e.cursor = s
		e.anchor = s
		e.pushUndo(UndoOp{pos: s, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: s})
	} else if e.cursor < e.buffer.size {
		next := e.nextRunePos(e.cursor)
		deleted := string(e.buffer.GetRange(e.cursor, next-e.cursor))
		e.markEdit(e.cursor)
		e.buffer.Delete(e.cursor, next-e.cursor)
		e.pushUndo(UndoOp{pos: e.cursor, deletedText: deleted, cursorBefore: e.cursor, cursorAfter: e.cursor})
	} else {
		return
	}
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

// ReplaceRange remplace [start, end) par text (utilisé par la complétion et le formatage).
func (e *Editor) ReplaceRange(start, end int, text string) {
	if start < 0 {
		start = 0
	}
	if end > e.buffer.size {
		end = e.buffer.size
	}
	if start > e.buffer.size {
		start = e.buffer.size
	}
	if end < start {
		start, end = end, start
	}
	if start == end && text == "" {
		return
	}
	deleted := string(e.buffer.GetRange(start, end-start))
	cursorBefore := e.cursor
	e.markEdit(start)
	if end > start {
		e.buffer.Delete(start, end-start)
	}
	if text != "" {
		e.buffer.Insert(start, []byte(text))
	}
	e.cursor = start + len(text)
	e.anchor = e.cursor
	e.pushUndo(UndoOp{
		pos:          start,
		deletedText:  deleted,
		insertedText: text,
		cursorBefore: cursorBefore,
		cursorAfter:  e.cursor,
	})
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

// ReplaceAllFormatted remplace tout le document par un texte formaté en
// préservant au mieux la position du curseur.
func (e *Editor) ReplaceAllFormatted(text string) bool {
	oldText := e.FullText()
	if oldText == text {
		return false
	}
	oldLine := e.CursorLine()
	oldCol := e.CursorCol()
	cursorBefore := e.cursor
	e.markEdit(0)
	if e.buffer.size > 0 {
		e.buffer.Delete(0, e.buffer.size)
	}
	if text != "" {
		e.buffer.Insert(0, []byte(text))
	}
	e.RebuildLineIndex()
	if oldLine >= len(e.lineStarts) {
		oldLine = len(e.lineStarts) - 1
	}
	if oldLine < 0 {
		oldLine = 0
	}
	e.cursor = e.posAtColumn(oldLine, oldCol)
	e.anchor = e.cursor
	e.pushUndo(UndoOp{
		pos:          0,
		deletedText:  oldText,
		insertedText: text,
		cursorBefore: cursorBefore,
		cursorAfter:  e.cursor,
	})
	e.modified = true
	e.syncDesiredCol()
	return true
}

// ---------- Positions LSP (UTF-16) et complétion ----------

func utf16Units(b []byte) int {
	units := 0
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		b = b[size:]
	}
	return units
}

func (e *Editor) LSPPositionForOffset(offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > e.buffer.size {
		offset = e.buffer.size
	}
	line := e.lineIndexAt(offset)
	if line < 0 || line >= len(e.lineStarts) {
		return 0, 0
	}
	start := e.lineStarts[line]
	if offset < start {
		offset = start
	}
	return line, utf16Units(e.buffer.GetRange(start, offset-start))
}

func (e *Editor) LSPCursorPosition() (int, int) {
	return e.LSPPositionForOffset(e.cursor)
}

func (e *Editor) OffsetForLSPPosition(line, character int) int {
	if len(e.lineStarts) == 0 {
		return 0
	}
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		line = len(e.lineStarts) - 1
	}
	if character < 0 {
		character = 0
	}
	lb := e.lineBytes(line)
	idx := 0
	units := 0
	for idx < len(lb) && units < character {
		r, size := utf8.DecodeRune(lb[idx:])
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
	return e.lineStarts[line] + idx
}

func isCompletionIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// CompletionWordStart retourne l'offset du début du mot sous le curseur.
func (e *Editor) CompletionWordStart(offset int) int {
	if len(e.lineStarts) == 0 {
		return 0
	}
	if offset < 0 {
		offset = 0
	}
	if offset > e.buffer.size {
		offset = e.buffer.size
	}
	line := e.lineIndexAt(offset)
	start := e.lineStarts[line]
	if start > offset {
		return offset
	}
	b := e.buffer.GetRange(start, offset-start)
	i := len(b)
	for i > 0 {
		r, size := utf8.DecodeLastRune(b[:i])
		if !isCompletionIdentRune(r) {
			break
		}
		i -= size
	}
	return start + i
}

func (e *Editor) lspSnapshot() (*LSPClient, string) {
	e.lspMu.Lock()
	defer e.lspMu.Unlock()
	if e.lspClient == nil || e.lspURI == "" || !e.lspClient.IsAlive() {
		return nil, ""
	}
	return e.lspClient, e.lspURI
}

func isOpener(c byte) bool {
	return c == '{' || c == '(' || c == '['
}

func isCloser(c byte) bool {
	return c == '}' || c == ')' || c == ']'
}

// AutoIndent insère un retour à la ligne avec l'indentation courante, et gère
// le cas d'un bloc vide { } en plaçant le curseur sur une ligne indentée.
func (e *Editor) AutoIndent(tabWidth int) {
	if tabWidth < 1 {
		tabWidth = 4
	}
	line := e.CursorLine()
	lineStart := e.lineStarts[line]
	lineEnd := e.LineEnd(line)

	indentCols := 0
	for i := lineStart; i < lineEnd; i++ {
		c := e.buffer.CharAt(i)
		if c == ' ' {
			indentCols++
		} else if c == '\t' {
			indentCols = ((indentCols / tabWidth) + 1) * tabWidth
		} else {
			break
		}
	}

	var before byte
	for i := e.cursor - 1; i >= lineStart; i-- {
		c := e.buffer.CharAt(i)
		if c == ' ' || c == '\t' {
			continue
		}
		before = c
		break
	}
	afterPos := e.cursor
	for afterPos < lineEnd {
		c := e.buffer.CharAt(afterPos)
		if c == ' ' || c == '\t' {
			afterPos++
			continue
		}
		break
	}
	var after byte
	if afterPos < lineEnd {
		after = e.buffer.CharAt(afterPos)
	}

	if isOpener(before) && isCloser(after) {
		text := "\n" + strings.Repeat(" ", indentCols+tabWidth) + "\n" + strings.Repeat(" ", indentCols)
		e.insertWithCursor(text, 1+indentCols+tabWidth)
		return
	}
	extra := 0
	if isOpener(before) {
		extra = tabWidth
	}
	text := "\n" + strings.Repeat(" ", indentCols+extra)
	e.insertWithCursor(text, len(text))
}

func (e *Editor) AutoPair(open, close byte) {
	if e.HasSelection() {
		s, en := e.SelectionRange()
		content := string(e.buffer.GetRange(s, en-s))
		text := string(open) + content + string(close)
		e.insertWithCursor(text, len(text))
		return
	}
	e.insertWithCursor(string(open)+string(close), 1)
}

// OutdentLine retire l'indentation (jusqu'à tabWidth espaces) de la ligne courante.
func (e *Editor) OutdentLine(tabWidth int) {
	if tabWidth < 1 {
		tabWidth = 4
	}
	line := e.CursorLine()
	start := e.lineStarts[line]
	end := e.LineEnd(line)
	remove := 0
	for start+remove < end && remove < tabWidth && e.buffer.CharAt(start+remove) == ' ' {
		remove++
	}
	if remove == 0 && start < end && e.buffer.CharAt(start) == '\t' {
		remove = 1
	}
	if remove == 0 {
		return
	}
	deleted := string(e.buffer.GetRange(start, remove))
	cursorBefore := e.cursor
	anchorBefore := e.anchor
	e.markEdit(start)
	e.buffer.Delete(start, remove)
	if e.cursor > start {
		e.cursor -= remove
		if e.cursor < start {
			e.cursor = start
		}
	}
	if e.anchor > start {
		e.anchor -= remove
		if e.anchor < start {
			e.anchor = start
		}
	}
	e.pushUndo(UndoOp{pos: start, deletedText: deleted, cursorBefore: cursorBefore, cursorAfter: e.cursor})
	_ = anchorBefore
	e.modified = true
	e.RebuildLineIndex()
	e.syncDesiredCol()
}

func (e *Editor) CharAtCursor() byte {
	return e.buffer.CharAt(e.cursor)
}

// ---------- Mouvements ----------

func (e *Editor) MoveLeft(extend bool) {
	if !extend && e.HasSelection() {
		s, _ := e.SelectionRange()
		e.cursor = s
		e.anchor = s
		e.syncDesiredCol()
		return
	}
	if e.cursor > 0 {
		e.cursor = e.prevRunePos(e.cursor)
	}
	if !extend {
		e.anchor = e.cursor
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveRight(extend bool) {
	if !extend && e.HasSelection() {
		_, en := e.SelectionRange()
		e.cursor = en
		e.anchor = en
		e.syncDesiredCol()
		return
	}
	if e.cursor < e.buffer.size {
		e.cursor = e.nextRunePos(e.cursor)
	}
	if !extend {
		e.anchor = e.cursor
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveUp(extend bool) {
	line := e.CursorLine()
	if line == 0 {
		e.cursor = 0
		if !extend {
			e.anchor = 0
		}
		return
	}
	e.cursor = e.posAtColumn(line-1, e.desiredCol)
	if !extend {
		e.anchor = e.cursor
	}
}

func (e *Editor) MoveDown(extend bool) {
	line := e.CursorLine()
	if line+1 >= len(e.lineStarts) {
		e.cursor = e.buffer.size
		if !extend {
			e.anchor = e.cursor
		}
		e.syncDesiredCol()
		return
	}
	e.cursor = e.posAtColumn(line+1, e.desiredCol)
	if !extend {
		e.anchor = e.cursor
	}
}

func (e *Editor) MovePage(delta int, extend bool) {
	line := e.CursorLine() + delta
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		line = len(e.lineStarts) - 1
	}
	if line < 0 {
		line = 0
	}
	e.cursor = e.posAtColumn(line, e.desiredCol)
	if !extend {
		e.anchor = e.cursor
	}
}

func (e *Editor) MoveHome(extend bool) {
	line := e.CursorLine()
	start := e.lineStarts[line]
	end := e.LineEnd(line)
	p := start
	for p < end && (e.buffer.CharAt(p) == ' ' || e.buffer.CharAt(p) == '\t') {
		p++
	}
	if p != start && e.cursor == p {
		p = start
	}
	e.cursor = p
	if !extend {
		e.anchor = p
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveEnd(extend bool) {
	p := e.LineEnd(e.CursorLine())
	e.cursor = p
	if !extend {
		e.anchor = p
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveDocStart(extend bool) {
	e.cursor = 0
	if !extend {
		e.anchor = 0
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveDocEnd(extend bool) {
	e.cursor = e.buffer.size
	if !extend {
		e.anchor = e.cursor
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveWordLeft(extend bool) {
	if !extend && e.HasSelection() {
		s, _ := e.SelectionRange()
		e.cursor = s
		e.anchor = s
		e.syncDesiredCol()
		return
	}
	pos := e.cursor
	for pos > 0 {
		p := e.prevRunePos(pos)
		if !isWordSep(e.buffer.CharAt(p)) {
			break
		}
		pos = p
	}
	for pos > 0 {
		p := e.prevRunePos(pos)
		if isWordSep(e.buffer.CharAt(p)) {
			break
		}
		pos = p
	}
	e.cursor = pos
	if !extend {
		e.anchor = pos
	}
	e.syncDesiredCol()
}

func (e *Editor) MoveWordRight(extend bool) {
	if !extend && e.HasSelection() {
		_, en := e.SelectionRange()
		e.cursor = en
		e.anchor = en
		e.syncDesiredCol()
		return
	}
	pos := e.cursor
	for pos < e.buffer.size && !isWordSep(e.buffer.CharAt(pos)) {
		pos = e.nextRunePos(pos)
	}
	for pos < e.buffer.size && isWordSep(e.buffer.CharAt(pos)) && e.buffer.CharAt(pos) != '\n' {
		pos = e.nextRunePos(pos)
	}
	e.cursor = pos
	if !extend {
		e.anchor = pos
	}
	e.syncDesiredCol()
}

func (e *Editor) SelectAll() {
	e.anchor = 0
	e.cursor = e.buffer.size
}

func (e *Editor) GotoLine(line1 int) {
	line := line1 - 1
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		line = len(e.lineStarts) - 1
	}
	if line < 0 {
		line = 0
	}
	e.cursor = e.lineStarts[line]
	e.anchor = e.cursor
	e.desiredCol = 0
}

// GotoPosition place le curseur à une ligne/colonne (1-based).
func (e *Editor) GotoPosition(line1, col1 int) {
	line := line1 - 1
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		line = len(e.lineStarts) - 1
	}
	if line < 0 {
		line = 0
	}
	col := col1 - 1
	if col < 0 {
		col = 0
	}
	e.cursor = e.posAtColumn(line, col)
	e.anchor = e.cursor
	e.syncDesiredCol()
}

// ---------- Colonnes visuelles (onglets, UTF-8) ----------

// LineColForOffset retourne la colonne d'affichage (onglets expansés) pour un
// offset en octets relatif au début de la ligne.
func (e *Editor) LineColForOffset(line int, offset int, tabWidth int) int {
	if line < 0 || line >= len(e.lineStarts) {
		return 0
	}
	if tabWidth < 1 {
		tabWidth = 4
	}
	start := e.lineStarts[line]
	end := e.LineEnd(line)
	limit := start + offset
	if limit > end {
		limit = end
	}
	if limit < start {
		limit = start
	}
	col := 0
	for p := start; p < limit; {
		b := e.buffer.CharAt(p)
		if b == '\t' {
			col = ((col / tabWidth) + 1) * tabWidth
			p++
		} else if b&0xC0 == 0x80 {
			p++
		} else {
			col++
			p++
		}
	}
	return col
}

// ByteOffsetAtDisplayCol convertit une colonne visuelle en offset octets dans la ligne.
func (e *Editor) ByteOffsetAtDisplayCol(line int, target int, tabWidth int) int {
	if line < 0 || line >= len(e.lineStarts) {
		return 0
	}
	if tabWidth < 1 {
		tabWidth = 4
	}
	if target < 0 {
		target = 0
	}
	start := e.lineStarts[line]
	end := e.LineEnd(line)
	col := 0
	p := start
	for p < end {
		b := e.buffer.CharAt(p)
		if b == '\t' {
			next := ((col / tabWidth) + 1) * tabWidth
			if next > target {
				return p - start
			}
			col = next
			p++
			continue
		}
		if b&0xC0 == 0x80 {
			p++
			continue
		}
		if col >= target {
			return p - start
		}
		col++
		p++
	}
	return end - start
}

func (e *Editor) CursorDisplayCol(tabWidth int) int {
	line := e.CursorLine()
	return e.LineColForOffset(line, e.cursor-e.lineStarts[line], tabWidth)
}

func (e *Editor) SetCursorFromScreen(x, y, editorX, editorY, topPad, lineH, charW, marginW, textPad, tabWidth int32) {
	if lineH < 1 {
		lineH = 1
	}
	if charW < 1 {
		charW = 1
	}
	line := int((y-editorY-topPad)/lineH) + e.scrollY
	if line < 0 {
		line = 0
	}
	if line >= len(e.lineStarts) {
		line = len(e.lineStarts) - 1
	}
	if line < 0 {
		return
	}
	target := int((x - editorX - marginW - textPad) / charW)
	if target < 0 {
		target = 0
	}
	e.cursor = e.lineStarts[line] + e.ByteOffsetAtDisplayCol(line, target, int(tabWidth))
	e.syncDesiredCol()
}

// ---------- Scroll ----------

func (e *Editor) EnsureCursorVisible(visibleLines int) {
	if visibleLines < 1 {
		visibleLines = 1
	}
	line := e.CursorLine()
	if line < e.scrollY {
		e.scrollY = line
	}
	if line >= e.scrollY+visibleLines {
		e.scrollY = line - visibleLines + 1
	}
	e.ClampScroll(visibleLines)
}

func (e *Editor) scrollToCursor(visibleLines int) {
	e.EnsureCursorVisible(visibleLines)
}

func (e *Editor) ClampScroll(visibleLines int) {
	if visibleLines < 1 {
		visibleLines = 1
	}
	maxScroll := len(e.lineStarts) - visibleLines
	if maxScroll < 0 {
		maxScroll = 0
	}
	if e.scrollY > maxScroll {
		e.scrollY = maxScroll
	}
	if e.scrollY < 0 {
		e.scrollY = 0
	}
}

func (e *Editor) ScrollLines(delta, visibleLines int) {
	e.scrollY += delta
	e.ClampScroll(visibleLines)
}

func (e *Editor) FindNext(needle string, from int) int {
	if len(needle) == 0 {
		return -1
	}
	s := string(e.buffer.GetRange(0, e.buffer.size))
	if from < 0 {
		from = 0
	}
	if from >= len(s) {
		from = 0
	}
	idx := strings.Index(s[from:], needle)
	if idx == -1 && from > 0 {
		idx = strings.Index(s, needle)
		if idx == -1 {
			return -1
		}
	} else if idx != -1 {
		idx += from
	}
	if idx == -1 {
		return -1
	}
	e.cursor = idx + len(needle)
	e.anchor = idx
	e.syncDesiredCol()
	return idx
}

// ---------- Fichier ----------

func (e *Editor) Save(path string) error {
	content := e.buffer.GetRange(0, e.buffer.size)
	if err := os.WriteFile(path, content, 0644); err != nil {
		return err
	}
	pathChanged := e.path != path
	e.path = path
	e.isUntitled = false
	e.modified = false
	e.lastSaveTime = time.Now()
	if pathChanged {
		e.detachLSP()
		e.resetSyntax()
		e.markEdit(0)
	}
	if !e.hasLSP() && path != "" {
		e.AttachLSP(rootDirForFile(path))
	}
	return nil
}

func (e *Editor) hasLSP() bool {
	e.lspMu.Lock()
	defer e.lspMu.Unlock()
	return e.lspClient != nil
}

func (e *Editor) OpenFile(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.IndexByte(content, '\r') >= 0 {
		content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	}
	e.detachLSP()
	e.buffer = NewBuffer()
	e.buffer.Insert(0, content)
	e.path = path
	e.isUntitled = false
	e.modified = false
	e.cursor = 0
	e.anchor = 0
	e.desiredCol = 0
	e.scrollY = 0
	e.undoStack = nil
	e.redoStack = nil
	e.resetSyntax()
	e.RebuildLineIndex()
	e.lastSaveTime = time.Now()
	e.AttachLSP(rootDirForFile(path))
	return nil
}

func (e *Editor) URI() string {
	if e.path == "" {
		return ""
	}
	return pathToURI(e.path)
}

func (e *Editor) FullText() string {
	return string(e.buffer.GetRange(0, e.buffer.size))
}

// ---------- LSP (asynchrone, jamais bloquant pour l'UI) ----------

// untitledLSPPath donne un chemin virtuel à un document jamais enregistré,
// pour que le serveur puisse l'analyser. Aucun fichier n'est créé.
func untitledLSPPath(e *Editor, lang string) string {
	ext, ok := map[string]string{"c": "c", "cpp": "cpp", "go": "go", "rust": "rs", "zig": "zig",
		"python": "py", "javascript": "js", "typescript": "ts", "bash": "sh", "ruby": "rb", "lua": "lua"}[lang]
	if !ok {
		ext = lang
	}
	return filepath.Join(os.TempDir(), "exodia-sans-titre", fmt.Sprintf("untitled-%p.%s", e, ext))
}

func (e *Editor) lspRootDir() string {
	if e.path != "" {
		return rootDirForFile(e.path)
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return rootDirForFile(filepath.Join(wd, "untitled"))
}

func (e *Editor) lspLanguageID() string {
	if e.lang != "" {
		if id := lspLanguageForLang(e.lang); id != "" {
			return id
		}
		return ""
	}
	return lspLangForPath(e.path)
}

func (e *Editor) AttachLSP(rootDir string) {
	// Ferme l'ancien document (ex. fichier sans titre qu'on vient d'enregistrer).
	e.detachLSP()
	lang := e.lspLanguageID()
	if lang == "" {
		return
	}
	path := e.path
	if path == "" {
		path = untitledLSPPath(e, lang)
	}
	uri := pathToURI(path)
	text := e.FullText()
	e.lspMu.Lock()
	e.lspGen++
	gen := e.lspGen
	e.lspStarting, e.lspPending = true, nil
	e.lspMu.Unlock()
	go func() {
		client := GetOrStartLSP(lang, rootDir)
		if client == nil {
			e.lspMu.Lock()
			if e.lspGen == gen {
				e.lspStarting, e.lspPending = false, nil
			}
			e.lspMu.Unlock()
			return
		}
		e.lspMu.Lock()
		if e.lspGen != gen {
			e.lspMu.Unlock()
			return
		}
		oldCh := e.lspSyncCh
		e.lspClient = client
		e.lspURI = uri
		ch := make(chan string, 1)
		e.lspSyncCh = ch
		e.lspVersion = 1
		if e.lspPending != nil {
			ch <- *e.lspPending
		}
		e.lspStarting, e.lspPending = false, nil
		e.lspMu.Unlock()
		if oldCh != nil {
			close(oldCh)
		}
		if err := client.DidOpen(uri, client.LanguageID(), text); err != nil {
			return
		}
		if !e.isCurrentLSP(client, ch) {
			_ = client.DidClose(uri)
			return
		}
		go e.lspSyncLoop(client, uri, ch)
	}()
}

func (e *Editor) isCurrentLSP(client *LSPClient, ch chan string) bool {
	e.lspMu.Lock()
	defer e.lspMu.Unlock()
	return e.lspClient == client && e.lspSyncCh == ch
}

func (e *Editor) lspSyncLoop(client *LSPClient, uri string, ch chan string) {
	for {
		text, ok := <-ch
		if !ok {
			return
		}
		latest := text
		timer := time.NewTimer(140 * time.Millisecond)
	debounce:
		for {
			select {
			case t, ok := <-ch:
				if !ok {
					timer.Stop()
					return
				}
				latest = t
			case <-timer.C:
				break debounce
			}
		}
		if !e.isCurrentLSP(client, ch) {
			return
		}
		e.lspMu.Lock()
		e.lspVersion++
		v := e.lspVersion
		e.lspMu.Unlock()
		_ = client.DidChange(uri, v, latest)
	}
}

func (e *Editor) detachLSP() {
	e.lspMu.Lock()
	e.lspGen++
	if e.lspSyncCh != nil {
		close(e.lspSyncCh)
	}
	oldClient := e.lspClient
	uri := e.lspURI
	e.lspSyncCh = nil
	e.lspClient = nil
	e.lspURI = ""
	e.lspMu.Unlock()
	if oldClient != nil && uri != "" {
		go oldClient.DidClose(uri)
	}
}

func (e *Editor) NotifyChange() {
	e.lspMu.Lock()
	if e.lspClient == nil || e.lspSyncCh == nil {
		// Serveur en cours de démarrage : garde la dernière version du texte.
		if e.lspStarting {
			text := e.FullText()
			e.lspPending = &text
		}
		e.lspMu.Unlock()
		return
	}
	ch := e.lspSyncCh
	text := e.FullText()
	select {
	case ch <- text:
	default:
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- text:
		default:
		}
	}
	e.lspMu.Unlock()
}

func (e *Editor) NotifySave() {
	e.lspMu.Lock()
	client := e.lspClient
	uri := e.lspURI
	e.lspMu.Unlock()
	if client == nil || uri == "" {
		return
	}
	go func() { _ = client.DidSave(uri) }()
}

func (e *Editor) CurrentDiagnostics() []LSPDiagnostic {
	e.lspMu.Lock()
	client := e.lspClient
	uri := e.lspURI
	e.lspMu.Unlock()
	if client == nil || uri == "" {
		return nil
	}
	return client.GetDiagnostics(uri)
}
