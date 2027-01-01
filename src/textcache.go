package main

import (
	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

type textKey struct {
	text string
	font *ttf.Font
	r    uint8
	g    uint8
	b    uint8
	a    uint8
}

type textEntry struct {
	tex  *sdl.Texture
	w, h int32
	used uint64
}

var textCache = make(map[textKey]*textEntry, 4096)
var textFrame uint64

const maxTextCacheEntries = 10000

// beginTextFrame est appelé une fois par image pour gérer le cache LRU.
func beginTextFrame() {
	textFrame++
	if len(textCache) > maxTextCacheEntries {
		cutoff := uint64(0)
		if textFrame > 300 {
			cutoff = textFrame - 300
		}
		for k, e := range textCache {
			if e.used < cutoff {
				e.tex.Destroy()
				delete(textCache, k)
			}
		}
		if len(textCache) > maxTextCacheEntries {
			for k, e := range textCache {
				e.tex.Destroy()
				delete(textCache, k)
			}
		}
	}
}

func clearTextCache() {
	for k, e := range textCache {
		e.tex.Destroy()
		delete(textCache, k)
	}
}

// drawText dessine un texte via un cache de textures (x10-50 plus rapide
// qu'un rendu TTF + création de texture à chaque appel).
func drawText(r *sdl.Renderer, font *ttf.Font, x, y int32, text string, col sdl.Color) int32 {
	if text == "" || font == nil {
		return 0
	}
	key := textKey{text: text, font: font, r: col.R, g: col.G, b: col.B, a: col.A}
	if e, ok := textCache[key]; ok {
		e.used = textFrame
		r.Copy(e.tex, nil, &sdl.Rect{X: x, Y: y, W: e.w, H: e.h})
		return e.w
	}
	surf, err := font.RenderUTF8Blended(text, col)
	if err != nil {
		return 0
	}
	defer surf.Free()
	tex, err := r.CreateTextureFromSurface(surf)
	if err != nil {
		return 0
	}
	e := &textEntry{tex: tex, w: surf.W, h: surf.H, used: textFrame}
	textCache[key] = e
	r.Copy(tex, nil, &sdl.Rect{X: x, Y: y, W: e.w, H: e.h})
	return e.w
}
