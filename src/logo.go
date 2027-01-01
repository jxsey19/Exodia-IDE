package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// Le logo est embarqué dans le binaire : aucun fichier externe n'est requis
// au lancement ni après déplacement de l'exécutable.
//
//go:embed assets/logo.png
var logoPNG []byte

func decodeLogoImage() (image.Image, error) {
	return png.Decode(bytes.NewReader(logoPNG))
}

// createLogoTexture décode le PNG embarqué et crée une texture SDL avec canal
// alpha. Le format mémoire RGBA (ABGR8888 sur little-endian) correspond à
// image.NRGBA.
func createLogoTexture(r *sdl.Renderer) (*sdl.Texture, int32, int32, error) {
	img, err := decodeLogoImage()
	if err != nil {
		return nil, 0, 0, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, sdl.GetError()
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	surf, err := sdl.CreateRGBSurfaceWithFormatFrom(
		unsafe.Pointer(&nrgba.Pix[0]), int32(w), int32(h), 32, int32(nrgba.Stride),
		sdl.PIXELFORMAT_ABGR8888)
	if err != nil {
		return nil, 0, 0, err
	}
	defer surf.Free()
	tex, err := r.CreateTextureFromSurface(surf)
	if err != nil {
		return nil, 0, 0, err
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	runtime.KeepAlive(nrgba)
	return tex, int32(w), int32(h), nil
}

// setWindowLogoIcon utilise le logo embarqué comme icône de fenêtre.
func setWindowLogoIcon(window *sdl.Window) {
	if window == nil {
		return
	}
	img, err := decodeLogoImage()
	if err != nil {
		return
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	// Réduit à 64 px de haut pour une icône légère.
	const maxH = 64
	dw := sw
	dh := sh
	if dh > maxH {
		dw = sw * maxH / sh
		dh = maxH
	}
	if dw < 1 {
		dw = 1
	}
	src := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	icon := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := y * sh / dh
		for x := 0; x < dw; x++ {
			sx := x * sw / dw
			icon.SetNRGBA(x, y, src.NRGBAAt(sx, sy))
		}
	}
	surf, err := sdl.CreateRGBSurfaceWithFormatFrom(
		unsafe.Pointer(&icon.Pix[0]), int32(dw), int32(dh), 32, int32(icon.Stride),
		sdl.PIXELFORMAT_ABGR8888)
	if err != nil {
		return
	}
	window.SetIcon(surf)
	runtime.KeepAlive(icon)
	surf.Free()
}

// logoDrawSize calcule les dimensions proportionnelles du logo pour une
// hauteur donnée.
func (s *AppState) logoDrawSize(height int32) (int32, int32) {
	if s == nil || s.logoW <= 0 || s.logoH <= 0 || height <= 0 {
		return 0, 0
	}
	w := (height*s.logoW + s.logoH/2) / s.logoH
	if w < 1 {
		w = 1
	}
	return w, height
}

// drawLogo dessine le logo à l'échelle demandée et retourne sa largeur.
func drawLogo(r *sdl.Renderer, s *AppState, x, y, height int32) int32 {
	if s == nil || s.logo == nil {
		return 0
	}
	w, h := s.logoDrawSize(height)
	if w <= 0 || h <= 0 {
		return 0
	}
	dst := sdl.Rect{X: x, Y: y, W: w, H: h}
	_ = r.Copy(s.logo, nil, &dst)
	return w
}
