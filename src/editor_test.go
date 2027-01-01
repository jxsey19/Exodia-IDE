package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBufferBasics(t *testing.T) {
	b := NewBuffer()
	hello := []byte("hello world")
	b.Insert(0, hello)
	if got := string(b.GetRange(0, b.size)); got != "hello world" {
		t.Fatalf("got %q", got)
	}

	// déplacement du gap au milieu
	b.Delete(5, 1)
	b.Insert(5, []byte(","))
	if got := b.String(); got != "hello,world" {
		t.Fatalf("got %q", got)
	}
	if got := string(b.GetRange(3, 4)); got != "lo,w" {
		t.Fatalf("range got %q", got)
	}
	// grand contenu pour déclencher grow
	big := make([]byte, 200000)
	for i := range big {
		big[i] = byte('a' + i%26)
	}
	b2 := NewBuffer()
	b2.Insert(0, big)
	if b2.size != len(big) {
		t.Fatalf("size=%d", b2.size)
	}
	if got := b2.GetRange(199990, 10); string(got) != string(big[199990:]) {
		t.Fatalf("tail mismatch: %q", got)
	}
	// bordures invalides
	b2.Insert(-5, []byte("x"))
	b2.Delete(-1, 5)
	if got := b2.GetRange(-1, 0); got != nil {
		t.Fatalf("expected nil")
	}
}

func TestEditorEditingAndUndo(t *testing.T) {
	e := NewEditor()
	e.InsertText("hello")
	e.InsertText(" world")
	if e.FullText() != "hello world" {
		t.Fatalf("text=%q", e.FullText())
	}
	e.Undo()
	if e.FullText() != "hello" {
		t.Fatalf("after undo=%q", e.FullText())
	}
	e.Redo()
	if e.FullText() != "hello world" {
		t.Fatalf("after redo=%q", e.FullText())
	}
	// Retour arrière par rune (UTF-8)
	e.InsertText(" é")
	if e.FullText() != "hello world é" {
		t.Fatal(e.FullText())
	}
	e.DeleteBack()
	if e.FullText() != "hello world " {
		t.Fatalf("utf8 delete=%q", e.FullText())
	}
	e.DeleteBack()
	if e.FullText() != "hello world" {
		t.Fatalf("delete back=%q", e.FullText())
	}
}

func TestEditorLinesAndMovement(t *testing.T) {
	e := NewEditor()
	e.InsertText("abcdef\nx\nabcdef")
	if len(e.lineStarts) != 3 {
		t.Fatalf("lines=%v", e.lineStarts)
	}
	e.cursor = e.lineStarts[0] + 6
	e.anchor = e.cursor
	e.syncDesiredCol()
	e.MoveDown(false)
	if e.CursorLine() != 1 || e.CursorCol() != 1 {
		t.Fatalf("line=%d col=%d", e.CursorLine(), e.CursorCol())
	}
	e.MoveDown(false)
	if e.CursorLine() != 2 || e.CursorCol() != 6 {
		t.Fatalf("desired col lost: line=%d col=%d", e.CursorLine(), e.CursorCol())
	}
	e.MoveUp(false)
	if e.CursorCol() != 1 {
		t.Fatalf("up col=%d", e.CursorCol())
	}
	e.GotoPosition(2, 2)
	if e.CursorLine() != 1 || e.CursorCol() != 1 {
		t.Fatalf("goto line=%d col=%d", e.CursorLine(), e.CursorCol())
	}
	e.SelectAll()
	if !e.HasSelection() {
		t.Fatal("no selection")
	}
	s, en := e.SelectionRange()
	if s != 0 || en != e.buffer.size {
		t.Fatalf("selection %d %d", s, en)
	}
	e.DeleteBack()
	if e.FullText() != "" {
		t.Fatalf("after delete all=%q", e.FullText())
	}
}

