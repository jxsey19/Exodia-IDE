package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
)

type TermCell struct {
	Ch    rune
	Fg    uint32
	Bg    uint32
	FgSet bool
	BgSet bool
	Bold  bool
}

type TermLine []TermCell

const maxTermHistory = 1000

type Terminal struct {
	cmd    *exec.Cmd
	ptmx   *os.File
	mu     sync.Mutex
	output []byte
	grid   []TermCell
	hist   [][]TermCell
	curRow int
	curCol int
	rows   int
	cols   int
	alive  bool

	wrapPending  bool
	cursorShow   bool
	curFg, curBg uint32
	fgSet, bgSet bool
	bold         bool
	pending      []byte
	savedRow     int
	savedCol     int
}

func sanitizeTermRune(r rune) rune {
	if r == '\uFFFD' || r == 0 || (r >= 0x25A0 && r <= 0x25FF) {
		return ' '
	}
	if r < 0x20 || r == 0x7f {
		return ' '
	}
	return r
}

func blankCell() TermCell { return TermCell{Ch: ' '} }

func NewTerminal(rows, cols int) (*Terminal, error) {
	if rows < 1 {
		rows = 24
	}
	if cols < 1 {
		cols = 80
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}

	t := &Terminal{
		cmd:        cmd,
		ptmx:       ptmx,
		grid:       make([]TermCell, rows*cols),
		rows:       rows,
		cols:       cols,
		alive:      true,
		cursorShow: true,
	}
	for i := range t.grid {
		t.grid[i] = blankCell()
	}

	_ = pty.Setsize(ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})

	go func() {
		buf := make([]byte, 8192)
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				t.mu.Lock()
				t.output = append(t.output, buf[:n]...)
				if len(t.output) > 200000 {
					t.output = append(t.output[:0], t.output[len(t.output)-200000:]...)
				}
				t.feedANSIUnlocked(buf[:n])
				t.mu.Unlock()
			}
			if rerr != nil {
				t.mu.Lock()
				t.alive = false
				t.mu.Unlock()
				_ = cmd.Wait()
				return
			}
		}
	}()

	return t, nil
}

// ---------- Émulation ANSI ----------

func (t *Terminal) blankAtRow(row int) {
	if row < 0 || row >= t.rows {
		return
	}
	c := TermCell{Ch: ' ', Bg: t.curBg, BgSet: t.bgSet}
	for col := 0; col < t.cols; col++ {
		t.grid[row*t.cols+col] = c
	}
}

func (t *Terminal) scrollUpUnlocked(n int) {
	if n < 1 {
		n = 1
	}
	if n > t.rows {
		n = t.rows
	}
	for k := 0; k < n; k++ {
		row := make([]TermCell, t.cols)
		copy(row, t.grid[:t.cols])
		t.hist = append(t.hist, row)
		if len(t.hist) > maxTermHistory {
			t.hist = t.hist[len(t.hist)-maxTermHistory:]
		}
		copy(t.grid, t.grid[t.cols:])
		for c := 0; c < t.cols; c++ {
			t.grid[(t.rows-1)*t.cols+c] = blankCell()
		}
	}
}

func (t *Terminal) scrollDownUnlocked(n int) {
	if n < 1 {
		n = 1
	}
	if n > t.rows {
		n = t.rows
	}
	for k := 0; k < n; k++ {
		copy(t.grid[t.cols:], t.grid[:len(t.grid)-t.cols])
		for c := 0; c < t.cols; c++ {
			t.grid[c] = blankCell()
		}
	}
}

func (t *Terminal) lineFeedUnlocked() {
	t.wrapPending = false
	if t.curRow < t.rows-1 {
		t.curRow++
	} else {
		t.scrollUpUnlocked(1)
	}
}

