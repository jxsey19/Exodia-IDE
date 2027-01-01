package main

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

func fillRoundRect(r *sdl.Renderer, rect sdl.Rect, radius int32) {
	if radius <= 0 {
		r.FillRect(&rect)
		return
	}
	if radius > rect.W/2 {
		radius = rect.W / 2
	}
	if radius > rect.H/2 {
		radius = rect.H / 2
	}
	if radius <= 0 {
		r.FillRect(&rect)
		return
	}

	r.FillRect(&sdl.Rect{X: rect.X + radius, Y: rect.Y, W: rect.W - 2*radius, H: rect.H})
	r.FillRect(&sdl.Rect{X: rect.X, Y: rect.Y + radius, W: rect.W, H: rect.H - 2*radius})

	for dy := int32(0); dy < radius; dy++ {
		rem := float64(radius*radius) - float64((radius-dy-1)*(radius-dy-1))
		if rem < 0 {
			rem = 0
		}
		dx := int32(math.Sqrt(rem))
		if dx > radius {
			dx = radius
		}
		r.FillRect(&sdl.Rect{X: rect.X + radius - dx, Y: rect.Y + dy, W: dx, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + rect.W - radius, Y: rect.Y + dy, W: dx, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + radius - dx, Y: rect.Y + rect.H - dy - 1, W: dx, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + rect.W - radius, Y: rect.Y + rect.H - dy - 1, W: dx, H: 1})
	}
}

func strokeRoundRect(r *sdl.Renderer, rect sdl.Rect, radius int32) {
	if radius <= 0 {
		r.DrawRect(&rect)
		return
	}
	if radius > rect.W/2 {
		radius = rect.W / 2
	}
	if radius > rect.H/2 {
		radius = rect.H / 2
	}

	r.FillRect(&sdl.Rect{X: rect.X + radius, Y: rect.Y, W: rect.W - 2*radius, H: 1})
	r.FillRect(&sdl.Rect{X: rect.X + radius, Y: rect.Y + rect.H - 1, W: rect.W - 2*radius, H: 1})
	r.FillRect(&sdl.Rect{X: rect.X, Y: rect.Y + radius, W: 1, H: rect.H - 2*radius})
	r.FillRect(&sdl.Rect{X: rect.X + rect.W - 1, Y: rect.Y + radius, W: 1, H: rect.H - 2*radius})

	for dy := int32(0); dy < radius; dy++ {
		rem := float64(radius*radius) - float64((radius-dy-1)*(radius-dy-1))
		if rem < 0 {
			rem = 0
		}
		dx := int32(math.Sqrt(rem))
		r.FillRect(&sdl.Rect{X: rect.X + radius - dx, Y: rect.Y + dy, W: 1, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + rect.W - radius + dx - 1, Y: rect.Y + dy, W: 1, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + radius - dx, Y: rect.Y + rect.H - dy - 1, W: 1, H: 1})
		r.FillRect(&sdl.Rect{X: rect.X + rect.W - radius + dx - 1, Y: rect.Y + rect.H - dy - 1, W: 1, H: 1})
	}
}

func fillCircle(r *sdl.Renderer, cx, cy, radius int32) {
	for dy := -radius; dy <= radius; dy++ {
		rem := float64(radius*radius) - float64(dy*dy)
		if rem < 0 {
			continue
		}
		dx := int32(math.Sqrt(rem))
		r.FillRect(&sdl.Rect{X: cx - dx, Y: cy + dy, W: 2*dx + 1, H: 1})
	}
}

func drawShadowRect(r *sdl.Renderer, rect sdl.Rect, radius int32, alpha uint8) {
	bands := []struct {
		off int32
		a   uint8
	}{
		{2, alpha},
		{4, alpha * 2 / 3},
		{6, alpha / 2},
	}
	for _, b := range bands {
		r.SetDrawColor(0, 0, 0, b.a)
		fillRoundRect(r, sdl.Rect{
			X: rect.X + b.off/2,
			Y: rect.Y + b.off,
			W: rect.W,
			H: rect.H,
		}, radius)
	}
}

func darker(c sdl.Color, factor float64) sdl.Color {
	return sdl.Color{
		R: uint8(float64(c.R) * factor),
		G: uint8(float64(c.G) * factor),
		B: uint8(float64(c.B) * factor),
		A: c.A,
	}
}

func lighter(c sdl.Color, factor float64) sdl.Color {
	return sdl.Color{
		R: uint8(math.Min(255, float64(c.R)*factor)),
		G: uint8(math.Min(255, float64(c.G)*factor)),
		B: uint8(math.Min(255, float64(c.B)*factor)),
		A: c.A,
	}
}

// contrastText choisit une couleur de texte lisible sur un fond donné.
func contrastText(c sdl.Color) sdl.Color {
	lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	if lum > 150 {
		return sdl.Color{R: 0x12, G: 0x12, B: 0x12, A: 0xFF}
	}
	return sdl.Color{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
}