func TestAutoIndentAndPair(t *testing.T) {
	e := NewEditor()
	e.AutoPair('{', '}')
	if e.FullText() != "{}" || e.cursor != 1 {
		t.Fatalf("pair text=%q cursor=%d", e.FullText(), e.cursor)
	}
	e.AutoIndent(4)
	want := "{\n    \n}"
	if e.FullText() != want {
		t.Fatalf("indent got %q want %q", e.FullText(), want)
	}
	if e.CursorLine() != 1 || e.CursorCol() != 4 {
		t.Fatalf("cursor line=%d col=%d", e.CursorLine(), e.CursorCol())
	}
	e.InsertText("x := 1")
	if e.FullText() != "{\n    x := 1\n}" {
		t.Fatalf("got %q", e.FullText())
	}
	// Suppression de la paire vide
	e2 := NewEditor()
	e2.InsertText("()")
	e2.cursor = 1
	e2.anchor = 1
	e2.DeleteBack()
	if e2.FullText() != "" {
		t.Fatalf("smart pair delete=%q", e2.FullText())
	}
}

func TestUTF8MovementAndColumns(t *testing.T) {
	e := NewEditor()
	e.InsertText("éa\tb")
	if e.FullText() != "éa\tb" {
		t.Fatal(e.FullText())
	}
	e.MoveLeft(false)
	if e.cursor != len("éa\t") {
		t.Fatalf("cursor=%d", e.cursor)
	}
	e.MoveLeft(false)
	if e.cursor != len("éa") {
		t.Fatalf("cursor=%d", e.cursor)
	}
	e.MoveLeft(false)
	e.MoveLeft(false)
	if e.cursor != 0 {
		t.Fatalf("cursor=%d", e.cursor)
	}
	if got := e.LineColForOffset(0, len("éa\tb"), 4); got != 5 {
		// é=1, a=1 => col 2, tab => 4, b => 5
		t.Fatalf("display col=%d", got)
	}
	if off := e.ByteOffsetAtDisplayCol(0, 4, 4); off != len("éa\t") {
		t.Fatalf("byte offset=%d", off)
	}
}

func TestFindAndSaveOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	e := NewEditor()
	e.InsertText("package main\n\nfunc main() {}\n")
	if err := e.Save(path); err != nil {
		t.Fatal(err)
	}
	if e.isUntitled || e.modified || e.path != path {
		t.Fatalf("save state: %+v", e)
	}
	e2 := NewEditor()
	if err := e2.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	if e2.FullText() != e.FullText() {
		t.Fatalf("content mismatch")
	}
	if e2.Language() != "go" {
		t.Fatalf("lang=%q", e2.Language())
	}
	pos := e2.FindNext("main", 0)
	if pos != 8 {
		t.Fatalf("find pos=%d", pos)
	}
	s, en := e2.SelectionRange()
	if s != 8 || en != 12 {
		t.Fatalf("sel %d %d", s, en)
	}
	pos = e2.FindNext("main", e2.cursor)
	if pos != 19 {
		t.Fatalf("find next pos=%d (text %q)", pos, e2.FullText())
	}
	// CRLF normalisé
	crlf := filepath.Join(dir, "crlf.txt")
	_ = os.WriteFile(crlf, []byte("a\r\nb\r\n"), 0644)
	e3 := NewEditor()
	if err := e3.OpenFile(crlf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e3.FullText(), "\r") {
		t.Fatalf("CRLF non normalisé")
	}
}

func TestWordDeleteAndOutdent(t *testing.T) {
	e := NewEditor()
	e.InsertText("foo bar baz")
	e.DeleteWordBack()
	if e.FullText() != "foo bar " {
		t.Fatalf("got %q", e.FullText())
	}
	e.MoveLeft(false)
	e.DeleteWordForward()
	if e.FullText() != "foo bar" {
		t.Fatalf("got %q", e.FullText())
	}
	e2 := NewEditor()
	e2.InsertText("        line")
	e2.GotoLine(1)
	e2.OutdentLine(4)
	if e2.FullText() != "    line" {
		t.Fatalf("outdent=%q", e2.FullText())
	}
}