func (t *Terminal) putRuneUnlocked(r rune) {
	r = sanitizeTermRune(r)
	if t.rows < 1 || t.cols < 1 {
		return
	}
	if t.wrapPending {
		t.curCol = 0
		t.lineFeedUnlocked()
	}
	if t.curRow < 0 {
		t.curRow = 0
	}
	if t.curRow >= t.rows {
		t.curRow = t.rows - 1
	}
	if t.curCol < 0 {
		t.curCol = 0
	}
	if t.curCol >= t.cols {
		t.curCol = t.cols - 1
	}
	t.grid[t.curRow*t.cols+t.curCol] = TermCell{
		Ch: r, Fg: t.curFg, Bg: t.curBg, FgSet: t.fgSet, BgSet: t.bgSet, Bold: t.bold,
	}
	if t.curCol >= t.cols-1 {
		t.curCol = t.cols - 1
		t.wrapPending = true
	} else {
		t.curCol++
	}
}

func (t *Terminal) controlUnlocked(b byte) {
	switch b {
	case '\r':
		t.curCol = 0
		t.wrapPending = false
	case '\n', '\v', '\f':
		t.lineFeedUnlocked()
	case '\b':
		if !t.wrapPending && t.curCol > 0 {
			t.curCol--
		}
		t.wrapPending = false
	case '\t':
		t.wrapPending = false
		next := ((t.curCol / 8) + 1) * 8
		if next >= t.cols {
			next = t.cols - 1
		}
		t.curCol = next
	case '\a':
		// cloche : ignorée
	}
}

func (t *Terminal) feedANSIUnlocked(data []byte) {
	t.pending = append(t.pending, data...)
	p := t.pending
	i := 0
	for i < len(p) {
		b := p[i]
		if b == 0x1b {
			if i+1 >= len(p) {
				break
			}
			switch p[i+1] {
			case '[':
				j := i + 2
				for j < len(p) && !(p[j] >= 0x40 && p[j] <= 0x7E) {
					j++
				}
				if j >= len(p) {
					goto done
				}
				t.execCSIUnlocked(p[j], string(p[i+2:j]))
				i = j + 1
			case ']':
				j := i + 2
				found := -1
				for j < len(p) {
					if p[j] == 0x07 {
						found = j + 1
						break
					}
					if p[j] == 0x1b && j+1 < len(p) && p[j+1] == '\\' {
						found = j + 2
						break
					}
					j++
				}
				if found < 0 {
					goto done
				}
				i = found
			case '(', ')', '*', '+':
				if i+2 >= len(p) {
					goto done
				}
				i += 3
			case 'M':
				if t.curRow > 0 {
					t.curRow--
				} else {
					t.scrollDownUnlocked(1)
				}
				i += 2
			case 'D':
				t.lineFeedUnlocked()
				i += 2
			case 'E':
				t.curCol = 0
				t.lineFeedUnlocked()
				i += 2
			case 'c':
				// reset complet
				for k := range t.grid {
					t.grid[k] = blankCell()
				}
				t.curRow, t.curCol = 0, 0
				t.fgSet, t.bgSet, t.bold = false, false, false
				t.wrapPending, t.cursorShow = false, true
				i += 2
			default:
				i += 2
			}
			continue
		}
		if b < 0x20 || b == 0x7f {
			t.controlUnlocked(b)
			i++
			continue
		}
		if b < 0x80 {
			t.putRuneUnlocked(rune(b))
			i++
			continue
		}
		if !utf8.FullRune(p[i:]) {
			break
		}
		r, size := utf8.DecodeRune(p[i:])
		if r == utf8.RuneError && size <= 1 {
			i++
			continue
		}
		t.putRuneUnlocked(r)
		i += size
	}
done:
	rem := len(p) - i
	if rem > 0 {
		copy(t.pending, p[i:])
		t.pending = t.pending[:rem]
	} else {
		t.pending = t.pending[:0]
	}
	if len(t.pending) > 16384 {
		t.pending = t.pending[:0]
	}
}

func parseCSIParams(params string) []int {
	if params == "" {
		return nil
	}
	parts := strings.Split(params, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		if p == "" {
			out[i] = 0
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			out[i] = 0
		} else {
			out[i] = n
		}
	}
	return out
}

func csiParam(p []int, idx, def int) int {
	if idx < len(p) && p[idx] > 0 {
		return p[idx]
	}
	return def
}

