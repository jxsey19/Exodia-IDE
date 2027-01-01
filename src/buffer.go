package main

// Gap Buffer : insert/delete O(1) amorti autour du curseur.
type Buffer struct {
	data     []byte
	gapStart int
	gapEnd   int
	size     int
}

const defaultCapacity = 64 * 1024 // 64 Kio, étendu à la demande

func NewBuffer() *Buffer {
	return &Buffer{
		data:     make([]byte, defaultCapacity),
		gapStart: 0,
		gapEnd:   defaultCapacity,
	}
}

func (b *Buffer) gapSize() int { return b.gapEnd - b.gapStart }

func (b *Buffer) moveGap(pos int) {
	if pos == b.gapStart {
		return
	}
	if pos < b.gapStart {
		n := b.gapStart - pos
		copy(b.data[b.gapEnd-n:b.gapEnd], b.data[pos:b.gapStart])
		b.gapStart -= n
		b.gapEnd -= n
	} else {
		n := pos - b.gapStart
		copy(b.data[b.gapStart:b.gapStart+n], b.data[b.gapEnd:b.gapEnd+n])
		b.gapStart += n
		b.gapEnd += n
	}
}

func (b *Buffer) grow(minExtra int) {
	needed := len(b.data) + minExtra
	newCap := len(b.data) * 2
	if newCap < needed {
		newCap = needed
	}
	if newCap < defaultCapacity {
		newCap = defaultCapacity
	}
	nd := make([]byte, newCap)
	before := b.gapStart
	extra := newCap - len(b.data)
	copy(nd[:before], b.data[:before])
	copy(nd[b.gapEnd+extra:], b.data[b.gapEnd:])
	b.data = nd
	b.gapEnd += extra
}

func (b *Buffer) Insert(pos int, text []byte) {
	if pos < 0 {
		pos = 0
	}
	if len(text) == 0 || pos > b.size {
		return
	}
	if b.gapSize() < len(text) {
		b.grow(len(text) - b.gapSize())
	}
	b.moveGap(pos)
	copy(b.data[b.gapStart:b.gapStart+len(text)], text)
	b.gapStart += len(text)
	b.size += len(text)
}

func (b *Buffer) Delete(pos, length int) int {
	if pos < 0 {
		pos = 0
	}
	if length <= 0 || pos >= b.size {
		return 0
	}
	actual := length
	if actual > b.size-pos {
		actual = b.size - pos
	}
	b.moveGap(pos)
	b.gapEnd += actual
	b.size -= actual
	return actual
}

func (b *Buffer) CharAt(pos int) byte {
	if pos < 0 || pos >= b.size {
		return 0
	}
	if pos < b.gapStart {
		return b.data[pos]
	}
	return b.data[pos+b.gapSize()]
}

// GetRange copie une plage du buffer en un seul alloc + deux copies mémoire.
func (b *Buffer) GetRange(pos, length int) []byte {
	if pos < 0 {
		pos = 0
	}
	if pos >= b.size || length <= 0 {
		return nil
	}
	actual := length
	if actual > b.size-pos {
		actual = b.size - pos
	}
	out := make([]byte, actual)
	end := pos + actual
	gs := b.gapSize()

	// Partie avant le gap
	if pos < b.gapStart {
		beforeEnd := end
		if beforeEnd > b.gapStart {
			beforeEnd = b.gapStart
		}
		copy(out, b.data[pos:beforeEnd])
	}
	// Partie après le gap
	if end > b.gapStart {
		start := pos
		if start < b.gapStart {
			start = b.gapStart
		}
		dst := start - pos
		src := start + gs
		copy(out[dst:], b.data[src:src+(end-start)])
	}
	return out
}

// String retourne tout le contenu du buffer.
func (b *Buffer) String() string {
	return string(b.GetRange(0, b.size))
}
