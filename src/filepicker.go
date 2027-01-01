package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

// ---------- Sélecteur de fichiers externe (gestionnaire natif) ----------

type nativePickerResult struct {
	path string
	err  error
}

// findNativeFileChooser détecte un sélecteur de fichiers natif disponible.
func findNativeFileChooser() string {
	for _, tool := range []string{"zenity", "yad", "qarma", "kdialog"} {
		if _, err := exec.LookPath(tool); err == nil {
			return tool
		}
	}
	return ""
}

func nativePickerArgs(tool, mode, startDir, title string) []string {
	startDir = strings.TrimRight(startDir, "/")
	if startDir == "" {
		startDir = "/"
	}
	switch tool {
	case "kdialog":
		if mode == "folder" {
			return []string{"--getexistingdirectory", startDir, "--title", title}
		}
		return []string{"--getopenfilename", startDir, "--title", title}
	default: // zenity, yad, qarma
		args := []string{"--file-selection", "--title=" + title}
		if mode == "folder" {
			args = append(args, "--directory")
		}
		if startDir == "/" {
			args = append(args, "--filename=/")
		} else {
			args = append(args, "--filename="+startDir+"/")
		}
		return args
	}
}

// startNativePicker lance le sélecteur de fichiers du bureau en arrière-plan.
// Retourne false si aucun outil natif n'est disponible.
func (s *AppState) startNativePicker(mode string) bool {
	if s.nativePickerCh != nil {
		return true // déjà en cours
	}
	tool := findNativeFileChooser()
	if tool == "" {
		return false
	}
	title := tr("Ouvrir un fichier", "Open a file")
	if mode == "folder" {
		title = tr("Ouvrir un dossier", "Open a folder")
	}
	args := nativePickerArgs(tool, mode, s.pickerStartDir(), title)
	ch := make(chan nativePickerResult, 1)
	s.nativePickerCh = ch
	s.nativePickerMode = mode
	go func() {
		out, err := exec.Command(tool, args...).Output()
		ch <- nativePickerResult{path: strings.TrimSpace(string(out)), err: err}
	}()
	return true
}

// pollNativePicker récupère le résultat du sélecteur natif s'il est terminé.
func (s *AppState) pollNativePicker() {
	if s.nativePickerCh == nil {
		return
	}
	select {
	case res := <-s.nativePickerCh:
		mode := s.nativePickerMode
		s.nativePickerCh = nil
		s.nativePickerMode = ""
		if res.err == nil {
			if res.path != "" {
				if mode == "folder" {
					s.setFileTreeFromPath(res.path)
				} else {
					s.openPath(res.path)
				}
			}
			return
		}
		// Code de sortie 1 : l'utilisateur a annulé.
		if ee, ok := res.err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return
		}
		// Échec de lancement : repli sur le sélecteur intégré.
		s.openInternalPicker(mode)
	default:
	}
}

// ---------- Sélecteur de fichiers intégré (fenêtre modale) ----------

type pickerEntry struct {
	name  string
	path  string
	isDir bool
}

type pickerPlace struct {
	label string
	path  string
}

type FilePicker struct {
	Mode string // "file" ou "folder"

	Dir         string
	Entries     []pickerEntry
	Sel         int
	Scroll      int
	MaxScroll   int
	VisibleRows int
	EntryStart  int

	PathEdit bool
	PathBuf  string
	PathErr  string

	Rect       sdl.Rect
	PathRect   sdl.Rect
	UpRect     sdl.Rect
	HomeRect   sdl.Rect
	ListRect   sdl.Rect
	CancelRect sdl.Rect
	OpenRect   sdl.Rect

	EntryRects []sdl.Rect
	PlaceRects []sdl.Rect
	PlacePaths []string

	lastClickIdx int
	lastClickAt  time.Time
}