func (t *Terminal) clampCursor() {
	if t.curRow < 0 {
		t.curRow = 0
	}
	if t.curRow >= t.rows {
		t.curRow = t.rows - 1
	}
	if t.curCol < 0 {
		t.curCol = 0
	}
	if t.curCol >= t.cols {
		t.curCol = t.cols - 1
	}
}

func (t *Terminal) execCSIUnlocked(cmd byte, raw string) {
	private := false
	if strings.HasPrefix(raw, "?") || strings.HasPrefix(raw, ">") || strings.HasPrefix(raw, "!") {
		private = raw[0] == '?'
		raw = raw[1:]
	}
	p := parseCSIParams(raw)
	t.wrapPending = false
	switch cmd {
	case 'A':
		t.curRow -= csiParam(p, 0, 1)
		t.clampCursor()
	case 'B', 'e':
		t.curRow += csiParam(p, 0, 1)
		t.clampCursor()
	case 'C', 'a':
		t.curCol += csiParam(p, 0, 1)
		t.clampCursor()
	case 'D':
		t.curCol -= csiParam(p, 0, 1)
		t.clampCursor()
	case 'E':
		t.curRow += csiParam(p, 0, 1)
		t.curCol = 0
		t.clampCursor()
	case 'F':
		t.curRow -= csiParam(p, 0, 1)
		t.curCol = 0
		t.clampCursor()
	case 'G', '`':
		t.curCol = csiParam(p, 0, 1) - 1
		t.clampCursor()
	case 'd':
		t.curRow = csiParam(p, 0, 1) - 1
		t.clampCursor()
	case 'H', 'f':
		t.curRow = csiParam(p, 0, 1) - 1
		t.curCol = csiParam(p, 1, 1) - 1
		t.clampCursor()
	case 'J':
		mode := 0
		if len(p) > 0 {
			mode = p[0]
		}
		switch mode {
		case 0:
			t.eraseLineRange(t.curCol, t.cols)
			for r := t.curRow + 1; r < t.rows; r++ {
				t.blankAtRow(r)
			}
		case 1:
			t.eraseLineRange(0, t.curCol+1)
			for r := 0; r < t.curRow; r++ {
				t.blankAtRow(r)
			}
		default:
			for r := 0; r < t.rows; r++ {
				t.blankAtRow(r)
			}
		}
	case 'K':
		mode := 0
		if len(p) > 0 {
			mode = p[0]
		}
		switch mode {
		case 0:
			t.eraseLineRange(t.curCol, t.cols)
		case 1:
			t.eraseLineRange(0, t.curCol+1)
		default:
			t.eraseLineRange(0, t.cols)
		}
	case 'X':
		n := csiParam(p, 0, 1)
		t.eraseLineRange(t.curCol, t.curCol+n)
	case 'P':
		n := csiParam(p, 0, 1)
		row := t.curRow * t.cols
		for c := t.curCol; c < t.cols; c++ {
			if c+n < t.cols {
				t.grid[row+c] = t.grid[row+c+n]
			} else {
				t.grid[row+c] = blankCell()
			}
		}
	case '@':
		n := csiParam(p, 0, 1)
		row := t.curRow * t.cols
		for c := t.cols - 1; c >= t.curCol+n; c-- {
			t.grid[row+c] = t.grid[row+c-n]
		}
		for c := t.curCol; c < t.cols && c < t.curCol+n; c++ {
			t.grid[row+c] = blankCell()
		}
	case 'L':
		n := csiParam(p, 0, 1)
		if t.curRow < t.rows {
			copy(t.grid[(t.curRow+n)*t.cols:], t.grid[t.curRow*t.cols:(t.rows-n)*t.cols])
			for r := t.curRow; r < t.curRow+n && r < t.rows; r++ {
				t.blankAtRow(r)
			}
		}
	case 'M':
		n := csiParam(p, 0, 1)
		if t.curRow < t.rows {
			copy(t.grid[t.curRow*t.cols:], t.grid[(t.curRow+n)*t.cols:])
			for r := t.rows - n; r < t.rows; r++ {
				if r >= 0 {
					t.blankAtRow(r)
				}
			}
		}
	case 'S':
		t.scrollUpUnlocked(csiParam(p, 0, 1))
	case 'T':
		t.scrollDownUnlocked(csiParam(p, 0, 1))
	case 'm':
		t.sgrUnlocked(raw)
	case 's':
		t.savedRow, t.savedCol = t.curRow, t.curCol
	case 'u':
		t.curRow, t.curCol = t.savedRow, t.savedCol
		t.clampCursor()
	case 'h', 'l':
		if private {
			on := cmd == 'h'
			for _, v := range p {
				if v == 25 {
					t.cursorShow = on
				}
			}
		}
	}
}

