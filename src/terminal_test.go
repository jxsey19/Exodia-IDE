package main

import (
	"strings"
	"testing"
)

func newTestTerminal(rows, cols int) *Terminal {
	t := &Terminal{
		grid:       make([]TermCell, rows*cols),
		rows:       rows,
		cols:       cols,
		alive:      true,
		cursorShow: true,
	}
	for i := range t.grid {
		t.grid[i] = blankCell()
	}
	return t
}

func lineString(line TermLine) string {
	var sb strings.Builder
	for _, c := range line {
		ch := c.Ch
		if ch == 0 {
			ch = ' '
		}
		sb.WriteRune(ch)
	}
	return strings.TrimRight(sb.String(), " ")
}

func TestTerminalBasics(t *testing.T) {
	term := newTestTerminal(4, 20)
	term.feedANSIUnlocked([]byte("hello\r\nworld"))
	lines, curRow, curCol := term.Snapshot()
	if lines[0] != "hello" || lines[1] != "world" {
		t.Fatalf("lines=%q", lines)
	}
	if curRow != 1 || curCol != 5 {
		t.Fatalf("cursor row=%d col=%d", curRow, curCol)
	}
	// UTF-8
	term.feedANSIUnlocked([]byte(" é"))
	lines, _, curCol = term.Snapshot()
	if lines[1] != "world é" || curCol != 7 {
		t.Fatalf("utf8 line=%q col=%d", lines[1], curCol)
	}
}

func TestTerminalANSIAndSplit(t *testing.T) {
	term := newTestTerminal(5, 20)
	// séquence CSI coupée entre deux lectures
	term.feedANSIUnlocked([]byte("a\x1b["))
	term.feedANSIUnlocked([]byte("2J"))
	lines, _, _ := term.Snapshot()
	for i, l := range lines {
		if l != "" {
			t.Fatalf("ligne %d pas effacée: %q", i, l)
		}
	}
	// positionnement curseur + couleur
	term.feedANSIUnlocked([]byte("\x1b[2;3H\x1b[31mRouge\x1b[0mZ"))
	lines, curRow, curCol := term.Snapshot()
	if lines[1] != "  RougeZ" {
		t.Fatalf("line1=%q", lines[1])
	}
	if curRow != 1 || curCol != 8 {
		t.Fatalf("cur=%d,%d", curRow, curCol)
	}
	styled, _, _, _ := term.SnapshotStyled(0)
	cell := styled[1][2]
	if !cell.FgSet || cell.Ch != 'R' {
		t.Fatalf("cell=%+v", cell)
	}
	if cell.Fg != ansi256Color(1) {
		t.Fatalf("fg=%06x", cell.Fg)
	}
	// RAZ couleur
	cell = styled[1][7]
	if cell.FgSet {
		t.Fatalf("reset couleur échoué: %+v", cell)
	}
	// effacement fin de ligne
	term.feedANSIUnlocked([]byte("\x1b[1;1Habc\x1b[2K"))
	lines, _, _ = term.Snapshot()
	if lines[0] != "" {
		t.Fatalf("line0=%q", lines[0])
	}
	// effacement partiel
	term.feedANSIUnlocked([]byte("\x1b[1;1Habcdef\x1b[1;3H\x1b[K"))
	lines, _, _ = term.Snapshot()
	if lines[0] != "ab" {
		t.Fatalf("line0=%q", lines[0])
	}
}

func TestTerminalScrollAndHistory(t *testing.T) {
	term := newTestTerminal(2, 10)
	term.feedANSIUnlocked([]byte("l1\r\nl2\r\nl3\r\nl4"))
	lines, _, _ := term.Snapshot()
	if lines[0] != "l3" || lines[1] != "l4" {
		t.Fatalf("visible=%q", lines)
	}
	if term.HistoryLen() != 2 {
		t.Fatalf("history=%d", term.HistoryLen())
	}
	scrolled, curRow, _, showCur := term.SnapshotStyled(2)
	if len(scrolled) != 2 || lineString(scrolled[0]) != "l1" || lineString(scrolled[1]) != "l2" {
		t.Fatalf("scrolled=%q", []string{lineString(scrolled[0]), lineString(scrolled[1])})
	}
	if showCur || curRow != 1 {
		t.Fatalf("curseur visible en scroll: show=%v row=%d", showCur, curRow)
	}
	_ = term.HistoryLen()
}

func TestTerminal256Color(t *testing.T) {
	if got := ansi256Color(0); got != 0x000000 {
		t.Fatalf("0=%06x", got)
	}
	if got := ansi256Color(15); got != 0xffffff {
		t.Fatalf("15=%06x", got)
	}
	if got := ansi256Color(196); got != 0xff0000 {
		t.Fatalf("196=%06x", got)
	}
	if got := ansi256Color(232); got != 0x080808 {
		t.Fatalf("232=%06x", got)
	}
}