func (s *AppState) pickerStartDir() string {
	home, _ := os.UserHomeDir()
	if len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
		if p := s.tabs[s.currentTab].editor.path; p != "" {
			if st, err := os.Stat(filepath.Dir(p)); err == nil && st.IsDir() {
				return filepath.Dir(p)
			}
		}
	}
	if s.fileTree != nil {
		if st, err := os.Stat(s.fileTree.root); err == nil && st.IsDir() {
			return s.fileTree.root
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	if home != "" {
		return home
	}
	return "/"
}

func (s *AppState) openInternalPicker(mode string) {
	p := &FilePicker{
		Mode:         mode,
		Sel:          -1,
		lastClickIdx: -1,
	}
	p.Dir = s.pickerStartDir()
	p.PathBuf = p.Dir
	if home, err := os.UserHomeDir(); err == nil && p.Dir != home {
		p.HomeRect = sdl.Rect{}
	}
	s.picker = p
	s.ctxVisible = false
	if !s.loadPickerDir(p.Dir) {
		// Repli sur le dossier personnel ou la racine.
		if home, err := os.UserHomeDir(); err == nil && s.loadPickerDir(home) {
			return
		}
		_ = s.loadPickerDir("/")
	}
}

func (s *AppState) closeFilePicker() {
	s.picker = nil
}

func (s *AppState) loadPickerDir(dir string) bool {
	p := s.picker
	if p == nil {
		return false
	}
	abs := expandPath(dir)
	if abs == "" {
		return false
	}
	items, err := os.ReadDir(abs)
	if err != nil {
		p.PathErr = err.Error()
		return false
	}
	entries := make([]pickerEntry, 0, len(items))
	for _, it := range items {
		name := it.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		entries = append(entries, pickerEntry{
			name:  name,
			path:  filepath.Join(abs, name),
			isDir: it.IsDir(),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].isDir != entries[j].isDir {
			return entries[i].isDir
		}
		ni, nj := strings.ToLower(entries[i].name), strings.ToLower(entries[j].name)
		if ni != nj {
			return ni < nj
		}
		return entries[i].name < entries[j].name
	})
	p.Dir = abs
	p.Entries = entries
	p.Sel = -1
	p.Scroll = 0
	p.PathEdit = false
	p.PathBuf = abs
	p.PathErr = ""
	p.lastClickIdx = -1
	return true
}

func (p *FilePicker) places() []pickerPlace {
	home, _ := os.UserHomeDir()
	out := make([]pickerPlace, 0, 8)
	if home != "" {
		out = append(out, pickerPlace{label: tr("Accueil", "Home"), path: home})
		for _, d := range []struct{ fr, en string }{
			{"Bureau", "Desktop"},
			{"Documents", "Documents"},
			{"Téléchargements", "Downloads"},
			{"Images", "Pictures"},
			{"Musique", "Music"},
			{"Vidéos", "Videos"},
		} {
			path := filepath.Join(home, d.en)
			if st, err := os.Stat(path); err == nil && st.IsDir() {
				out = append(out, pickerPlace{label: tr(d.fr, d.en), path: path})
			}
		}
	}
	out = append(out, pickerPlace{label: tr("Racine", "Root"), path: "/"})
	return out
}

func (s *AppState) pickerGoParent() {
	p := s.picker
	if p == nil {
		return
	}
	parent := filepath.Dir(p.Dir)
	if parent == p.Dir {
		parent = "/"
	}
	_ = s.loadPickerDir(parent)
}

func (s *AppState) commitPickerPath() bool {
	p := s.picker
	if p == nil {
		return false
	}
	raw := strings.TrimSpace(p.PathBuf)
	if raw == "" {
		p.PathErr = tr("Chemin vide", "Empty path")
		return false
	}
	path := expandPath(raw)
	st, err := os.Stat(path)
	if err != nil {
		p.PathErr = err.Error()
		return false
	}
	if st.IsDir() {
		return s.loadPickerDir(path)
	}
	if p.Mode == "folder" {
		p.PathErr = tr("Ce n'est pas un dossier", "Not a folder")
		return false
	}
	s.closeFilePicker()
	s.openPath(path)
	return true
}

func (s *AppState) activatePickerEntry(idx int) {
	p := s.picker
	if p == nil || idx < 0 || idx >= len(p.Entries) {
		return
	}
	e := p.Entries[idx]
	if e.isDir {
		_ = s.loadPickerDir(e.path)
		return
	}
	if p.Mode == "file" {
		s.closeFilePicker()
		s.openFileInTab(e.path)
	}
}

func (s *AppState) confirmPicker() {
	p := s.picker
	if p == nil {
		return
	}
	if p.PathEdit {
		s.commitPickerPath()
		if s.picker == nil {
			return
		}
		return
	}
	if p.Mode == "file" {
		if p.Sel >= 0 && p.Sel < len(p.Entries) {
			e := p.Entries[p.Sel]
			if e.isDir {
				_ = s.loadPickerDir(e.path)
				return
			}
			s.closeFilePicker()
			s.openFileInTab(e.path)
		}
		return
	}
	target := p.Dir
	if p.Sel >= 0 && p.Sel < len(p.Entries) && p.Entries[p.Sel].isDir {
		target = p.Entries[p.Sel].path
	}
	s.closeFilePicker()
	s.setFileTreeFromPath(target)
}

func (s *AppState) pickerMouseDown(x, y int32, button uint8) {
	p := s.picker
	if p == nil || button != sdl.BUTTON_LEFT {
		return
	}
	if !hit(p.Rect, x, y) {
		s.closeFilePicker()
		return
	}
	if hit(p.UpRect, x, y) {
		s.pickerGoParent()
		return
	}
	if hit(p.HomeRect, x, y) {
		if home, err := os.UserHomeDir(); err == nil {
			_ = s.loadPickerDir(home)
		}
		return
	}
	if hit(p.PathRect, x, y) {
		p.PathEdit = true
		p.PathBuf = p.Dir
		p.PathErr = ""
		return
	}
	if hit(p.CancelRect, x, y) {
		s.closeFilePicker()
		return
	}
	if hit(p.OpenRect, x, y) {
		s.confirmPicker()
		return
	}
	for i, r := range p.PlaceRects {
		if hit(r, x, y) && i < len(p.PlacePaths) {
			_ = s.loadPickerDir(p.PlacePaths[i])
			return
		}
	}
	for i, r := range p.EntryRects {
		if hit(r, x, y) {
			idx := p.EntryStart + i
			if idx < 0 || idx >= len(p.Entries) {
				return
			}
			p.PathEdit = false
			p.PathBuf = p.Dir
			p.PathErr = ""
			now := time.Now()
			if p.lastClickIdx == idx && now.Sub(p.lastClickAt) < 450*time.Millisecond {
				p.lastClickIdx = -1
				s.activatePickerEntry(idx)
				return
			}
			p.Sel = idx
			p.lastClickIdx = idx
			p.lastClickAt = now
			return
		}
	}
	// Clic dans une zone vide de la liste : désélectionne.
	p.Sel = -1
	p.PathEdit = false
}

func (s *AppState) pickerWheel(amount int32) {
	p := s.picker
	if p == nil || amount == 0 {
		return
	}
	p.Scroll -= int(amount * 3)
	if p.Scroll < 0 {
		p.Scroll = 0
	}
	if p.Scroll > p.MaxScroll {
		p.Scroll = p.MaxScroll
	}
}

func (s *AppState) pickerKeyDown(sym sdl.Keycode, mod uint16) {
	p := s.picker
	if p == nil {
		return
	}
	shift := mod&sdl.KMOD_SHIFT != 0
	ctrl := mod&sdl.KMOD_CTRL != 0
	_ = shift

	if p.PathEdit {
		switch sym {
		case sdl.K_ESCAPE:
			p.PathEdit = false
			p.PathBuf = p.Dir
			p.PathErr = ""
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			s.commitPickerPath()
		case sdl.K_BACKSPACE:
			if len(p.PathBuf) > 0 {
				_, size := utf8.DecodeLastRuneInString(p.PathBuf)
				p.PathBuf = p.PathBuf[:len(p.PathBuf)-size]
			}
			p.PathErr = ""
		case sdl.K_u:
			if ctrl {
				p.PathBuf = ""
				p.PathErr = ""
			}
		case sdl.K_a:
			if ctrl {
				p.PathBuf = ""
				p.PathErr = ""
			}
		case sdl.K_TAB:
			p.PathEdit = false
			p.PathBuf = p.Dir
		}
		return
	}

	switch sym {
	case sdl.K_ESCAPE:
		// Échap quitte le sélecteur et revient aux menus initiaux.
		// La navigation vers le dossier parent reste disponible via
		// Retour arrière (Backspace), le bouton ↑ et le favori Accueil.
		s.closeFilePicker()
		s.showHome()
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		s.confirmPicker()
	case sdl.K_UP:
		if len(p.Entries) > 0 {
			if p.Sel > 0 {
				p.Sel--
			} else if p.Sel < 0 {
				p.Sel = len(p.Entries) - 1
			}
		}
	case sdl.K_DOWN:
		if len(p.Entries) > 0 {
			if p.Sel < len(p.Entries)-1 {
				p.Sel++
			} else if p.Sel < 0 {
				p.Sel = 0
			}
		}
	case sdl.K_PAGEUP:
		p.Sel -= p.VisibleRows
		if p.Sel < 0 {
			p.Sel = 0
		}
	case sdl.K_PAGEDOWN:
		p.Sel += p.VisibleRows
		if p.Sel >= len(p.Entries) {
			p.Sel = len(p.Entries) - 1
		}
	case sdl.K_BACKSPACE:
		s.pickerGoParent()
	case sdl.K_l:
		if ctrl {
			p.PathEdit = true
			p.PathBuf = p.Dir
			p.PathErr = ""
		}
	case sdl.K_SLASH:
		p.PathEdit = true
		p.PathBuf = "/"
		p.PathErr = ""
	case sdl.K_F5:
		_ = s.loadPickerDir(p.Dir)
	case sdl.K_q:
		// Q : retour au menu d'accueil (les onglets restent ouverts).
		s.suppressText = true
		s.closeFilePicker()
		s.showHome()
	}
}

func (s *AppState) pickerTextInput(txt string) {
	p := s.picker
	if p == nil || txt == "" {
		return
	}
	if !p.PathEdit {
		p.PathEdit = true
		p.PathBuf = ""
	}
	p.PathBuf += txt
	p.PathErr = ""
}

func (s *AppState) drawFilePicker(r *sdl.Renderer) {
	p := s.picker
	if p == nil {
		return
	}
	mw := int32(780)
	mh := int32(560)
	if mw > s.winW-40 {
		mw = s.winW - 40
	}
	if mh > s.winH-40 {
		mh = s.winH - 40
	}
	if mw < 340 {
		mw = 340
	}
	if mh < 260 {
		mh = 260
	}
	mx := (s.winW - mw) / 2
	my := (s.winH - mh) / 2
	modal := sdl.Rect{X: mx, Y: my, W: mw, H: mh}
	p.Rect = modal

	setColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 140})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: s.winW, H: s.winH})
	drawShadowRect(r, modal, RADIUS, 160)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, modal, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, modal, RADIUS)

	title := tr("Ouvrir un fichier", "Open a file")
	if p.Mode == "folder" {
		title = tr("Ouvrir un dossier", "Open a folder")
	}
	drawText(r, s.font, mx+20, my+14, title, currentTheme.TextBright)
	tip := tr("Q : menu d'accueil   •   Échap : retour", "Q: home menu   •   Esc: back")
	drawText(r, s.font, mx+mw-textWidth(s.font, tip)-18, my+14, tip, currentTheme.TextMuted)

	// Barre de navigation : parent, accueil, chemin.
	barY := my + 44
	barH := s.lineH + 12
	btnW := s.lineH + 14
	p.UpRect = sdl.Rect{X: mx + 16, Y: barY, W: btnW, H: barH}
	p.HomeRect = sdl.Rect{X: p.UpRect.X + btnW + 6, Y: barY, W: btnW, H: barH}
	for _, b := range []struct {
		rect sdl.Rect
		lbl  string
	}{{p.UpRect, "↑"}, {p.HomeRect, "~"}} {
		bg := currentTheme.BgButton
		if hit(b.rect, s.mouseX, s.mouseY) {
			bg = lighter(bg, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, b.rect, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, b.rect, RADIUS_SM)
		lw := textWidth(s.font, b.lbl)
		drawText(r, s.font, b.rect.X+(b.rect.W-lw)/2, b.rect.Y+6, b.lbl, currentTheme.TextBright)
	}
	p.PathRect = sdl.Rect{X: p.HomeRect.X + btnW + 8, Y: barY, W: mx + mw - 16 - (p.HomeRect.X + btnW + 8), H: barH}
	pathBorder := currentTheme.Border
	if p.PathEdit {
		pathBorder = currentTheme.Accent
	}
	if p.PathErr != "" {
		pathBorder = currentTheme.Error
	}
	setColor(r, darker(currentTheme.BgPanel, 0.75))
	fillRoundRect(r, p.PathRect, RADIUS_SM)
	setColor(r, pathBorder)
	strokeRoundRect(r, p.PathRect, RADIUS_SM)
	pathText := p.PathBuf
	if !p.PathEdit {
		pathText = p.Dir
	}
	if p.PathEdit {
		pathText += "_"
	}
	oldClip := saveRenderClip(r)
	pathClip := sdl.Rect{X: p.PathRect.X + 8, Y: p.PathRect.Y + 2, W: p.PathRect.W - 16, H: p.PathRect.H - 4}
	if pathClip.W > 0 {
		_ = r.SetClipRect(&pathClip)
		// Si le chemin est long, afficher la fin.
		pt := pathText
		for len(pt) > 4 && textWidth(s.font, pt) > pathClip.W {
			_, size := utf8.DecodeRuneInString(pt)
			pt = pt[size:]
		}
		drawText(r, s.font, p.PathRect.X+8, p.PathRect.Y+6, pt, currentTheme.TextBright)
		restoreRenderClip(r, oldClip)
	}

	// Corps : favoris + liste.
	footerH := int32(86)
	bodyTop := barY + barH + 10
	bodyBottom := my + mh - footerH
	if bodyBottom < bodyTop+40 {
		bodyBottom = bodyTop + 40
	}
	bodyH := bodyBottom - bodyTop
	sideW := int32(170)
	if sideW > mw/3 {
		sideW = mw / 3
	}
	sideRect := sdl.Rect{X: mx + 16, Y: bodyTop, W: sideW, H: bodyH}
	p.ListRect = sdl.Rect{X: sideRect.X + sideW + 8, Y: bodyTop, W: mx + mw - 16 - (sideRect.X + sideW + 8), H: bodyH}

	setColor(r, darker(currentTheme.BgPanel, 0.82))
	fillRoundRect(r, sideRect, RADIUS_SM)
	strokeRoundRect(r, sideRect, RADIUS_SM)
	setColor(r, darker(currentTheme.BgPanel, 0.75))
	fillRoundRect(r, p.ListRect, RADIUS_SM)
	strokeRoundRect(r, p.ListRect, RADIUS_SM)

	// Favoris.
	places := p.places()
	p.PlaceRects = p.PlaceRects[:0]
	p.PlacePaths = p.PlacePaths[:0]
	plH := s.lineH + 6
	py := sideRect.Y + 8
	placeClip := sdl.Rect{X: sideRect.X + 2, Y: sideRect.Y + 2, W: sideRect.W - 4, H: sideRect.H - 4}
	_ = r.SetClipRect(&placeClip)
	for _, pl := range places {
		if py+plH > sideRect.Y+sideRect.H-4 {
			break
		}
		pr := sdl.Rect{X: sideRect.X + 6, Y: py, W: sideRect.W - 12, H: plH}
		hover := hit(pr, s.mouseX, s.mouseY)
		active := p.Dir == pl.path
		if active {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, pr, 4)
			drawText(r, s.font, pr.X+8, pr.Y+3, pl.label, contrastText(currentTheme.Accent))
		} else {
			if hover {
				setColor(r, lighter(currentTheme.BgPanel, 1.25))
				fillRoundRect(r, pr, 4)
			}
			drawText(r, s.font, pr.X+8, pr.Y+3, pl.label, currentTheme.Text)
		}
		p.PlaceRects = append(p.PlaceRects, pr)
		p.PlacePaths = append(p.PlacePaths, pl.path)
		py += plH
	}
	restoreRenderClip(r, oldClip)

	// Liste des fichiers/dossiers.
	rowH := s.lineH + 6
	listPad := int32(6)
	visibleRows := int((p.ListRect.H - 2*listPad) / rowH)
	if visibleRows < 1 {
		visibleRows = 1
	}
	p.VisibleRows = visibleRows
	maxScroll := len(p.Entries) - visibleRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	p.MaxScroll = maxScroll
	if p.Scroll > maxScroll {
		p.Scroll = maxScroll
	}
	if p.Scroll < 0 {
		p.Scroll = 0
	}
	if p.Sel >= 0 {
		if p.Sel < p.Scroll {
			p.Scroll = p.Sel
		}
		if p.Sel >= p.Scroll+visibleRows {
			p.Scroll = p.Sel - visibleRows + 1
		}
	}
	start := p.Scroll
	end := start + visibleRows
	if end > len(p.Entries) {
		end = len(p.Entries)
	}
	p.EntryStart = start
	p.EntryRects = p.EntryRects[:0]
	listClip := sdl.Rect{X: p.ListRect.X + 2, Y: p.ListRect.Y + 2, W: p.ListRect.W - 4, H: p.ListRect.H - 4}
	_ = r.SetClipRect(&listClip)
	ly := p.ListRect.Y + listPad
	for i := start; i < end; i++ {
		e := p.Entries[i]
		row := sdl.Rect{X: p.ListRect.X + 6, Y: ly, W: p.ListRect.W - 12, H: rowH}
		hover := hit(row, s.mouseX, s.mouseY)
		if i == p.Sel {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, row, 4)
		} else if hover {
			setColor(r, lighter(currentTheme.BgPanel, 1.25))
			fillRoundRect(r, row, 4)
		}
		txtCol := currentTheme.Text
		iconCol := currentTheme.TextDim
		icon := "•"
		if e.isDir {
			icon = "▸"
			iconCol = currentTheme.Accent
			txtCol = currentTheme.TextBright
		}
		if i == p.Sel {
			txtCol = contrastText(currentTheme.Accent)
			iconCol = txtCol
		}
		drawText(r, s.font, row.X+8, ly+3, icon, iconCol)
		name := e.name
		maxW := row.W - 32
		for len(name) > 1 && textWidth(s.font, name) > maxW {
			_, size := utf8.DecodeLastRuneInString(name)
			name = name[:len(name)-size]
		}
		drawText(r, s.font, row.X+24, ly+3, name, txtCol)
		p.EntryRects = append(p.EntryRects, row)
		ly += rowH
	}
	if len(p.Entries) == 0 {
		empty := tr("Dossier vide", "Empty folder")
		drawText(r, s.font, p.ListRect.X+16, p.ListRect.Y+14, empty, currentTheme.TextMuted)
	}
	restoreRenderClip(r, oldClip)

	// Barre de défilement.
	if maxScroll > 0 && len(p.Entries) > 0 {
		track := sdl.Rect{X: p.ListRect.X + p.ListRect.W - 7, Y: p.ListRect.Y + 4, W: 3, H: p.ListRect.H - 8}
		setColor(r, currentTheme.Border)
		fillRoundRect(r, track, 2)
		thumbH := track.H * int32(visibleRows) / int32(len(p.Entries))
		if thumbH < 18 {
			thumbH = 18
		}
		thumbY := track.Y + (track.H-thumbH)*int32(p.Scroll)/int32(maxScroll)
		thumb := sdl.Rect{X: track.X, Y: thumbY, W: 3, H: thumbH}
		setColor(r, currentTheme.Accent)
		fillRoundRect(r, thumb, 2)
	}

	// Pied de fenêtre : message / erreur + boutons.
	footY := my + mh - footerH + 6
	info := p.Dir
	if p.PathErr != "" {
		info = p.PathErr
	}
	if p.PathEdit {
		info = tr("Entrée : aller au chemin saisi", "Enter: go to typed path")
	} else if p.Sel >= 0 && p.Sel < len(p.Entries) {
		info = p.Entries[p.Sel].path
	}
	infoCol := currentTheme.TextMuted
	if p.PathErr != "" {
		infoCol = currentTheme.Error
	}
	footClip := sdl.Rect{X: mx + 20, Y: footY - 2, W: mw - 40, H: s.lineH + 4}
	_ = r.SetClipRect(&footClip)
	infoTxt := info
	for len(infoTxt) > 4 && textWidth(s.font, infoTxt) > footClip.W {
		_, size := utf8.DecodeRuneInString(infoTxt)
		infoTxt = infoTxt[size:]
	}
	drawText(r, s.font, mx+20, footY, infoTxt, infoCol)
	restoreRenderClip(r, oldClip)

	btnH := s.lineH + 14
	by := my + mh - btnH - 14
	cancelLabel := tr("Annuler", "Cancel")
	openLabel := tr("Ouvrir", "Open")
	if p.Mode == "folder" {
		openLabel = tr("Choisir ce dossier", "Choose this folder")
	}
	openEnabled := true
	if p.Mode == "file" {
		openEnabled = p.Sel >= 0 && p.Sel < len(p.Entries) && !p.Entries[p.Sel].isDir
	}
	cw := textWidth(s.font, cancelLabel) + 32
	ow := textWidth(s.font, openLabel) + 32
	if cw < 90 {
		cw = 90
	}
	if ow < 90 {
		ow = 90
	}
	p.OpenRect = sdl.Rect{X: mx + mw - 18 - ow, Y: by, W: ow, H: btnH}
	p.CancelRect = sdl.Rect{X: p.OpenRect.X - 10 - cw, Y: by, W: cw, H: btnH}
	for _, b := range []struct {
		rect    sdl.Rect
		label   string
		primary bool
		enabled bool
	}{
		{p.CancelRect, cancelLabel, false, true},
		{p.OpenRect, openLabel, true, openEnabled},
	} {
		hover := hit(b.rect, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		txt := currentTheme.TextBright
		if b.primary {
			bg = currentTheme.Accent
			txt = contrastText(bg)
			if hover && b.enabled {
				bg = lighter(bg, 1.12)
				txt = contrastText(bg)
			}
			if !b.enabled {
				bg = darker(currentTheme.BgButton, 0.9)
				txt = currentTheme.TextMuted
			}
		} else if hover {
			bg = lighter(bg, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, b.rect, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, b.rect, RADIUS_SM)
		lw := textWidth(s.font, b.label)
		drawText(r, s.font, b.rect.X+(b.rect.W-lw)/2, b.rect.Y+7, b.label, txt)
	}
}