func (t *Terminal) eraseLineRange(from, to int) {
	if t.curRow < 0 || t.curRow >= t.rows {
		return
	}
	if from < 0 {
		from = 0
	}
	if to > t.cols {
		to = t.cols
	}
	c := TermCell{Ch: ' ', Bg: t.curBg, BgSet: t.bgSet}
	for col := from; col < to; col++ {
		t.grid[t.curRow*t.cols+col] = c
	}
}

func (t *Terminal) sgrUnlocked(raw string) {
	if raw == "" {
		raw = "0"
	}
	parts := strings.Split(raw, ";")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" {
			p = "0"
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		switch {
		case n == 0:
			t.fgSet, t.bgSet, t.bold = false, false, false
		case n == 1:
			t.bold = true
		case n == 2 || n == 22:
			t.bold = false
		case n >= 30 && n <= 37:
			t.curFg = ansi256Color(uint32(n - 30))
			t.fgSet = true
		case n == 38:
			if i+1 < len(parts) {
				if parts[i+1] == "5" && i+2 < len(parts) {
					if c, e := strconv.Atoi(parts[i+2]); e == nil {
						t.curFg = ansi256Color(uint32(clampInt(c, 0, 255)))
						t.fgSet = true
					}
					i += 2
				} else if parts[i+1] == "2" && i+4 < len(parts) {
					r, _ := strconv.Atoi(parts[i+2])
					g, _ := strconv.Atoi(parts[i+3])
					b, _ := strconv.Atoi(parts[i+4])
					t.curFg = uint32(clampInt(r, 0, 255))<<16 | uint32(clampInt(g, 0, 255))<<8 | uint32(clampInt(b, 0, 255))
					t.fgSet = true
					i += 4
				}
			}
		case n == 39:
			t.fgSet = false
		case n >= 40 && n <= 47:
			t.curBg = ansi256Color(uint32(n - 40))
			t.bgSet = true
		case n == 48:
			if i+1 < len(parts) {
				if parts[i+1] == "5" && i+2 < len(parts) {
					if c, e := strconv.Atoi(parts[i+2]); e == nil {
						t.curBg = ansi256Color(uint32(clampInt(c, 0, 255)))
						t.bgSet = true
					}
					i += 2
				} else if parts[i+1] == "2" && i+4 < len(parts) {
					r, _ := strconv.Atoi(parts[i+2])
					g, _ := strconv.Atoi(parts[i+3])
					b, _ := strconv.Atoi(parts[i+4])
					t.curBg = uint32(clampInt(r, 0, 255))<<16 | uint32(clampInt(g, 0, 255))<<8 | uint32(clampInt(b, 0, 255))
					t.bgSet = true
					i += 4
				}
			}
		case n == 49:
			t.bgSet = false
		case n >= 90 && n <= 97:
			t.curFg = ansi256Color(uint32(8 + n - 90))
			t.fgSet = true
		case n >= 100 && n <= 107:
			t.curBg = ansi256Color(uint32(8 + n - 100))
			t.bgSet = true
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

var ansiBase = [16]uint32{
	0x000000, 0x800000, 0x008000, 0x808000, 0x000080, 0x800080, 0x008080, 0xc0c0c0,
	0x808080, 0xff0000, 0x00ff00, 0xffff00, 0x0000ff, 0xff00ff, 0x00ffff, 0xffffff,
}

func ansi256Color(n uint32) uint32 {
	if n < 16 {
		return ansiBase[n]
	}
	if n < 232 {
		n -= 16
		r := n / 36
		g := (n % 36) / 6
		b := n % 6
		conv := func(v uint32) uint32 {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return conv(r)<<16 | conv(g)<<8 | conv(b)
	}
	gray := uint32(8 + (n-232)*10)
	if gray > 255 {
		gray = 255
	}
	return gray<<16 | gray<<8 | gray
}

// ---------- Lecture / écriture ----------

func (t *Terminal) Write(data []byte) {
	t.mu.Lock()
	alive := t.alive
	ptmx := t.ptmx
	t.mu.Unlock()
	if alive && len(data) > 0 {
		_, _ = ptmx.Write(data)
	}
}

func (t *Terminal) Output() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]byte, len(t.output))
	copy(out, t.output)
	return out
}

func (t *Terminal) IsAlive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.alive
}

func (t *Terminal) Size() (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rows, t.cols
}

func (t *Terminal) HistoryLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.hist)
}

func (t *Terminal) Snapshot() ([]string, int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := make([]string, t.rows)
	for r := 0; r < t.rows; r++ {
		var sb strings.Builder
		for c := 0; c < t.cols; c++ {
			ch := t.grid[r*t.cols+c].Ch
			if ch == 0 {
				ch = ' '
			}
			sb.WriteRune(ch)
		}
		lines[r] = strings.TrimRight(sb.String(), " ")
	}
	return lines, t.curRow, t.curCol
}

// SnapshotStyled retourne les lignes visibles (avec scrollback) et la position du curseur.
func (t *Terminal) SnapshotStyled(scroll int) ([]TermLine, int, int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if scroll < 0 {
		scroll = 0
	}
	if scroll > len(t.hist) {
		scroll = len(t.hist)
	}
	total := len(t.hist) + t.rows
	end := total - scroll
	if end > total {
		end = total
	}
	if end < 0 {
		end = 0
	}
	start := end - t.rows
	if start < 0 {
		start = 0
	}
	lines := make([]TermLine, 0, end-start)
	for idx := start; idx < end; idx++ {
		row := make(TermLine, t.cols)
		if idx < len(t.hist) {
			copy(row, t.hist[idx])
		} else {
			r := idx - len(t.hist)
			if r >= 0 && r < t.rows {
				copy(row, t.grid[r*t.cols:(r+1)*t.cols])
			}
		}
		lines = append(lines, row)
	}
	showCursor := t.cursorShow && scroll == 0
	return lines, t.curRow, t.curCol, showCursor
}

func (t *Terminal) Resize(rows, cols int) {
	if rows < 1 {
		rows = 1
	}
	if cols < 1 {
		cols = 1
	}
	t.mu.Lock()
	changed := t.rows != rows || t.cols != cols
	alive := t.alive
	if changed {
		newGrid := make([]TermCell, rows*cols)
		for i := range newGrid {
			newGrid[i] = blankCell()
		}
		copyRows := t.rows
		if rows < copyRows {
			copyRows = rows
		}
		copyCols := t.cols
		if cols < copyCols {
			copyCols = cols
		}
		for r := 0; r < copyRows; r++ {
			for c := 0; c < copyCols; c++ {
				newGrid[r*cols+c] = t.grid[r*t.cols+c]
			}
		}
		t.grid = newGrid
		t.rows = rows
		t.cols = cols
		t.clampCursor()
		t.wrapPending = false
	}
	t.mu.Unlock()
	if changed && alive {
		_ = pty.Setsize(t.ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	}
}

func (t *Terminal) Close() {
	t.mu.Lock()
	if !t.alive && t.ptmx == nil {
		t.mu.Unlock()
		return
	}
	ptmx := t.ptmx
	cmd := t.cmd
	t.alive = false
	t.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGHUP)
		_ = cmd.Process.Signal(syscall.SIGTERM)
		go func() {
			time.Sleep(400 * time.Millisecond)
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}()
	}
	if ptmx != nil {
		_ = ptmx.Close()
	}
}
