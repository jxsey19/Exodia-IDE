package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	WINDOW_W_DEFAULT = 1280
	WINDOW_H_DEFAULT = 800
	TOPBAR_H         = 44
	FILEBAR_H        = 26
	STATUSBAR_H      = 28
	BOTTOMTABS_H     = 44
	PANEL_H          = 300
	MAX_TAB_W        = 200
	RADIUS           = 8
	RADIUS_SM        = 6
	EDITOR_PAD       = 6
	EDITOR_TEXT_PAD  = 4
)

type PanelKind int

const (
	PanelNone PanelKind = iota
	PanelTerminal
	PanelFiles
	PanelProblems
	PanelSettings
	PanelGit
)

type Tab struct {
	editor *Editor
	label  string
}

type CtxItem struct {
	label     string
	shortcut  string
	action    string
	separator bool
}

type Problem struct {
	tab      *Tab
	line     int
	col      int
	message  string
	severity int
	isLSP    bool
	lspLang  string
}

type ConfirmButton struct {
	label  string
	action string
}

type ConfirmDialog struct {
	title    string
	message  string
	buttons  []ConfirmButton
	rects    []sdl.Rect
	showLogo bool
}

type AppState struct {
	tabs         []*Tab
	currentTab   int
	nextUntitled int

	// home affiche l'écran d'accueil (Nouveau fichier / Ouvrir un fichier /
	// Ouvrir un dossier) sans fermer les onglets ouverts. Les onglets restent
	// accessibles depuis la barre supérieure.
	home bool

	panel           PanelKind
	terminal        *Terminal
	terminalFocused bool
	terminalScroll  int
	fileTree        *FileTree
	problems        []Problem

	font             *ttf.Font
	logo             *sdl.Texture
	logoW, logoH     int32
	fontSize         int
	tabWidth         int
	autosave         bool
	autosaveInterval int
	themeIndex       int
	formatOnSave     bool
	savedAt          time.Time

	inputMode   string
	inputBuffer string

	picker           *FilePicker
	nativePickerCh   chan nativePickerResult
	nativePickerMode string

	formatCh   chan formatResult
	formatting bool

	lspInstallCh  chan lspInstallResult
	lspInstalling string
	lspInstallLog string

	gitInfo         GitInfo
	gitCh           chan GitInfo
	gitLoading      bool
	gitPendingAgain bool
	gitScroll       int
	gitMaxScroll    int
	gitRects        []sdl.Rect
	gitActions      []string
	gitPaths        []string

	cursorRect      sdl.Rect
	suppressText    bool
	comp            completionState
	compCh          chan completionResult
	compSeq         int
	compPending     bool
	compAt          time.Time
	compTriggerKind int
	compTriggerChar string
	compExplicit    bool
	tabHistory      []*Tab

	pendingAfterSaveClose int
	pendingCloseTab       int
	pendingQuitSave       bool

	ctxVisible bool
	ctxX, ctxY int32
	ctxItems   []CtxItem

	langPicker    bool
	langFilter    string
	langSel       int
	langScroll    int
	langRects     []sdl.Rect
	langShown     []string
	langModalRect sdl.Rect

	confirm *ConfirmDialog

	tabRects        []sdl.Rect
	tabCloseRects   []sdl.Rect
	plusTabRect     sdl.Rect
	panelTabRects   []sdl.Rect
	statusLangRect  sdl.Rect
	fileRects       []sdl.Rect
	fileEntries     []FileEntry
	problemRects    []sdl.Rect
	problemItems    []Problem
	ctxItemRects    []sdl.Rect
	settingsRects   []sdl.Rect
	settingsActions []string
	welcomeRects    []sdl.Rect
	themeRects      []sdl.Rect
	trafficRects    [3]sdl.Rect

	terminalRect sdl.Rect
	editorRect   sdl.Rect
	panelRect    sdl.Rect

	fileScroll        int
	fileMaxScroll     int
	problemsScroll    int
	problemsMaxScroll int
	settingsScroll    int
	settingsMaxScroll int

	lastSearch string

	winW, winH     int32
	lineH, charW   int32
	visibleLines   int
	mouseX, mouseY int32
	dragging       bool
	quit           bool
}

// ---------- Helpers ----------

func hit(r sdl.Rect, x, y int32) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func setColor(r *sdl.Renderer, c sdl.Color) {
	_ = r.SetDrawColor(c.R, c.G, c.B, c.A)
}

// renderClip mémorise l'état complet du clip du renderer. SDL_RenderGetClipRect
// renvoie un rectangle nul lorsque le clip est désactivé ; le restaurer via
// SDL_RenderSetClipRect(&rect) activerait alors un clip vide, ce qui rendrait
// toutes les images suivantes invisibles. Il faut donc restaurer nil lorsque
// le clip était désactivé.
type renderClip struct {
	rect    sdl.Rect
	enabled bool
}

func saveRenderClip(r *sdl.Renderer) renderClip {
	return renderClip{rect: r.GetClipRect(), enabled: r.IsClipEnabled()}
}

func restoreRenderClip(r *sdl.Renderer, c renderClip) {
	if c.enabled {
		rect := c.rect
		_ = r.SetClipRect(&rect)
		return
	}
	_ = r.SetClipRect(nil)
}

func loadFont(size int) (*ttf.Font, error) {
	paths := []string{
		"/run/current-system/sw/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/TTF/DejaVuSansMono.ttf",
		"/usr/share/fonts/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf",
	}
	// Le chinois nécessite une police CJK (DejaVu Sans Mono ne couvre pas
	// les idéogrammes). On choisit une police monospace CJK si disponible.
	if uiLanguage == "zh" {
		zh := []string{
			"/usr/share/fonts/opentype/noto/NotoSansMonoCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansMonoCJK-Regular.ttc",
		}
		for _, fam := range []string{"Noto Sans Mono CJK SC", "Noto Sans CJK SC"} {
			if out, err := exec.Command("fc-match", "-f", "%{file}\n", fam).Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if p := strings.TrimSpace(line); p != "" {
						zh = append(zh, p)
					}
				}
			}
		}
		paths = append(zh, paths...)
	}
	if p := os.Getenv("EXODIA_FONT"); p != "" {
		paths = append([]string{p}, paths...)
	}
	for _, p := range paths {
		if f, err := ttf.OpenFont(p, size); err == nil {
			return f, nil
		}
	}
	if _, err := exec.LookPath("fc-match"); err == nil {
		if out, err := exec.Command("fc-match", "-f", "%{file}", "monospace").Output(); err == nil {
			p := strings.TrimSpace(string(out))
			if p != "" {
				if f, err := ttf.OpenFont(p, size); err == nil {
					return f, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("no monospace font found")
}

func textWidth(font *ttf.Font, text string) int32 {
	if font == nil || text == "" {
		return 0
	}
	w, _, err := font.SizeUTF8(text)
	if err != nil {
		return 0
	}
	return int32(w)
}

func textInputToString(t [32]byte) string {
	n := 0
	for n < len(t) && t[n] != 0 {
		n++
	}
	return string(t[:n])
}

func expandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if strings.HasPrefix(p, "~") && (p == "~" || strings.HasPrefix(p, "~")) {
		if p == "~" {
			if home, err := os.UserHomeDir(); err == nil {
				p = home
			}
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func rgbColor(v uint32) sdl.Color {
	return sdl.Color{R: uint8((v >> 16) & 0xFF), G: uint8((v >> 8) & 0xFF), B: uint8(v & 0xFF), A: 255}
}

func wrapText(font *ttf.Font, text string, maxW int32) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := ""
		for _, w := range words {
			try := w
			if cur != "" {
				try = cur + " " + w
			}
			if cur != "" && textWidth(font, try) > maxW {
				out = append(out, cur)
				cur = w
			} else {
				cur = try
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	return out
}

// ---------- AppState methods ----------

func (s *AppState) alert(title, message string) {
	s.closeCompletion()
	s.confirm = &ConfirmDialog{
		title:   title,
		message: message,
		buttons: []ConfirmButton{{label: tr("OK", "OK"), action: "cancel"}},
	}
}

func (s *AppState) pushTabHistory(tab *Tab) {
	if tab == nil {
		return
	}
	if n := len(s.tabHistory); n > 0 && s.tabHistory[n-1] == tab {
		return
	}
	s.tabHistory = append(s.tabHistory, tab)
	if len(s.tabHistory) > 32 {
		s.tabHistory = s.tabHistory[len(s.tabHistory)-32:]
	}
}

func (s *AppState) tabIndex(tab *Tab) int {
	for i, t := range s.tabs {
		if t == tab {
			return i
		}
	}
	return -1
}

// navigateBack revient à l'onglet précédemment consulté (navigation arrière).
// Retourne true si un onglet précédent a été retrouvé.
func (s *AppState) navigateBack() bool {
	for len(s.tabHistory) > 0 {
		last := s.tabHistory[len(s.tabHistory)-1]
		s.tabHistory = s.tabHistory[:len(s.tabHistory)-1]
		idx := s.tabIndex(last)
		if idx >= 0 && idx != s.currentTab {
			s.closeCompletion()
			s.currentTab = idx
			s.home = false
			s.terminalFocused = false
			return true
		}
	}
	return false
}

// showHome revient à l'écran d'accueil et ferme tous les états transitoires
// (sélecteur, menus, panneaux, saisie). Les onglets et leur contenu sont
// conservés ; cliquer sur un onglet ou créer/ouvrir un fichier quitte l'accueil.
func (s *AppState) showHome() {
	s.closeCompletion()
	s.picker = nil
	s.langPicker = false
	s.confirm = nil
	s.ctxVisible = false
	s.inputMode = ""
	s.inputBuffer = ""
	s.panel = PanelNone
	s.terminalFocused = false
	s.dragging = false
	s.pendingAfterSaveClose = -1
	s.pendingCloseTab = -1
	s.pendingQuitSave = false
	s.home = true
}

func (s *AppState) leaveHome() {
	s.home = false
}

func (s *AppState) newTab() {
	if cur := s.currentTabTab(); cur != nil {
		s.pushTabHistory(cur)
	}
	s.closeCompletion()
	ed := NewEditor()
	s.nextUntitled++
	label := fmt.Sprintf("untitled-%d.txt", s.nextUntitled)
	s.tabs = append(s.tabs, &Tab{editor: ed, label: label})
	s.currentTab = len(s.tabs) - 1
	s.terminalFocused = false
	s.home = false
}

func (s *AppState) currentTabTab() *Tab {
	if s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		return nil
	}
	return s.tabs[s.currentTab]
}

func (s *AppState) closeTabActually(idx int) {
	if idx < 0 || idx >= len(s.tabs) {
		return
	}
	closed := s.tabs[idx]
	if s.comp.editor == closed.editor {
		s.closeCompletion()
	}
	// Retire l'onglet fermé de l'historique de navigation.
	kept := s.tabHistory[:0]
	for _, t := range s.tabHistory {
		if t != closed {
			kept = append(kept, t)
		}
	}
	s.tabHistory = kept
	s.tabs[idx].editor.detachLSP()
	s.tabs = append(s.tabs[:idx], s.tabs[idx+1:]...)
	if len(s.tabs) == 0 {
		s.currentTab = 0
		s.terminalFocused = false
		s.home = true
		return
	}
	if s.currentTab >= len(s.tabs) {
		s.currentTab = len(s.tabs) - 1
	} else if idx < s.currentTab {
		s.currentTab--
	}
}

func (s *AppState) requestCloseTab(idx int) {
	if idx < 0 || idx >= len(s.tabs) {
		return
	}
	tab := s.tabs[idx]
	if !tab.editor.modified {
		s.closeTabActually(idx)
		return
	}
	if idx != s.currentTab {
		s.switchTab(idx)
	}
	s.confirm = &ConfirmDialog{
		title:   tr("Fermer l'onglet", "Close tab"),
		message: fmt.Sprintf(tr("« %s » contient des modifications non enregistrées.", "\"%s\" has unsaved changes."), tab.label),
		buttons: []ConfirmButton{
			{label: tr("Enregistrer", "Save"), action: "close_tab_save"},
			{label: tr("Ne pas enregistrer", "Don't save"), action: "close_tab_discard"},
			{label: tr("Annuler", "Cancel"), action: "cancel"},
		},
	}
	s.pendingCloseTab = idx
}

func (s *AppState) pendingCloseTabIndex() int { return s.pendingCloseTab }

func (s *AppState) requestQuit() {
	modified := 0
	for _, tab := range s.tabs {
		if tab.editor.modified {
			modified++
		}
	}
	if modified == 0 {
		s.quit = true
		return
	}
	btns := []ConfirmButton{
		{label: tr("Tout enregistrer et quitter", "Save all & quit"), action: "quit_save_all"},
		{label: tr("Quitter sans enregistrer", "Quit without saving"), action: "quit_discard"},
		{label: tr("Annuler", "Cancel"), action: "cancel"},
	}
	s.confirm = &ConfirmDialog{
		title:    tr("Quitter", "Quit"),
		message:  fmt.Sprintf(tr("%d fichier(s) contiennent des modifications non enregistrées.", "%d file(s) have unsaved changes."), modified),
		buttons:  btns,
		showLogo: true,
	}
}

func (s *AppState) executeConfirmAction(action string) {
	tabIdx := s.pendingCloseTab
	s.confirm = nil
	switch action {
	case "close_tab_save":
		if tabIdx >= 0 && tabIdx < len(s.tabs) {
			ed := s.tabs[tabIdx].editor
			if ed.isUntitled || ed.path == "" {
				s.pendingQuitSave = false
				s.pendingAfterSaveClose = tabIdx
				s.inputMode = "save"
				s.inputBuffer = "untitled.txt"
			} else {
				if err := ed.Save(ed.path); err != nil {
					s.alert(tr("Erreur", "Error"), err.Error())
					return
				}
				ed.NotifySave()
				s.tabs[tabIdx].label = filepath.Base(ed.path)
				s.closeTabActually(tabIdx)
			}
		}
	case "close_tab_discard":
		if tabIdx >= 0 && tabIdx < len(s.tabs) {
			s.closeTabActually(tabIdx)
		}
	case "quit_save_all":
		s.continueQuitSaveAll()
	case "quit_discard":
		s.quit = true
	default:
		s.pendingCloseTab = -1
	}
}

// continueQuitSaveAll enregistre les onglets modifiés un par un avant de quitter,
// en demandant un chemin pour les fichiers sans nom.
func (s *AppState) continueQuitSaveAll() {
	for i, tab := range s.tabs {
		if !tab.editor.modified {
			continue
		}
		if tab.editor.isUntitled || tab.editor.path == "" {
			s.switchTab(i)
			s.pendingQuitSave = true
			s.pendingAfterSaveClose = -1
			s.startSaveAs(tab.editor)
			return
		}
		if err := tab.editor.Save(tab.editor.path); err != nil {
			s.pendingQuitSave = false
			s.alert(tr("Erreur", "Error"), err.Error())
			return
		}
		tab.editor.NotifySave()
		tab.label = filepath.Base(tab.editor.path)
	}
	s.pendingQuitSave = false
	s.quit = true
}

func (s *AppState) openFileInTab(path string) {
	abs := expandPath(path)
	if abs == "" {
		return
	}
	if st, err := os.Stat(abs); err == nil && st.IsDir() {
		s.setFileTreeFromPath(abs)
		return
	}
	for i, tab := range s.tabs {
		if tab.editor.path == abs {
			s.home = false
			if i != s.currentTab {
				s.pushTabHistory(s.currentTabTab())
				s.closeCompletion()
				s.currentTab = i
				s.terminalFocused = false
			}
			return
		}
	}
	ed := NewEditor()
	if err := ed.OpenFile(abs); err != nil {
		s.alert(tr("Impossible d'ouvrir le fichier", "Cannot open file"), err.Error())
		return
	}
	s.pushTabHistory(s.currentTabTab())
	s.closeCompletion()
	s.tabs = append(s.tabs, &Tab{editor: ed, label: filepath.Base(abs)})
	s.currentTab = len(s.tabs) - 1
	s.terminalFocused = false
	s.home = false
}

func (s *AppState) setFileTreeFromPath(path string) {
	abs := expandPath(path)
	if abs == "" {
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		msg := abs
		if err != nil {
			msg = err.Error()
		}
		s.alert(tr("Dossier invalide", "Invalid folder"), msg)
		return
	}
	s.fileTree = NewFileTree(abs)
	s.panel = PanelFiles
	s.fileScroll = 0
	s.home = false
	s.gitInfo = GitInfo{}
	s.gitScroll = 0
	if len(s.tabs) == 0 {
		s.newTab()
	}
}

func (s *AppState) openPath(path string) {
	abs := expandPath(path)
	if abs == "" {
		return
	}
	st, err := os.Stat(abs)
	if err != nil {
		s.alert(tr("Chemin introuvable", "Path not found"), err.Error())
		return
	}
	if st.IsDir() {
		s.setFileTreeFromPath(abs)
		return
	}
	s.openFileInTab(abs)
}

func (s *AppState) openFileDialog() {
	if s.picker != nil || s.nativePickerCh != nil {
		return
	}
	s.closeCompletion()
	if s.startNativePicker("file") {
		return
	}
	s.openInternalPicker("file")
}

func (s *AppState) openFolderDialog() {
	if s.picker != nil || s.nativePickerCh != nil {
		return
	}
	s.closeCompletion()
	if s.startNativePicker("folder") {
		return
	}
	s.openInternalPicker("folder")
}

func (s *AppState) ensureTerminal() {
	if s.terminal != nil {
		return
	}
	t, err := NewTerminal(30, 100)
	if err != nil {
		s.alert(tr("Terminal", "Terminal"), err.Error())
		return
	}
	s.terminal = t
}

func (s *AppState) termWrite(data []byte) {
	if s.terminal == nil {
		return
	}
	s.terminalScroll = 0
	s.terminal.Write(data)
}

// reloadFont recharge la police courante (ex. changement de langue vers le
// chinois qui requiert une police CJK).
func (s *AppState) reloadFont() {
	f, err := loadFont(s.fontSize)
	if err != nil {
		return
	}
	if s.font != nil {
		s.font.Close()
	}
	s.font = f
	clearTextCache()
}

func (s *AppState) changeFontSize(delta int) {
	newSize := s.fontSize + delta
	if newSize < 8 || newSize > 40 {
		return
	}
	f, err := loadFont(newSize)
	if err != nil {
		return
	}
	if s.font != nil {
		s.font.Close()
	}
	s.font = f
	s.fontSize = newSize
	clearTextCache()
	s.persistSettings()
}

func (s *AppState) setUILanguage(lang string) {
	setUILanguage(lang)
	s.persistSettings()
}

func (s *AppState) persistSettings() {
	saveSettings(Settings{
		FontSize:         s.fontSize,
		TabWidth:         s.tabWidth,
		Autosave:         s.autosave,
		AutosaveInterval: s.autosaveInterval,
		ThemeIndex:       s.themeIndex,
		UILanguage:       uiLanguage,
		FormatOnSave:     s.formatOnSave,
	})
}

func (s *AppState) tickAutosave() {
	if !s.autosave {
		return
	}
	now := time.Now()
	for _, tab := range s.tabs {
		ed := tab.editor
		if !ed.modified || ed.isUntitled || ed.path == "" {
			continue
		}
		if now.Sub(ed.lastSaveTime) < time.Duration(s.autosaveInterval)*time.Second {
			continue
		}
		if err := ed.Save(ed.path); err == nil {
			ed.NotifySave()
			tab.label = filepath.Base(ed.path)
			s.notifyGitChanged()
		}
	}
}

func (s *AppState) updateProblems() {
	s.problems = s.problems[:0]
	for _, tab := range s.tabs {
		ed := tab.editor
		for _, d := range ed.CurrentDiagnostics() {
			s.problems = append(s.problems, Problem{
				tab:      tab,
				line:     d.Range.Start.Line,
				col:      d.Range.Start.Character,
				message:  d.Message,
				severity: d.Severity,
			})
		}
	}
	// Les erreurs d'abord, puis les avertissements.
	sort.SliceStable(s.problems, func(i, j int) bool { return s.problems[i].severity < s.problems[j].severity })
	errs := LSPErrorsSnapshot()
	langs := make([]string, 0, len(errs))
	for l := range errs {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	for _, l := range langs {
		s.problems = append(s.problems, Problem{
			message:  errs[l],
			severity: 3,
			isLSP:    true,
			lspLang:  l,
		})
	}
}

func (s *AppState) saveCurrent() {
	if len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor
	if ed.isUntitled || ed.path == "" {
		s.pendingAfterSaveClose = -1
		s.startSaveAs(ed)
		return
	}
	if s.formatOnSave && !s.formatting {
		if s.startFormatting(true, false) {
			return
		}
	}
	s.saveEditorRaw(ed)
}

func (s *AppState) startSaveAs(ed *Editor) {
	s.inputMode = "save"
	if ed.path != "" {
		s.inputBuffer = ed.path
		return
	}
	s.inputBuffer = "untitled.txt"
	for _, tab := range s.tabs {
		if tab.editor == ed {
			s.inputBuffer = tab.label
			break
		}
	}
}

func (s *AppState) executeInputMode() {
	buf := strings.TrimSpace(s.inputBuffer)
	mode := s.inputMode
	s.inputMode = ""
	s.inputBuffer = ""
	switch mode {
	case "find":
		if buf != "" && len(s.tabs) > 0 {
			s.lastSearch = buf
			ed := s.tabs[s.currentTab].editor
			if pos := ed.FindNext(buf, ed.cursor); pos >= 0 {
				ed.EnsureCursorVisible(s.visibleLines)
			}
		}
	case "goto":
		if len(s.tabs) > 0 {
			line, _ := strconv.Atoi(buf)
			if line > 0 {
				ed := s.tabs[s.currentTab].editor
				ed.GotoLine(line)
				ed.EnsureCursorVisible(s.visibleLines)
			}
		}
	case "save":
		if buf == "" || len(s.tabs) == 0 {
			s.pendingAfterSaveClose = -1
			s.pendingQuitSave = false
			return
		}
		path := expandPath(buf)
		ed := s.tabs[s.currentTab].editor
		if err := ed.Save(path); err != nil {
			s.alert(tr("Erreur d'enregistrement", "Save error"), err.Error())
			s.pendingAfterSaveClose = -1
			s.pendingQuitSave = false
			return
		}
		s.savedAt = time.Now()
		ed.NotifySave()
		s.tabs[s.currentTab].label = filepath.Base(path)
		s.notifyGitChanged()
		if s.pendingQuitSave {
			s.continueQuitSaveAll()
			return
		}
		if s.pendingAfterSaveClose >= 0 && s.pendingAfterSaveClose < len(s.tabs) {
			idx := s.pendingAfterSaveClose
			s.pendingAfterSaveClose = -1
			s.closeTabActually(idx)
		}
	case "open":
		s.pendingAfterSaveClose = -1
		if buf != "" {
			s.openPath(buf)
		}
	case "open_folder":
		s.pendingAfterSaveClose = -1
		if buf != "" {
			s.setFileTreeFromPath(buf)
		}
	case "vsix":
		if buf != "" {
			s.startVSIXImport(buf)
		}
	case "git_commit":
		if buf != "" {
			s.finishGitCommit(buf)
		}
	case "git_branch":
		if buf != "" {
			s.finishGitBranch(buf)
		}
	}
}

func (s *AppState) openLanguagePicker() {
	s.closeCompletion()
	s.langPicker = true
	s.langFilter = ""
	s.langSel = 0
	s.langScroll = 0
}

func (s *AppState) filteredLanguages() []string {
	f := strings.ToLower(strings.TrimSpace(s.langFilter))
	items := make([]string, 0, len(languageOrder)+1)
	if f == "" || strings.Contains("auto detection detect", f) || strings.Contains("automatique", f) {
		items = append(items, "")
	}
	for _, id := range languageOrder {
		name := strings.ToLower(langName(id))
		if f == "" || strings.Contains(name, f) || strings.Contains(id, f) {
			items = append(items, id)
		}
	}
	return items
}

func untitledBaseName(label string) string {
	ext := filepath.Ext(label)
	base := strings.TrimSuffix(label, ext)
	if base == "" {
		return label
	}
	return base
}

// applyLanguageChoice applique la langue choisie et met aussitôt à jour
// l'extension du fichier (renommage réel pour un fichier enregistré, libellé
// de l'onglet pour un fichier non encore enregistré).
func (s *AppState) applyLanguageChoice(id string) {
	s.langPicker = false
	if len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		return
	}
	tab := s.tabs[s.currentTab]
	ed := tab.editor
	if ed == nil {
		return
	}
	if id == "" {
		// Auto : un fichier non enregistré retrouve l'extension texte par
		// défaut ; un fichier existant conserve son extension actuelle.
		if ed.isUntitled || ed.path == "" {
			ext := ".txt"
			if filepath.Ext(tab.label) != ext {
				tab.label = untitledBaseName(tab.label) + ext
			}
		}
		ed.SetLanguage("")
		return
	}
	ext := languageExtension(id)
	if ed.isUntitled || ed.path == "" {
		if ext != "" && filepath.Ext(tab.label) != ext {
			tab.label = untitledBaseName(tab.label) + ext
		}
		ed.SetLanguage(id)
		return
	}
	oldPath := ed.path
	oldExt := filepath.Ext(oldPath)
	base := strings.TrimSuffix(oldPath, oldExt)
	if base == "" {
		base = oldPath
	}
	newPath := base + ext
	if newPath != oldPath {
		if _, err := os.Stat(newPath); err == nil {
			s.alert(tr("Renommage impossible", "Cannot rename"),
				fmt.Sprintf(tr("Le fichier « %s » existe déjà ; l'extension n'a pas été modifiée.",
					"The file \"%s\" already exists; the extension was not changed."), filepath.Base(newPath)))
			return
		} else if !os.IsNotExist(err) {
			s.alert(tr("Renommage impossible", "Cannot rename"), err.Error())
			return
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			s.alert(tr("Renommage impossible", "Cannot rename"), err.Error())
			return
		}
		ed.SetLanguageAndPath(id, newPath)
		tab.label = filepath.Base(newPath)
		if s.fileTree != nil {
			s.fileTree.Refresh()
		}
		s.notifyGitChanged()
		return
	}
	ed.SetLanguage(id)
}

// ---------- Presse-papiers / menu contextuel ----------

func copyToClipboard(ed *Editor) {
	if !ed.HasSelection() {
		return
	}
	s, en := ed.SelectionRange()
	content := ed.buffer.GetRange(s, en-s)
	if len(content) == 0 {
		return
	}
	if _, err := exec.LookPath("wl-copy"); err == nil {
		cmd := exec.Command("wl-copy")
		cmd.Stdin = bytes.NewReader(content)
		if cmd.Run() == nil {
			return
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		cmd := exec.Command("xclip", "-selection", "clipboard")
		cmd.Stdin = bytes.NewReader(content)
		if cmd.Run() == nil {
			return
		}
	}
	if _, err := exec.LookPath("xsel"); err == nil {
		cmd := exec.Command("xsel", "--clipboard", "--input")
		cmd.Stdin = bytes.NewReader(content)
		_ = cmd.Run()
	}
}

func readClipboard() []byte {
	if _, err := exec.LookPath("wl-paste"); err == nil {
		if out, err := exec.Command("wl-paste", "--no-newline").Output(); err == nil && len(out) > 0 {
			return out
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		if out, err := exec.Command("xclip", "-selection", "clipboard", "-o").Output(); err == nil && len(out) > 0 {
			return out
		}
	}
	if _, err := exec.LookPath("xsel"); err == nil {
		if out, err := exec.Command("xsel", "--clipboard", "--output").Output(); err == nil && len(out) > 0 {
			return out
		}
	}
	return nil
}

func pasteFromClipboard(ed *Editor) {
	if content := readClipboard(); len(content) > 0 {
		ed.InsertText(string(content))
	}
}

func showContextMenu(s *AppState, x, y int32) {
	s.ctxVisible = true
	s.ctxX = x
	s.ctxY = y
	s.ctxItems = []CtxItem{
		{label: tr("Copier", "Copy"), shortcut: "Ctrl+C", action: "copy"},
		{label: tr("Couper", "Cut"), shortcut: "Ctrl+X", action: "cut"},
		{label: tr("Coller", "Paste"), shortcut: "Ctrl+V", action: "paste"},
		{label: tr("Tout sélectionner", "Select all"), shortcut: "Ctrl+A", action: "select_all"},
		{separator: true},
		{label: tr("Aller à la ligne", "Go to Line"), shortcut: "Ctrl+G", action: "goto_line"},
		{label: tr("Rechercher", "Find"), shortcut: "Ctrl+F", action: "find"},
		{separator: true},
		{label: tr("Changer le langage de programmation", "Change programming language"), shortcut: "Ctrl+Shift+L", action: "change_language"},
		{label: tr("Formater le document", "Format document"), shortcut: "Ctrl+Shift+I", action: "format"},
		{label: tr("Enregistrer", "Save"), shortcut: "Ctrl+S", action: "save"},
		{label: tr("Fermer l'onglet", "Close tab"), shortcut: "Ctrl+W", action: "close_tab"},
		{separator: true},
		{label: tr("Ouvrir dans le terminal", "Open in Terminal"), action: "open_terminal"},
	}
}

func executeCtxAction(s *AppState, action string) {
	if action == "open_terminal" {
		if s.panel != PanelTerminal {
			s.panel = PanelTerminal
			s.ensureTerminal()
		}
		if len(s.tabs) > 0 && s.terminal != nil {
			ed := s.tabs[s.currentTab].editor
			if ed.path != "" {
				s.termWrite([]byte("cd " + shellQuote(filepath.Dir(ed.path)) + "\n"))
			}
		}
		s.terminalFocused = true
		return
	}
	if len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor
	switch action {
	case "copy":
		copyToClipboard(ed)
	case "cut":
		copyToClipboard(ed)
		ed.DeleteBack()
		ed.NotifyChange()
	case "paste":
		pasteFromClipboard(ed)
		ed.NotifyChange()
	case "select_all":
		ed.SelectAll()
	case "goto_line":
		s.inputMode = "goto"
		s.inputBuffer = ""
	case "find":
		s.inputMode = "find"
		s.inputBuffer = ""
	case "change_language":
		s.openLanguagePicker()
	case "format":
		s.formatCurrentDocument()
	case "save":
		s.saveCurrent()
	case "close_tab":
		s.requestCloseTab(s.currentTab)
	}
}

// ---------- Layout / métriques ----------

func computeLayout(s *AppState, w, h int32) {
	s.winW, s.winH = w, h
	if s.font != nil {
		_, lhInt, _ := s.font.SizeUTF8("M")
		lh := int32(lhInt) + 4
		if lh < 8 {
			lh = 8
		}
		cw, _, _ := s.font.SizeUTF8("M")
		if cw < 1 {
			cw = 1
		}
		s.lineH = lh
		s.charW = int32(cw)
	}
	if s.lineH < 1 {
		s.lineH = 18
	}
	if s.charW < 1 {
		s.charW = 9
	}

	editY := int32(TOPBAR_H + FILEBAR_H)
	totalH := h - editY - STATUSBAR_H - BOTTOMTABS_H
	if totalH < 100 {
		totalH = 100
	}

	var panelH int32
	if s.panel != PanelNone {
		base := int32(PANEL_H)
		if s.panel == PanelSettings {
			base = 400
		}
		if s.panel == PanelGit {
			base = 360
		}
		panelH = base
		if panelH > h/2 {
			panelH = h / 2
		}
		if panelH > totalH-80 {
			panelH = totalH - 80
		}
		if panelH < 80 {
			panelH = 80
		}
	}
	editH := totalH - panelH
	if editH < 80 {
		editH = 80
	}
	s.editorRect = sdl.Rect{X: 12, Y: editY + 4, W: w - 24, H: editH - 8}
	if s.editorRect.W < 10 {
		s.editorRect.W = 10
	}
	if s.editorRect.H < 10 {
		s.editorRect.H = 10
	}
	if s.panel != PanelNone {
		panelY := h - STATUSBAR_H - BOTTOMTABS_H - panelH
		s.panelRect = sdl.Rect{X: 8, Y: panelY + 2, W: w - 16, H: panelH - 4}
		if s.panelRect.W < 10 {
			s.panelRect.W = 10
		}
		if s.panelRect.H < 10 {
			s.panelRect.H = 10
		}
	}
	s.visibleLines = int((s.editorRect.H - 2*EDITOR_PAD) / s.lineH)
	if s.visibleLines < 1 {
		s.visibleLines = 1
	}
}

func (s *AppState) editorGutter(ed *Editor) int32 {
	digits := len(fmt.Sprintf("%d", len(ed.lineStarts)))
	if digits < 2 {
		digits = 2
	}
	return int32(digits)*s.charW + 26
}

// ---------- Rendu macOS-like ----------

func drawTopBar(r *sdl.Renderer, s *AppState, w int32) {
	setColor(r, currentTheme.BgTopBar)
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: w, H: TOPBAR_H})
	setColor(r, darker(currentTheme.BgTopBar, 0.7))
	_ = r.FillRect(&sdl.Rect{X: 0, Y: TOPBAR_H - 1, W: w, H: 1})

	tlColors := []sdl.Color{
		{R: 0xFF, G: 0x5F, B: 0x57, A: 0xFF},
		{R: 0xFE, G: 0xBC, B: 0x2E, A: 0xFF},
		{R: 0x28, G: 0xC8, B: 0x40, A: 0xFF},
	}
	tlX := int32(14)
	tlY := int32(TOPBAR_H/2 - 7)
	for i := 0; i < 3; i++ {
		setColor(r, darker(tlColors[i], 0.7))
		fillCircle(r, tlX+7, tlY+7, 7)
		setColor(r, tlColors[i])
		fillCircle(r, tlX+7, tlY+7, 6)
		s.trafficRects[i] = sdl.Rect{X: tlX, Y: tlY, W: 16, H: 16}
		tlX += 22
	}

	x := int32(88)
	s.tabRects = s.tabRects[:0]
	s.tabCloseRects = s.tabCloseRects[:0]

	for i, tab := range s.tabs {
		tw := textWidth(s.font, tab.label)
		tabW := tw + 52
		if tabW > MAX_TAB_W {
			tabW = MAX_TAB_W
		}
		if x+tabW > w-50 {
			break
		}
		tabRect := sdl.Rect{X: x, Y: 6, W: tabW, H: TOPBAR_H - 12}
		s.tabRects = append(s.tabRects, tabRect)

		if i == s.currentTab {
			setColor(r, lighter(currentTheme.BgTopBar, 1.4))
			fillRoundRect(r, tabRect, RADIUS_SM)
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, sdl.Rect{X: tabRect.X + 12, Y: tabRect.Y + tabRect.H - 3, W: tabRect.W - 24, H: 2}, 1)
		} else if hit(tabRect, s.mouseX, s.mouseY) {
			setColor(r, lighter(currentTheme.BgTopBar, 1.15))
			fillRoundRect(r, tabRect, RADIUS_SM)
		}

		lbl := tab.label
		if tab.editor.modified {
			lbl = "* " + lbl
		}
		labelColor := currentTheme.TextDim
		if i == s.currentTab {
			labelColor = currentTheme.TextBright
		}
		// Tronque le label s'il dépasse.
		maxLblW := tabW - 44
		if textWidth(s.font, lbl) > maxLblW && len(lbl) > 3 {
			for len(lbl) > 1 && textWidth(s.font, lbl+"…") > maxLblW {
				lbl = lbl[:len(lbl)-1]
				for len(lbl) > 0 && (lbl[len(lbl)-1]&0xC0) == 0x80 {
					lbl = lbl[:len(lbl)-1]
				}
			}
			lbl += "…"
		}
		drawText(r, s.font, x+12, 14, lbl, labelColor)

		closeX := x + tabW - 26
		closeR := sdl.Rect{X: closeX - 4, Y: 10, W: 22, H: 22}
		if hit(closeR, s.mouseX, s.mouseY) {
			setColor(r, currentTheme.Error)
			fillCircle(r, closeX+7, 21, 9)
		}
		drawText(r, s.font, closeX, 13, "x", currentTheme.TextDim)
		s.tabCloseRects = append(s.tabCloseRects, closeR)

		x += tabW + 4
	}

	s.plusTabRect = sdl.Rect{X: x, Y: 6, W: 32, H: TOPBAR_H - 12}
	if hit(s.plusTabRect, s.mouseX, s.mouseY) {
		setColor(r, lighter(currentTheme.BgTopBar, 1.2))
		fillRoundRect(r, s.plusTabRect, RADIUS_SM)
	}
	drawText(r, s.font, x+11, 12, "+", currentTheme.TextBright)

	if len(s.tabs) > 0 && s.currentTab < len(s.tabs) {
		label := s.tabs[s.currentTab].label
		lw, lh := s.logoDrawSize(26)
		gap := int32(0)
		suffix := label
		if lw > 0 {
			gap = 6
			suffix = "— " + label
		}
		tw := textWidth(s.font, suffix)
		total := lw + gap + tw
		if w-total-14 > x+40 {
			lx := w - total - 14
			if lw > 0 {
				drawLogo(r, s, lx, (TOPBAR_H-lh)/2, lh)
				lx += lw + gap
			}
			drawText(r, s.font, lx, 14, suffix, currentTheme.TextDim)
		}
	}
}

func (s *AppState) inputPrefix() string {
	switch s.inputMode {
	case "goto":
		return tr("Aller à la ligne : ", "Go to line: ")
	case "save":
		return tr("Enregistrer sous : ", "Save as: ")
	case "open":
		return tr("Ouvrir : ", "Open: ")
	case "open_folder":
		return tr("Ouvrir le dossier : ", "Open folder: ")
	case "vsix":
		return tr("Importer un VSIX (chemin, URL ou éditeur.extension) : ", "Import VSIX (path, URL or publisher.extension): ")
	case "git_commit":
		return tr("Message de validation : ", "Commit message: ")
	case "git_branch":
		return tr("Nom de la nouvelle branche : ", "New branch name: ")
	default:
		return tr("Rechercher : ", "Find: ")
	}
}

func drawFileBar(r *sdl.Renderer, s *AppState, w int32) {
	setColor(r, currentTheme.BgTabInactive)
	_ = r.FillRect(&sdl.Rect{X: 0, Y: TOPBAR_H, W: w, H: FILEBAR_H})
	setColor(r, darker(currentTheme.BgTabInactive, 0.7))
	_ = r.FillRect(&sdl.Rect{X: 0, Y: TOPBAR_H + FILEBAR_H - 1, W: w, H: 1})

	if s.inputMode != "" {
		prefix := s.inputPrefix()
		txt := prefix + s.inputBuffer + "_"
		need := textWidth(s.font, txt) + 24
		if need < 320 {
			need = 320
		}
		if need > w-24 {
			need = w - 24
		}
		searchRect := sdl.Rect{X: 12, Y: TOPBAR_H + 3, W: need, H: FILEBAR_H - 6}
		setColor(r, darker(currentTheme.BgPanel, 0.8))
		fillRoundRect(r, searchRect, RADIUS_SM)
		setColor(r, currentTheme.Accent)
		strokeRoundRect(r, searchRect, RADIUS_SM)
		old := saveRenderClip(r)
		clip := sdl.Rect{X: searchRect.X + 8, Y: searchRect.Y, W: searchRect.W - 16, H: searchRect.H}
		if clip.W > 0 {
			_ = r.SetClipRect(&clip)
			drawText(r, s.font, searchRect.X+10, searchRect.Y+2, txt, currentTheme.TextBright)
			restoreRenderClip(r, old)
		}
		return
	}
	if s.home || len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor
	label := s.tabs[s.currentTab].label
	if ed.path != "" {
		label = ed.path
	}
	tw := textWidth(s.font, label)
	maxW := w - 40
	if tw > maxW && len(label) > 4 {
		for len(label) > 1 && textWidth(s.font, "…"+label) > maxW {
			label = label[1:]
		}
		label = "…" + label
		tw = textWidth(s.font, label)
	}
	drawText(r, s.font, (w-tw)/2, TOPBAR_H+5, label, currentTheme.TextDim)
}

func expandTabsToken(seg string, startCol, tabWidth int) string {
	if !strings.ContainsRune(seg, '\t') {
		return seg
	}
	var sb strings.Builder
	col := startCol
	for _, rn := range seg {
		if rn == '\t' {
			next := ((col / tabWidth) + 1) * tabWidth
			if next <= col {
				next = col + tabWidth
			}
			sb.WriteString(strings.Repeat(" ", next-col))
			col = next
		} else {
			sb.WriteRune(rn)
			if rn >= 0x20 {
				col++
			}
		}
	}
	return sb.String()
}

func drawEditor(r *sdl.Renderer, s *AppState) {
	rect := s.editorRect
	setColor(r, currentTheme.BgEditor)
	fillRoundRect(r, rect, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, rect, RADIUS)

	if len(s.tabs) == 0 || s.currentTab < 0 || s.currentTab >= len(s.tabs) {
		// Message d'accueil dans l'éditeur vide.
		hint := tr("Ctrl+N : nouveau fichier    Ctrl+O : ouvrir    Ctrl+Shift+O : ouvrir un dossier",
			"Ctrl+N: new file    Ctrl+O: open    Ctrl+Shift+O: open folder")
		hw := textWidth(s.font, hint)
		drawText(r, s.font, rect.X+(rect.W-hw)/2, rect.Y+rect.H-26, hint, currentTheme.TextMuted)
		return
	}
	ed := s.tabs[s.currentTab].editor
	lang := ed.Language()

	lineH := s.lineH
	charW := s.charW
	tabW := s.tabWidth
	if tabW < 1 {
		tabW = 4
	}
	maxLines := s.visibleLines
	ed.EnsureCursorVisible(maxLines)

	gutter := s.editorGutter(ed)
	textX := rect.X + gutter + EDITOR_TEXT_PAD
	_, lhInt, _ := s.font.SizeUTF8("M")
	textTopOffset := (lineH - int32(lhInt)) / 2
	if textTopOffset < 0 {
		textTopOffset = 0
	}

	selStart, selEnd := -1, -1
	if ed.HasSelection() {
		selStart, selEnd = ed.SelectionRange()
	}
	curLine := ed.CursorLine()
	diags := ed.CurrentDiagnostics()
	diagSev := make(map[int]int, len(diags))
	for _, d := range diags {
		if old, ok := diagSev[d.Range.Start.Line]; !ok || d.Severity < old {
			diagSev[d.Range.Start.Line] = d.Severity
		}
	}

	lastVisible := ed.scrollY + maxLines - 1
	if lastVisible >= len(ed.lineStarts) {
		lastVisible = len(ed.lineStarts) - 1
	}
	states := ed.EnsureLineStates(lang, lastVisible)

	textClip := sdl.Rect{X: textX - 2, Y: rect.Y + 2, W: rect.W - gutter - EDITOR_TEXT_PAD - 10, H: rect.H - 4}
	for vis := 0; vis < maxLines; vis++ {
		l := vis + ed.scrollY
		if l >= len(ed.lineStarts) {
			break
		}
		y := rect.Y + EDITOR_PAD + int32(vis)*lineH

		if l == curLine {
			setColor(r, currentTheme.BgCurrentLine)
			fillRoundRect(r, sdl.Rect{X: rect.X + 4, Y: y, W: rect.W - 8, H: lineH}, 4)
		}

		if sev, ok := diagSev[l]; ok {
			marker := "E"
			markerCol := currentTheme.Error
			switch sev {
			case 1:
				marker, markerCol = "E", currentTheme.Error
			case 2:
				marker, markerCol = "W", currentTheme.Warning
			case 3:
				marker, markerCol = "I", currentTheme.Info
			case 4:
				marker, markerCol = "H", currentTheme.Hint
			}
			drawText(r, s.font, rect.X+8, y+textTopOffset, marker, markerCol)
		}

		numStr := strconv.Itoa(l + 1)
		numW := int32(len(numStr)) * charW
		drawText(r, s.font, rect.X+gutter-8-numW, y+textTopOffset, numStr, currentTheme.TextMuted)

		if textClip.W > 0 && textClip.H > 0 {
			oldClip := saveRenderClip(r)
			_ = r.SetClipRect(&textClip)
			lineStart := ed.lineStarts[l]
			lineEnd := ed.LineEnd(l)
			lineBytes := ed.lineBytes(l)
			lineStr := string(lineBytes)

			// Sélection
			if selStart >= 0 && selEnd > selStart && selStart <= lineEnd && selEnd > lineStart {
				cs := selStart
				if cs < lineStart {
					cs = lineStart
				}
				ce := selEnd
				if ce > lineEnd {
					ce = lineEnd
				}
				startCol := ed.LineColForOffset(l, cs-lineStart, tabW)
				endCol := ed.LineColForOffset(l, ce-lineStart, tabW)
				if selEnd > lineEnd && selStart <= lineEnd {
					endCol++
				}
				if endCol > startCol {
					setColor(r, currentTheme.Selection)
					fillRoundRect(r, sdl.Rect{
						X: textX + int32(startCol)*charW,
						Y: y + 1,
						W: int32(endCol-startCol) * charW,
						H: lineH - 2,
					}, 3)
				}
			}

			if len(lineStr) > 0 {
				st := LineState{}
				if l < len(states) {
					st = states[l]
				}
				tokens, _ := tokenizeLineState(lineStr, lang, st)
				for _, tok := range tokens {
					if tok.Start < 0 || tok.Start >= len(lineStr) {
						continue
					}
					end := tok.Start + tok.Len
					if end > len(lineStr) {
						end = len(lineStr)
					}
					col := currentTheme.Text
					switch tok.Kind {
					case TokKeyword:
						col = currentTheme.Keyword
					case TokString:
						col = currentTheme.String
					case TokComment:
						col = currentTheme.Comment
					case TokNumber:
						col = currentTheme.Number
					case TokType:
						col = currentTheme.Type
					}
					startDisp := ed.LineColForOffset(l, tok.Start, tabW)
					seg := expandTabsToken(lineStr[tok.Start:end], startDisp, tabW)
					drawText(r, s.font, textX+int32(startDisp)*charW, y+textTopOffset, seg, col)
				}
			}
			drawDiagnosticUnderlines(r, ed, diags, l, textX, y+lineH-4, charW, tabW)
			restoreRenderClip(r, oldClip)
		}
	}

	// Curseur
	if curLine >= ed.scrollY && curLine < ed.scrollY+maxLines {
		cx := textX + int32(ed.CursorDisplayCol(tabW))*charW
		cy := rect.Y + EDITOR_PAD + int32(curLine-ed.scrollY)*lineH
		s.cursorRect = sdl.Rect{X: cx, Y: cy, W: 2, H: lineH}
		setColor(r, currentTheme.TextBright)
		_ = r.FillRect(&sdl.Rect{X: cx, Y: cy + 1, W: 2, H: lineH - 2})
	}
}

// drawDiagnosticUnderlines ondule sous les erreurs (rouge) et les
// avertissements de la ligne donnée.
func drawDiagnosticUnderlines(r *sdl.Renderer, ed *Editor, diags []LSPDiagnostic, line int, textX, y, charW int32, tabW int) {
	lineStart, lineEnd := ed.lineStarts[line], ed.LineEnd(line)
	// Les avertissements d'abord, pour que le rouge reste au-dessus.
	for _, sev := range []int{2, 1} {
		for _, d := range diags {
			if d.Severity != sev || line < d.Range.Start.Line || line > d.Range.End.Line {
				continue
			}
			from, to := lineStart, lineEnd
			if line == d.Range.Start.Line {
				from = ed.OffsetForLSPPosition(line, d.Range.Start.Character)
			}
			if line == d.Range.End.Line {
				to = ed.OffsetForLSPPosition(line, d.Range.End.Character)
			}
			from = max(lineStart, min(from, lineEnd))
			to = max(from, min(to, lineEnd))
			startCol := ed.LineColForOffset(line, from-lineStart, tabW)
			endCol := max(ed.LineColForOffset(line, to-lineStart, tabW), startCol+1)
			if sev == 1 {
				setColor(r, currentTheme.Error)
			} else {
				setColor(r, currentTheme.Warning)
			}
			x, end := textX+int32(startCol)*charW, textX+int32(endCol)*charW
			for up := true; x < end; x, up = x+3, !up {
				y1, y2 := y+3, y
				if !up {
					y1, y2 = y, y+3
				}
				x2 := min(x+3, end)
				_ = r.DrawLine(x, y1, x2, y2)
				_ = r.DrawLine(x, y1+1, x2, y2+1)
			}
		}
	}
}

func drawWelcome(r *sdl.Renderer, s *AppState, w, h int32) {
	area := s.editorRect
	if area.H < 260 {
		area = sdl.Rect{X: 12, Y: TOPBAR_H + FILEBAR_H + 4, W: w - 24, H: h - TOPBAR_H - FILEBAR_H - STATUSBAR_H - BOTTOMTABS_H - 8}
	}
	centerY := area.Y + area.H/2
	lineH := s.lineH
	if lineH < 1 {
		lineH = 18
	}

	sub := tr("Léger comme un éditeur, puissant comme un IDE, libre comme ton code.",
		"Light as an editor, powerful as an IDE, free as your code.")
	hint := tr("Ctrl+Shift+L : changer le langage de programmation   •   Ctrl+Shift+O : ouvrir un dossier",
		"Ctrl+Shift+L: change programming language   •   Ctrl+Shift+O: open folder")
	labels := []string{
		tr("Nouveau fichier", "New file"),
		tr("Ouvrir un fichier", "Open a file"),
		tr("Ouvrir un dossier", "Open a folder"),
	}
	btnW := int32(210)
	btnH := int32(44)
	gap := int32(16)
	totalW := int32(len(labels))*btnW + int32(len(labels)-1)*gap

	logoH := int32(132)
	if area.H < 480 {
		logoH = 96
	}
	if area.H < 340 {
		logoH = 64
	}
	logoW, logoH := s.logoDrawSize(logoH)
	const (
		accentH    = int32(3)
		accentW    = int32(60)
		gapLogo    = int32(10)
		gapAccent  = int32(14)
		gapSub     = int32(30)
		gapButtons = int32(24)
	)
	copyLine := exodiaVersionLine()
	const gapCopy = int32(14)
	totalH := logoH + gapLogo + accentH + gapAccent + lineH + gapSub + btnH + gapButtons + lineH + gapCopy + lineH
	if totalH > area.H-16 && logoH > 40 {
		reduction := totalH - (area.H - 16)
		if reduction > logoH-40 {
			reduction = logoH - 40
		}
		logoH -= reduction
		logoW, logoH = s.logoDrawSize(logoH)
		totalH = logoH + gapLogo + accentH + gapAccent + lineH + gapSub + btnH + gapButtons + lineH + gapCopy + lineH
	}
	startY := centerY - totalH/2
	if startY < area.Y+8 {
		startY = area.Y + 8
	}

	y := startY
	if logoW > 0 {
		drawLogo(r, s, (w-logoW)/2, y, logoH)
		y += logoH + gapLogo
	}
	setColor(r, currentTheme.Accent)
	fillRoundRect(r, sdl.Rect{X: (w - accentW) / 2, Y: y, W: accentW, H: accentH}, 2)
	y += accentH + gapAccent

	sw := textWidth(s.font, sub)
	drawText(r, s.font, (w-sw)/2, y, sub, currentTheme.TextDim)
	y += lineH + gapSub

	startX := (w - totalW) / 2
	btnY := y
	s.welcomeRects = s.welcomeRects[:0]
	for i, lbl := range labels {
		bx := startX + int32(i)*(btnW+gap)
		rect := sdl.Rect{X: bx, Y: btnY, W: btnW, H: btnH}

		hovered := hit(rect, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		border := currentTheme.Border
		textCol := currentTheme.Text
		if hovered {
			bg = lighter(currentTheme.BgButton, 1.3)
			border = currentTheme.Accent
			textCol = currentTheme.TextBright
		}

		setColor(r, bg)
		fillRoundRect(r, rect, RADIUS)
		setColor(r, border)
		strokeRoundRect(r, rect, RADIUS)

		lw := textWidth(s.font, lbl)
		drawText(r, s.font, bx+(btnW-lw)/2, btnY+14, lbl, textCol)
		s.welcomeRects = append(s.welcomeRects, rect)
	}

	hw := textWidth(s.font, hint)
	drawText(r, s.font, (w-hw)/2, btnY+btnH+gapButtons, hint, currentTheme.TextMuted)

	cw := textWidth(s.font, copyLine)
	drawText(r, s.font, (w-cw)/2, btnY+btnH+gapButtons+lineH+gapCopy, copyLine, currentTheme.TextDim)
}

func drawPanel(r *sdl.Renderer, s *AppState) {
	if s.panel == PanelNone {
		return
	}
	rect := s.panelRect

	drawShadowRect(r, rect, RADIUS, 70)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, rect, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, rect, RADIUS)

	headerH := int32(28)
	setColor(r, darker(currentTheme.BgPanel, 0.8))
	fillRoundRect(r, sdl.Rect{X: rect.X, Y: rect.Y, W: rect.W, H: headerH + RADIUS}, RADIUS)
	setColor(r, currentTheme.BgPanel)
	_ = r.FillRect(&sdl.Rect{X: rect.X, Y: rect.Y + headerH, W: rect.W, H: 4})
	setColor(r, currentTheme.Border)
	_ = r.FillRect(&sdl.Rect{X: rect.X, Y: rect.Y + headerH, W: rect.W, H: 1})

	title := tr("Terminal", "Terminal")
	switch s.panel {
	case PanelFiles:
		title = tr("Fichiers", "Files")
		if s.fileTree != nil {
			title = tr("Fichiers — ", "Files — ") + filepath.Base(s.fileTree.root)
		}
	case PanelProblems:
		title = tr("Problèmes", "Problems")
	case PanelSettings:
		title = tr("Paramètres", "Settings")
	case PanelGit:
		title = tr("Version", "Version")
		if s.gitInfo.Repo && s.gitInfo.Branch != "" {
			title += " — " + s.gitInfo.Branch
		}
	}
	drawText(r, s.font, rect.X+16, rect.Y+7, title, currentTheme.TextBright)
	closeHint := tr("Échap pour fermer", "Esc to close")
	if closeHint != "" {
		cw := textWidth(s.font, closeHint)
		drawText(r, s.font, rect.X+rect.W-cw-16, rect.Y+7, closeHint, currentTheme.TextMuted)
	}

	pad := int32(14)
	bodyRect := sdl.Rect{X: rect.X, Y: rect.Y + headerH + 1, W: rect.W, H: rect.H - headerH - 1}
	switch s.panel {
	case PanelTerminal:
		drawTerminalPanel(r, s, bodyRect, pad)
	case PanelFiles:
		drawFilesPanel(r, s, bodyRect, pad)
	case PanelProblems:
		drawProblemsPanel(r, s, bodyRect, pad)
	case PanelSettings:
		drawSettingsPanel(r, s, bodyRect, pad)
	case PanelGit:
		drawGitPanel(r, s, bodyRect, pad)
	}
}

func drawTerminalPanel(r *sdl.Renderer, s *AppState, rect sdl.Rect, pad int32) {
	if s.terminal == nil {
		drawText(r, s.font, rect.X+pad, rect.Y+pad, tr("Terminal non démarré", "Terminal not started"), currentTheme.TextDim)
		return
	}
	cols := int((rect.W - 2*pad) / s.charW)
	rows := int((rect.H - 2*pad) / s.lineH)
	if cols < 10 {
		cols = 10
	}
	if rows < 1 {
		rows = 1
	}
	curRows, curCols := s.terminal.Size()
	if curRows != rows || curCols != cols {
		s.terminal.Resize(rows, cols)
	}
	histLen := s.terminal.HistoryLen()
	if s.terminalScroll > histLen {
		s.terminalScroll = histLen
	}
	if s.terminalScroll < 0 {
		s.terminalScroll = 0
	}
	lines, curRow, curCol, showCursor := s.terminal.SnapshotStyled(s.terminalScroll)
	oldClip := saveRenderClip(r)
	clip := sdl.Rect{X: rect.X + 2, Y: rect.Y + 2, W: rect.W - 4, H: rect.H - 4}
	_ = r.SetClipRect(&clip)
	for li, line := range lines {
		y := rect.Y + pad + int32(li)*s.lineH
		// Dernière cellule non vide
		last := len(line) - 1
		for last >= 0 {
			c := line[last]
			if c.Ch != ' ' && c.Ch != 0 || c.BgSet {
				break
			}
			last--
		}
		x := rect.X + pad
		runStart := -1
		var runText strings.Builder
		runCount := 0
		var runFg, runBg uint32
		var runFgSet, runBgSet, runBold bool
		flush := func() {
			if runStart < 0 {
				return
			}
			wpx := int32(runCount) * s.charW
			if runBgSet {
				setColor(r, rgbColor(runBg))
				_ = r.FillRect(&sdl.Rect{X: x + int32(runStart)*s.charW, Y: y, W: wpx, H: s.lineH})
			}
			fg := currentTheme.Text
			if runFgSet {
				fg = rgbColor(runFg)
			} else if runBold {
				fg = currentTheme.TextBright
			}
			drawText(r, s.font, x+int32(runStart)*s.charW, y, runText.String(), fg)
			runStart = -1
			runText.Reset()
			runCount = 0
		}
		for ci := 0; ci <= last; ci++ {
			c := line[ci]
			if c.Ch == 0 {
				c.Ch = ' '
			}
			if runStart >= 0 && (c.Fg != runFg || c.Bg != runBg || c.FgSet != runFgSet || c.BgSet != runBgSet || c.Bold != runBold) {
				flush()
			}
			if runStart < 0 {
				runStart = ci
				runFg, runBg, runFgSet, runBgSet, runBold = c.Fg, c.Bg, c.FgSet, c.BgSet, c.Bold
			}
			runText.WriteRune(c.Ch)
			runCount++
		}
		flush()
	}
	if showCursor && curRow >= 0 && curRow < len(lines) {
		cx := rect.X + pad + int32(curCol)*s.charW
		cy := rect.Y + pad + int32(curRow)*s.lineH
		setColor(r, sdl.Color{R: currentTheme.Accent.R, G: currentTheme.Accent.G, B: currentTheme.Accent.B, A: 150})
		_ = r.FillRect(&sdl.Rect{X: cx, Y: cy, W: s.charW, H: s.lineH})
	}
	restoreRenderClip(r, oldClip)

	if s.terminalScroll > 0 {
		txt := fmt.Sprintf(tr("↑ %d lignes d'historique", "↑ %d lines of history"), s.terminalScroll)
		tw := textWidth(s.font, txt)
		drawText(r, s.font, rect.X+rect.W-tw-16, rect.Y+6, txt, currentTheme.TextMuted)
	}
	if !s.terminal.IsAlive() {
		drawText(r, s.font, rect.X+pad, rect.Y+pad, tr("Processus terminé — rouvrez le terminal", "Process ended — reopen terminal"), currentTheme.TextDim)
	}
	if s.terminalFocused {
		txt := tr("Terminal actif — Échap pour fermer", "Terminal focused — Esc to close")
		pw := textWidth(s.font, txt) + 24
		pill := sdl.Rect{X: rect.X + 12, Y: rect.Y + rect.H - 28, W: pw, H: 22}
		setColor(r, currentTheme.Accent)
		fillRoundRect(r, pill, 11)
		drawText(r, s.font, pill.X+12, pill.Y+3, txt, contrastText(currentTheme.Accent))
	}
}

func drawFilesPanel(r *sdl.Renderer, s *AppState, rect sdl.Rect, pad int32) {
	if s.fileTree == nil {
		drawText(r, s.font, rect.X+pad, rect.Y+pad, tr("Aucun dossier ouvert", "No folder open"), currentTheme.TextDim)
		drawText(r, s.font, rect.X+pad, rect.Y+pad+s.lineH+6,
			tr("Ctrl+Shift+O pour ouvrir un dossier", "Ctrl+Shift+O to open a folder"), currentTheme.TextMuted)
		return
	}
	lineH := s.lineH + 4
	y := rect.Y + pad
	maxLines := int((rect.H - 2*pad) / lineH)
	if maxLines < 1 {
		maxLines = 1
	}
	entries := s.fileTree.entries
	maxScroll := len(entries) - maxLines
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.fileMaxScroll = maxScroll
	if s.fileScroll > maxScroll {
		s.fileScroll = maxScroll
	}
	if s.fileScroll < 0 {
		s.fileScroll = 0
	}
	start := s.fileScroll
	end := start + maxLines
	if end > len(entries) {
		end = len(entries)
	}
	s.fileRects = s.fileRects[:0]
	s.fileEntries = s.fileEntries[:0]
	for i := start; i < end; i++ {
		e := entries[i]
		indent := int32(e.depth) * 14
		rowRect := sdl.Rect{X: rect.X + 6, Y: y - 1, W: rect.W - 12, H: lineH}
		if hit(rowRect, s.mouseX, s.mouseY) {
			setColor(r, lighter(currentTheme.BgPanel, 1.35))
			fillRoundRect(r, rowRect, 4)
		}
		prefix := "  "
		iconColor := currentTheme.TextDim
		nameColor := currentTheme.Text
		if e.isDir {
			if e.expanded {
				prefix = "v "
			} else {
				prefix = "> "
			}
			iconColor = currentTheme.Accent
			nameColor = currentTheme.TextBright
		}
		drawText(r, s.font, rect.X+pad+indent, y, prefix, iconColor)
		drawText(r, s.font, rect.X+pad+indent+14, y, e.name, nameColor)
		s.fileRects = append(s.fileRects, rowRect)
		s.fileEntries = append(s.fileEntries, e)
		y += lineH
	}
	if len(entries) == 0 {
		drawText(r, s.font, rect.X+pad, y, tr("Dossier vide", "Empty folder"), currentTheme.TextMuted)
	}
	if maxScroll > 0 {
		info := fmt.Sprintf("%d–%d / %d", start+1, end, len(entries))
		iw := textWidth(s.font, info)
		drawText(r, s.font, rect.X+rect.W-iw-14, rect.Y+4, info, currentTheme.TextMuted)
	}
}

func problemLabel(p Problem) string {
	if p.isLSP {
		return fmt.Sprintf("[LSP:%s] %s", p.lspLang, p.message)
	}
	label := ""
	if p.tab != nil {
		if p.tab.editor.path != "" {
			label = filepath.Base(p.tab.editor.path)
		} else {
			label = p.tab.label
		}
	}
	return fmt.Sprintf("%s:%d:%d  %s", label, p.line+1, p.col+1, p.message)
}

func drawProblemsPanel(r *sdl.Renderer, s *AppState, rect sdl.Rect, pad int32) {
	lineH := s.lineH + 4
	y := rect.Y + pad
	if len(s.problems) == 0 {
		drawText(r, s.font, rect.X+pad, y, tr("Aucun problème détecté.", "No problems detected."), currentTheme.TextDim)
		s.problemRects = s.problemRects[:0]
		s.problemItems = s.problemItems[:0]
		return
	}
	maxLines := int((rect.H - 2*pad) / lineH)
	if maxLines < 1 {
		maxLines = 1
	}
	maxScroll := len(s.problems) - maxLines
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.problemsMaxScroll = maxScroll
	if s.problemsScroll > maxScroll {
		s.problemsScroll = maxScroll
	}
	if s.problemsScroll < 0 {
		s.problemsScroll = 0
	}
	start := s.problemsScroll
	end := start + maxLines
	if end > len(s.problems) {
		end = len(s.problems)
	}
	s.problemRects = s.problemRects[:0]
	s.problemItems = s.problemItems[:0]
	for i := start; i < end; i++ {
		p := s.problems[i]
		rowRect := sdl.Rect{X: rect.X + 6, Y: y - 1, W: rect.W - 12, H: lineH}
		if hit(rowRect, s.mouseX, s.mouseY) {
			setColor(r, lighter(currentTheme.BgPanel, 1.3))
			fillRoundRect(r, rowRect, 4)
		}
		col := currentTheme.Text
		icon := "I"
		iconCol := currentTheme.Info
		switch p.severity {
		case 1:
			col, icon, iconCol = currentTheme.Error, "E", currentTheme.Error
		case 2:
			col, icon, iconCol = currentTheme.Warning, "W", currentTheme.Warning
		case 4:
			col, icon, iconCol = currentTheme.Hint, "H", currentTheme.Hint
		default:
			col, icon, iconCol = currentTheme.Text, "I", currentTheme.Info
		}
		if p.isLSP {
			col = currentTheme.TextDim
		}
		setColor(r, iconCol)
		fillCircle(r, rect.X+pad+8, y+int32(lineH/2)-1, 8)
		drawText(r, s.font, rect.X+pad+5, y, icon, contrastText(iconCol))
		txt := problemLabel(p)
		old := saveRenderClip(r)
		clip := sdl.Rect{X: rect.X + pad + 22, Y: rect.Y, W: rect.W - pad - 30, H: rect.H}
		_ = r.SetClipRect(&clip)
		drawText(r, s.font, rect.X+pad+22, y, txt, col)
		restoreRenderClip(r, old)
		s.problemRects = append(s.problemRects, rowRect)
		s.problemItems = append(s.problemItems, p)
		y += lineH
	}
	if maxScroll > 0 {
		info := fmt.Sprintf("%d–%d / %d", start+1, end, len(s.problems))
		iw := textWidth(s.font, info)
		drawText(r, s.font, rect.X+rect.W-iw-14, rect.Y+4, info, currentTheme.TextMuted)
	}
}

type settingButton struct {
	label  string
	action string
	active bool
}

func drawSettingsPanel(r *sdl.Renderer, s *AppState, rect sdl.Rect, pad int32) {
	lineH := s.lineH + 8
	if s.settingsScroll > s.settingsMaxScroll {
		s.settingsScroll = s.settingsMaxScroll
	}
	if s.settingsScroll < 0 {
		s.settingsScroll = 0
	}
	yBase := rect.Y + pad
	y := yBase - int32(s.settingsScroll)

	s.settingsRects = s.settingsRects[:0]
	s.settingsActions = s.settingsActions[:0]
	s.themeRects = s.themeRects[:0]

	oldClip := saveRenderClip(r)
	clip := sdl.Rect{X: rect.X + 1, Y: rect.Y, W: rect.W - 2, H: rect.H}
	_ = r.SetClipRect(&clip)

	labelX := rect.X + pad
	valueX := labelX + 250
	btnStart := labelX + 330

	row := func(label, value string, btns ...settingButton) {
		drawText(r, s.font, labelX, y, label, currentTheme.Text)
		if value != "" {
			drawText(r, s.font, valueX, y, value, currentTheme.TextBright)
		}
		bx := btnStart
		for _, b := range btns {
			bw := textWidth(s.font, b.label) + 20
			if bw < 32 {
				bw = 32
			}
			br := sdl.Rect{X: bx, Y: y - 2, W: bw, H: lineH - 4}
			hovered := hit(br, s.mouseX, s.mouseY)
			bg := currentTheme.BgButton
			textCol := currentTheme.TextBright
			if b.active {
				bg = currentTheme.Accent
				textCol = contrastText(bg)
			} else if hovered {
				bg = lighter(currentTheme.BgButton, 1.3)
			}
			setColor(r, bg)
			fillRoundRect(r, br, RADIUS_SM)
			setColor(r, currentTheme.Border)
			strokeRoundRect(r, br, RADIUS_SM)
			lw := textWidth(s.font, b.label)
			drawText(r, s.font, br.X+(br.W-lw)/2, y, b.label, textCol)
			s.settingsRects = append(s.settingsRects, br)
			s.settingsActions = append(s.settingsActions, b.action)
			bx += bw + 6
		}
		y += lineH
	}

	row(tr("Taille de police", "Font size"), strconv.Itoa(s.fontSize),
		settingButton{label: "-", action: "font_dec"},
		settingButton{label: "+", action: "font_inc"},
	)
	row(tr("Largeur de tabulation", "Tab width"), strconv.Itoa(s.tabWidth),
		settingButton{label: "-", action: "tab_dec"},
		settingButton{label: "+", action: "tab_inc"},
	)
	asLabel := "OFF"
	if s.autosave {
		asLabel = "ON"
	}
	row(tr("Sauvegarde automatique", "Autosave"), "",
		settingButton{label: asLabel, action: "autosave", active: s.autosave},
	)
	drawText(r, s.font, labelX, y, tr("Langue de l'interface", "Interface language"), currentTheme.Text)
	y += lineH - 2
	langX := labelX
	langMaxX := rect.X + rect.W - pad
	for _, opt := range supportedUILanguages {
		bw := textWidth(s.font, opt.Name) + 24
		if bw < 56 {
			bw = 56
		}
		if langX > labelX && langX+bw > langMaxX {
			langX = labelX
			y += lineH
		}
		br := sdl.Rect{X: langX, Y: y - 2, W: bw, H: lineH - 4}
		hovered := hit(br, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		textCol := currentTheme.TextBright
		if uiLanguage == opt.Code {
			bg = currentTheme.Accent
			textCol = contrastText(bg)
		} else if hovered {
			bg = lighter(currentTheme.BgButton, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, br, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, br, RADIUS_SM)
		lw := textWidth(s.font, opt.Name)
		drawText(r, s.font, br.X+(br.W-lw)/2, y, opt.Name, textCol)
		s.settingsRects = append(s.settingsRects, br)
		s.settingsActions = append(s.settingsActions, "ui_"+opt.Code)
		langX += bw + 6
	}
	y += lineH
	fsLabel := "OFF"
	if s.formatOnSave {
		fsLabel = "ON"
	}
	row(tr("Formater à l'enregistrement", "Format on save"), "",
		settingButton{label: fsLabel, action: "format_on_save", active: s.formatOnSave},
		settingButton{label: tr("Formater", "Format"), action: "format_now"},
	)

	// Informations sur le formateur de code du document courant.
	infoLabel := tr("Formateur de code : ", "Code formatter: ")
	infoText := tr("aucun document ouvert", "no document open")
	if len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
		ed := s.tabs[s.currentTab].editor
		lang := ed.Language()
		path := formatterPlaceholderPath(ed, lang)
		name, _, _, ok, hint := resolveFormatter(lang, path)
		if ok {
			infoText = name + " ✓"
		} else if hint != "" {
			infoText = fmt.Sprintf(tr("%s manquant (%s) — %s", "%s missing (%s) — %s"), name, langName(lang), hint)
		} else {
			infoText = langName(lang) + " — " + tr("pas de formateur", "no formatter")
		}
	}
	drawText(r, s.font, labelX, y, infoLabel+infoText, currentTheme.TextMuted)
	y += lineH - 4

	// Serveurs LSP : état et installation.
	y += 6
	drawText(r, s.font, labelX, y, tr("Serveurs LSP", "LSP servers"), currentTheme.TextDim)
	y += lineH - 4
	statuses := lspManager.StatusSnapshot()
	for _, st := range statuses {
		state := tr("absent", "missing")
		var btns []settingButton
		switch {
		case st.Busy || (s.lspInstalling != "" && s.lspInstalling == st.Language):
			state = tr("en cours", "in progress")
		case st.Running:
			state = tr("actif", "running")
		case st.Installed:
			state = tr("installé", "installed")
		}
		if !st.Installed && !st.Busy && s.lspInstallCh == nil {
			btns = append(btns, settingButton{label: tr("Installer", "Install"), action: "lsp_install_" + st.Language})
		}
		row(langName(st.Language), state, btns...)
	}
	if s.lspInstalling != "" {
		txt := tr("Installation en cours : ", "Installing: ") + s.lspInstalling
		drawText(r, s.font, labelX, y, txt, currentTheme.TextMuted)
		y += lineH - 4
	}
	row(tr("Extension VS Code (.vsix)", "VS Code extension (.vsix)"), "",
		settingButton{label: tr("Importer…", "Import…"), action: "lsp_import_vsix"},
	)
	drawText(r, s.font, labelX, y, tr("Config LSP : ", "LSP config: ")+lspConfigPath(), currentTheme.TextMuted)
	y += lineH - 4

	y += 4
	drawText(r, s.font, labelX, y, tr("Thème", "Theme"), currentTheme.TextDim)
	y += lineH - 4
	themeBtnW := int32(190)
	for i, th := range Themes {
		btnR := sdl.Rect{X: labelX, Y: y - 2, W: themeBtnW, H: lineH - 4}
		hovered := hit(btnR, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		if i == s.themeIndex {
			bg = currentTheme.Accent
		} else if hovered {
			bg = lighter(currentTheme.BgButton, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, btnR, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, btnR, RADIUS_SM)

		preview := sdl.Rect{X: btnR.X + 6, Y: btnR.Y + 4, W: 22, H: btnR.H - 8}
		setColor(r, th.BgEditor)
		fillRoundRect(r, preview, 3)
		setColor(r, th.Accent)
		fillCircle(r, btnR.X+40, btnR.Y+btnR.H/2, 4)

		textCol := currentTheme.TextBright
		if i == s.themeIndex {
			textCol = contrastText(bg)
		}
		drawText(r, s.font, btnR.X+54, y, th.Name, textCol)
		s.themeRects = append(s.themeRects, btnR)
		y += lineH
	}

	y += 6
	drawText(r, s.font, labelX, y, tr("Config : ", "Config: ")+configPath(), currentTheme.TextMuted)
	y += lineH - 4

	drawText(r, s.font, labelX, y, exodiaVersionLine(), currentTheme.TextDim)
	y += lineH

	restoreRenderClip(r, oldClip)

	contentBottom := y + int32(s.settingsScroll) + s.lineH
	viewBottom := rect.Y + rect.H - 4
	maxScroll := int(contentBottom - viewBottom)
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.settingsMaxScroll = maxScroll
}

func drawBottomTabs(r *sdl.Renderer, s *AppState, w, h int32) {
	y := h - STATUSBAR_H - BOTTOMTABS_H
	setColor(r, currentTheme.BgTabInactive)
	_ = r.FillRect(&sdl.Rect{X: 0, Y: y, W: w, H: BOTTOMTABS_H})
	setColor(r, darker(currentTheme.BgTabInactive, 0.7))
	_ = r.FillRect(&sdl.Rect{X: 0, Y: y, W: w, H: 1})

	labels := []string{
		tr("Terminal", "Terminal"),
		tr("Fichiers", "Files"),
		tr("Problèmes", "Problems"),
		tr("Version", "Version"),
		tr("Paramètres", "Settings"),
	}
	kinds := []PanelKind{PanelTerminal, PanelFiles, PanelProblems, PanelGit, PanelSettings}

	s.panelTabRects = s.panelTabRects[:0]
	x := int32(12)
	for i, lbl := range labels {
		lw := textWidth(s.font, lbl)
		tw := lw + 32
		rect := sdl.Rect{X: x, Y: y + 8, W: tw, H: BOTTOMTABS_H - 16}
		s.panelTabRects = append(s.panelTabRects, rect)

		hovered := hit(rect, s.mouseX, s.mouseY)
		if kinds[i] == s.panel {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, rect, RADIUS_SM)
			drawText(r, s.font, x+16, y+13, lbl, contrastText(currentTheme.Accent))
		} else if hovered {
			setColor(r, lighter(currentTheme.BgTabInactive, 1.3))
			fillRoundRect(r, rect, RADIUS_SM)
			drawText(r, s.font, x+16, y+13, lbl, currentTheme.TextBright)
		} else {
			drawText(r, s.font, x+16, y+13, lbl, currentTheme.TextDim)
		}
		x += tw + 6
	}
}

func drawStatusBar(r *sdl.Renderer, s *AppState, w, h int32) {
	y := h - STATUSBAR_H
	setColor(r, currentTheme.BgStatusBar)
	_ = r.FillRect(&sdl.Rect{X: 0, Y: y, W: w, H: STATUSBAR_H})
	setColor(r, darker(currentTheme.BgStatusBar, 0.7))
	_ = r.FillRect(&sdl.Rect{X: 0, Y: y, W: w, H: 1})

	if s.home || len(s.tabs) == 0 || s.currentTab >= len(s.tabs) {
		lw, lh := s.logoDrawSize(18)
		if lw > 0 {
			drawLogo(r, s, 12, y+(STATUSBAR_H-lh)/2, lh)
			drawText(r, s.font, 12+lw+6, y+5, "— "+tr("prêt", "ready"), currentTheme.TextDim)
		} else {
			drawText(r, s.font, 12, y+5, tr("prêt", "ready"), currentTheme.TextDim)
		}
		s.statusLangRect = sdl.Rect{}
		return
	}
	ed := s.tabs[s.currentTab].editor
	langLabel := ed.LanguageName()

	left := fmt.Sprintf("Ln %d, Col %d", ed.CursorLine()+1, ed.CursorCol()+1)
	drawText(r, s.font, 12, y+5, left, currentTheme.Text)
	if time.Since(s.savedAt) < 2*time.Second {
		drawText(r, s.font, 12+textWidth(s.font, left)+20, y+5, tr("Enregistré ✓", "Saved ✓"), currentTheme.String)
	}

	diags := ed.CurrentDiagnostics()
	errN, warnN := 0, 0
	for _, d := range diags {
		if d.Severity == 1 {
			errN++
		} else if d.Severity == 2 {
			warnN++
		}
	}
	cx := w/2 - 70
	if errN > 0 {
		setColor(r, currentTheme.Error)
		fillCircle(r, cx, y+14, 7)
		drawText(r, s.font, cx-3, y+5, "E", contrastText(currentTheme.Error))
		drawText(r, s.font, cx+12, y+5, strconv.Itoa(errN), currentTheme.Error)
		cx += 44
	}
	if warnN > 0 {
		setColor(r, currentTheme.Warning)
		fillCircle(r, cx, y+14, 7)
		drawText(r, s.font, cx-4, y+5, "W", contrastText(currentTheme.Warning))
		drawText(r, s.font, cx+12, y+5, strconv.Itoa(warnN), currentTheme.Warning)
		cx += 44
	}

	asStr := "OFF"
	if s.autosave {
		asStr = "ON"
	}
	right := fmt.Sprintf("UTF-8  |  %s:%s", tr("Auto", "AS"), asStr)
	rw := textWidth(s.font, right)
	rx := w - rw - 12
	drawText(r, s.font, rx, y+5, right, currentTheme.TextDim)

	langText := langLabel + " ▾"
	lw := textWidth(s.font, langText)
	langRect := sdl.Rect{X: rx - lw - 34, Y: y + 3, W: lw + 22, H: STATUSBAR_H - 6}
	s.statusLangRect = langRect
	hovered := hit(langRect, s.mouseX, s.mouseY) || s.langPicker
	bg := currentTheme.BgButton
	if hovered {
		bg = currentTheme.Accent
	}
	setColor(r, bg)
	fillRoundRect(r, langRect, RADIUS_SM)
	textCol := currentTheme.TextBright
	if hovered {
		textCol = contrastText(bg)
	}
	drawText(r, s.font, langRect.X+11, y+5, langText, textCol)
}

func drawContextMenu(r *sdl.Renderer, s *AppState) {
	if !s.ctxVisible {
		return
	}
	lineH := s.lineH + 8
	menuW := int32(260)
	// Élargit le menu pour que libellés et raccourcis ne se chevauchent pas.
	for _, it := range s.ctxItems {
		menuW = max(menuW, textWidth(s.font, it.label)+textWidth(s.font, it.shortcut)+56)
	}
	menuW = min(menuW, s.winW-12)
	mh := int32(12)
	for _, it := range s.ctxItems {
		if it.separator {
			mh += 8
		} else {
			mh += lineH
		}
	}
	if s.ctxY+mh > s.winH-6 {
		s.ctxY = s.winH - mh - 6
	}
	if s.ctxX+menuW > s.winW-6 {
		s.ctxX = s.winW - menuW - 6
	}
	if s.ctxX < 2 {
		s.ctxX = 2
	}
	if s.ctxY < 2 {
		s.ctxY = 2
	}
	menuRect := sdl.Rect{X: s.ctxX, Y: s.ctxY, W: menuW, H: mh}

	drawShadowRect(r, menuRect, RADIUS, 120)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, menuRect, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, menuRect, RADIUS)

	s.ctxItemRects = s.ctxItemRects[:0]
	y := s.ctxY + 6
	for _, it := range s.ctxItems {
		if it.separator {
			setColor(r, currentTheme.Border)
			_ = r.FillRect(&sdl.Rect{X: s.ctxX + 10, Y: y + 3, W: menuW - 20, H: 1})
			y += 8
			continue
		}
		rowRect := sdl.Rect{X: s.ctxX + 4, Y: y, W: menuW - 8, H: lineH}
		s.ctxItemRects = append(s.ctxItemRects, rowRect)

		if hit(rowRect, s.mouseX, s.mouseY) {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, rowRect, 4)
			drawText(r, s.font, s.ctxX+16, y+4, it.label, contrastText(currentTheme.Accent))
		} else {
			drawText(r, s.font, s.ctxX+16, y+4, it.label, currentTheme.Text)
		}
		if it.shortcut != "" {
			sw := textWidth(s.font, it.shortcut)
			sc := currentTheme.TextDim
			if hit(rowRect, s.mouseX, s.mouseY) {
				sc = contrastText(currentTheme.Accent)
			}
			drawText(r, s.font, s.ctxX+menuW-sw-14, y+4, it.shortcut, sc)
		}
		y += lineH
	}
}

func drawLangPicker(r *sdl.Renderer, s *AppState) {
	mw := int32(520)
	mh := int32(440)
	if mw > s.winW-40 {
		mw = s.winW - 40
	}
	if mh > s.winH-40 {
		mh = s.winH - 40
	}
	if mw < 260 {
		mw = 260
	}
	if mh < 200 {
		mh = 200
	}
	mx := (s.winW - mw) / 2
	my := (s.winH - mh) / 2
	modal := sdl.Rect{X: mx, Y: my, W: mw, H: mh}
	s.langModalRect = modal

	setColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 130})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: s.winW, H: s.winH})
	drawShadowRect(r, modal, RADIUS, 150)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, modal, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, modal, RADIUS)

	drawText(r, s.font, mx+20, my+14, tr("Changer le langage de programmation", "Change programming language"), currentTheme.TextBright)
	escW := textWidth(s.font, "Échap / Esc")
	drawText(r, s.font, mx+mw-escW-18, my+14, "Échap / Esc", currentTheme.TextMuted)

	filterRect := sdl.Rect{X: mx + 16, Y: my + 44, W: mw - 32, H: s.lineH + 10}
	setColor(r, darker(currentTheme.BgPanel, 0.75))
	fillRoundRect(r, filterRect, RADIUS_SM)
	setColor(r, currentTheme.Accent)
	strokeRoundRect(r, filterRect, RADIUS_SM)
	filterText := s.langFilter + "_"
	if s.langFilter == "" {
		filterText = tr("Tapez pour filtrer…", "Type to filter…")
		drawText(r, s.font, mx+28, my+49, filterText, currentTheme.TextMuted)
	} else {
		drawText(r, s.font, mx+28, my+49, filterText, currentTheme.TextBright)
	}

	items := s.filteredLanguages()
	if len(items) == 0 {
		drawText(r, s.font, mx+24, my+84, tr("Aucune langue trouvée", "No language found"), currentTheme.TextDim)
		s.langRects = s.langRects[:0]
		s.langShown = s.langShown[:0]
		return
	}
	if s.langSel < 0 {
		s.langSel = 0
	}
	if s.langSel >= len(items) {
		s.langSel = len(items) - 1
	}
	listTop := my + 82
	listBottom := my + mh - 14
	itemH := s.lineH + 8
	maxItems := int((listBottom - listTop) / itemH)
	if maxItems < 1 {
		maxItems = 1
	}
	if s.langSel < s.langScroll {
		s.langScroll = s.langSel
	}
	if s.langSel >= s.langScroll+maxItems {
		s.langScroll = s.langSel - maxItems + 1
	}
	if s.langScroll < 0 {
		s.langScroll = 0
	}
	if s.langScroll > len(items)-maxItems {
		s.langScroll = len(items) - maxItems
		if s.langScroll < 0 {
			s.langScroll = 0
		}
	}

	curLang := ""
	if len(s.tabs) > 0 && s.currentTab < len(s.tabs) {
		curLang = s.tabs[s.currentTab].editor.lang
	}

	s.langRects = s.langRects[:0]
	s.langShown = s.langShown[:0]
	oldClip := saveRenderClip(r)
	clip := sdl.Rect{X: mx + 8, Y: listTop - 2, W: mw - 16, H: listBottom - listTop + 4}
	_ = r.SetClipRect(&clip)
	for i := s.langScroll; i < len(items) && i < s.langScroll+maxItems; i++ {
		id := items[i]
		rowRect := sdl.Rect{X: mx + 12, Y: listTop + int32(i-s.langScroll)*itemH, W: mw - 24, H: itemH - 2}
		hovered := hit(rowRect, s.mouseX, s.mouseY)
		selected := i == s.langSel
		label := langName(id)
		if id == "" {
			label = tr("Auto (détection par extension)", "Auto (detect by extension)")
		}
		if selected {
			setColor(r, currentTheme.Accent)
			fillRoundRect(r, rowRect, RADIUS_SM)
			drawText(r, s.font, rowRect.X+12, rowRect.Y+4, label, contrastText(currentTheme.Accent))
		} else if hovered {
			setColor(r, lighter(currentTheme.BgPanel, 1.25))
			fillRoundRect(r, rowRect, RADIUS_SM)
			drawText(r, s.font, rowRect.X+12, rowRect.Y+4, label, currentTheme.TextBright)
		} else {
			drawText(r, s.font, rowRect.X+12, rowRect.Y+4, label, currentTheme.Text)
		}
		if id == curLang {
			mark := "✓"
			mw2 := textWidth(s.font, mark)
			mc := currentTheme.Accent
			if selected {
				mc = contrastText(currentTheme.Accent)
			}
			drawText(r, s.font, rowRect.X+rowRect.W-mw2-12, rowRect.Y+4, mark, mc)
		}
		if id != "" {
			idW := textWidth(s.font, id)
			idCol := currentTheme.TextMuted
			if selected {
				idCol = contrastText(currentTheme.Accent)
			}
			drawText(r, s.font, rowRect.X+rowRect.W-idW-36, rowRect.Y+4, id, idCol)
		}
		s.langRects = append(s.langRects, rowRect)
		s.langShown = append(s.langShown, id)
	}
	restoreRenderClip(r, oldClip)
}

type confirmLayout struct {
	modal    sdl.Rect
	msgLines []string
	btnRects []sdl.Rect
	btnH     int32
	titleY   int32
	msgY     int32
	padX     int32
	lineH    int32
	titleX   int32
	logoW    int32
	logoH    int32
}

// layoutConfirmDialog calcule un agencement borné à la fenêtre : le message
// est renvoyé à la ligne et les boutons passent sur plusieurs rangées si
// nécessaire, sans jamais déborder du modal.
func layoutConfirmDialog(s *AppState, d *ConfirmDialog, winW, winH int32) confirmLayout {
	lineH := s.lineH
	if lineH < 1 {
		lineH = 18
	}
	if winW < 1 {
		winW = 1
	}
	if winH < 1 {
		winH = 1
	}
	const (
		pad      = int32(18)
		gap      = int32(8)
		margin   = int32(16)
		top      = int32(14)
		titleGap = int32(10)
		btnGap   = int32(16)
		bottom   = int32(16)
	)
	maxW := winW - 2*margin
	if maxW < 120 {
		maxW = winW
	}
	if maxW < 1 {
		maxW = 1
	}
	maxH := winH - 2*margin
	if maxH < 80 {
		maxH = winH
	}
	if maxH < 1 {
		maxH = 1
	}
	n := len(d.buttons)
	widths := make([]int32, n)
	for i, b := range d.buttons {
		w := textWidth(s.font, b.label) + 28
		if w < 72 {
			w = 72
		}
		widths[i] = w
	}
	// Logo optionnel dans l'en-tête (dialogue de sortie).
	logoW, logoH := int32(0), int32(0)
	logoGap := int32(0)
	if d.showLogo {
		logoW, logoH = s.logoDrawSize(lineH + 2)
		if logoW > 0 {
			logoGap = 8
		}
	}
	// Largeur souhaitée : 480 par défaut, élargie pour tenir les boutons sur
	// une rangée ou le titre, sans dépasser 760 ni la fenêtre.
	desired := int32(480)
	if tw := textWidth(s.font, d.title) + 2*pad + 4 + logoW + logoGap; tw > desired {
		desired = tw
	}
	if n > 0 {
		rowW := 2 * pad
		for i, w := range widths {
			rowW += w
			if i > 0 {
				rowW += gap
			}
		}
		if rowW > desired {
			desired = rowW
		}
	}
	if desired > 760 {
		desired = 760
	}
	if desired > maxW {
		desired = maxW
	}
	if desired < 200 && maxW >= 200 {
		desired = 200
	}
	if desired < 1 {
		desired = 1
	}
	mw := desired
	innerW := mw - 2*pad
	if innerW < 1 {
		innerW = mw
	}
	for i := range widths {
		if widths[i] > innerW {
			widths[i] = innerW
		}
		if widths[i] < 1 {
			widths[i] = 1
		}
	}
	// Répartit les boutons en rangées qui tiennent dans innerW.
	type btnRow struct {
		start, end int
		w          int32
	}
	var rows []btnRow
	for i := 0; i < n; {
		rowW := widths[i]
		j := i + 1
		for j < n && rowW+gap+widths[j] <= innerW {
			rowW += gap + widths[j]
			j++
		}
		rows = append(rows, btnRow{start: i, end: j, w: rowW})
		i = j
	}
	btnH := lineH + 12
	rowsH := int32(0)
	if len(rows) > 0 {
		rowsH = int32(len(rows))*btnH + int32(len(rows)-1)*gap
	}
	msgLines := wrapText(s.font, d.message, innerW)
	msgH := int32(len(msgLines)) * lineH
	mh := top + lineH + titleGap + msgH + btnGap + rowsH + bottom
	if mh < 140 {
		mh = 140
	}
	if mh > maxH {
		mh = maxH
	}
	if mh < 1 {
		mh = 1
	}
	// Si la hauteur est limitée, tronque le message pour préserver les boutons.
	fixedH := top + lineH + titleGap + btnGap + rowsH + bottom
	availMsgH := mh - fixedH
	if availMsgH < 0 {
		availMsgH = 0
	}
	maxLines := int(availMsgH / lineH)
	if len(msgLines) > maxLines {
		if maxLines <= 0 {
			msgLines = nil
		} else {
			msgLines = append([]string(nil), msgLines[:maxLines]...)
			msgLines[maxLines-1] = "…"
		}
	}
	mx := (winW - mw) / 2
	if mx < 0 {
		mx = 0
	}
	my := (winH - mh) / 2
	if my < 0 {
		my = 0
	}
	modal := sdl.Rect{X: mx, Y: my, W: mw, H: mh}
	titleY := my + top
	titleX := modal.X + pad + 2
	if logoW > 0 {
		titleX += logoW + logoGap
	}
	msgY := titleY + lineH + titleGap
	// Boutons ancrés en bas du modal.
	btnTop := my + mh - bottom - rowsH
	minBtnTop := titleY + lineH
	if btnTop < minBtnTop {
		btnTop = minBtnTop
	}
	btnRects := make([]sdl.Rect, 0, n)
	for ri, row := range rows {
		ry := btnTop + int32(ri)*(btnH+gap)
		if ry+btnH > modal.Y+modal.H {
			ry = modal.Y + modal.H - btnH
			if ry < modal.Y {
				ry = modal.Y
			}
		}
		x := modal.X + modal.W - pad - row.w
		if x < modal.X+pad {
			x = modal.X + pad
		}
		for k := row.start; k < row.end; k++ {
			br := sdl.Rect{X: x, Y: ry, W: widths[k], H: btnH}
			// Sécurité : borne chaque bouton dans le modal.
			if br.X+br.W > modal.X+modal.W-pad {
				br.W = modal.X + modal.W - pad - br.X
			}
			if br.W < 1 {
				br.W = 1
			}
			btnRects = append(btnRects, br)
			x += widths[k] + gap
		}
	}
	return confirmLayout{
		modal:    modal,
		msgLines: msgLines,
		btnRects: btnRects,
		btnH:     btnH,
		titleY:   titleY,
		msgY:     msgY,
		padX:     pad,
		lineH:    lineH,
		titleX:   titleX,
		logoW:    logoW,
		logoH:    logoH,
	}
}

func drawConfirm(r *sdl.Renderer, s *AppState) {
	d := s.confirm
	if d == nil {
		return
	}
	layout := layoutConfirmDialog(s, d, s.winW, s.winH)
	modal := layout.modal

	setColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 140})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: s.winW, H: s.winH})
	drawShadowRect(r, modal, RADIUS, 160)
	setColor(r, currentTheme.BgPanel)
	fillRoundRect(r, modal, RADIUS)
	setColor(r, currentTheme.Border)
	strokeRoundRect(r, modal, RADIUS)

	if layout.logoW > 0 {
		logoY := layout.titleY + (layout.lineH-layout.logoH)/2
		drawLogo(r, s, modal.X+layout.padX+2, logoY, layout.logoH)
	}
	titleMaxW := modal.X + modal.W - layout.padX - 4 - layout.titleX
	title := truncateToWidth(s.font, d.title, titleMaxW)
	drawText(r, s.font, layout.titleX, layout.titleY, title, currentTheme.TextBright)
	y := layout.msgY
	for _, ln := range layout.msgLines {
		drawText(r, s.font, modal.X+24, y, ln, currentTheme.Text)
		y += layout.lineH
	}

	// Boutons (éventuellement sur plusieurs rangées), bornés au modal.
	d.rects = append(d.rects[:0], layout.btnRects...)
	for i, b := range d.buttons {
		if i >= len(d.rects) {
			break
		}
		br := d.rects[i]
		hovered := hit(br, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		textCol := currentTheme.TextBright
		if i == 0 {
			bg = currentTheme.Accent
			textCol = contrastText(bg)
			if hovered {
				bg = lighter(bg, 1.12)
				textCol = contrastText(bg)
			}
		} else if hovered {
			bg = lighter(currentTheme.BgButton, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, br, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, br, RADIUS_SM)
		label := truncateToWidth(s.font, b.label, br.W-12)
		lw := textWidth(s.font, label)
		drawText(r, s.font, br.X+(br.W-lw)/2, br.Y+6, label, textCol)
	}
}

// ---------- Événements ----------

func (s *AppState) switchTab(idx int) {
	if idx < 0 || idx >= len(s.tabs) {
		return
	}
	s.home = false
	if idx == s.currentTab {
		return
	}
	s.pushTabHistory(s.currentTabTab())
	s.closeCompletion()
	s.currentTab = idx
	s.terminalFocused = false
}

func (s *AppState) nextTab(delta int) {
	if len(s.tabs) == 0 {
		return
	}
	idx := (s.currentTab + delta) % len(s.tabs)
	if idx < 0 {
		idx += len(s.tabs)
	}
	s.switchTab(idx)
}

func handleMouseDown(s *AppState, x, y int32, button uint8) {
	if s.picker != nil {
		s.pickerMouseDown(x, y, button)
		return
	}
	// Modal de langue
	if s.langPicker {
		if button == sdl.BUTTON_LEFT {
			for i, rect := range s.langRects {
				if hit(rect, x, y) && i < len(s.langShown) {
					s.applyLanguageChoice(s.langShown[i])
					return
				}
			}
			if !hit(s.langModalRect, x, y) {
				s.langPicker = false
			}
		}
		return
	}
	// Boîte de confirmation
	if s.confirm != nil {
		if button == sdl.BUTTON_LEFT {
			d := s.confirm
			for i, rect := range d.rects {
				if hit(rect, x, y) && i < len(d.buttons) {
					s.executeConfirmAction(d.buttons[i].action)
					return
				}
			}
		}
		return
	}
	// Popup d'autocomplétion
	if s.comp.visible {
		if s.completionMouseDown(x, y, button) {
			return
		}
	}
	// Champ de saisie (recherche, goto, chemin...)
	if s.inputMode != "" {
		return
	}

	if s.home && s.ctxVisible {
		s.ctxVisible = false
	}

	if s.ctxVisible {
		handled := false
		for i, rect := range s.ctxItemRects {
			if hit(rect, x, y) {
				idx := 0
				for _, it := range s.ctxItems {
					if it.separator {
						continue
					}
					if idx == i {
						executeCtxAction(s, it.action)
						handled = true
						break
					}
					idx++
				}
				break
			}
		}
		s.ctxVisible = false
		if handled {
			return
		}
	}

	if button == sdl.BUTTON_RIGHT {
		if !s.home && len(s.tabs) > 0 && hit(s.editorRect, x, y) {
			showContextMenu(s, x, y)
		}
		return
	}
	if button != sdl.BUTTON_LEFT {
		return
	}

	// Onglets
	for i, rect := range s.tabCloseRects {
		if hit(rect, x, y) {
			s.requestCloseTab(i)
			return
		}
	}
	for i, rect := range s.tabRects {
		if hit(rect, x, y) {
			s.switchTab(i)
			return
		}
	}
	if hit(s.plusTabRect, x, y) {
		s.newTab()
		return
	}

	// Onglets du panneau inférieur
	kinds := []PanelKind{PanelTerminal, PanelFiles, PanelProblems, PanelGit, PanelSettings}
	for i, rect := range s.panelTabRects {
		if hit(rect, x, y) && i < len(kinds) {
			if s.panel == kinds[i] {
				s.panel = PanelNone
				s.terminalFocused = false
			} else {
				s.panel = kinds[i]
				if s.panel == PanelTerminal {
					s.ensureTerminal()
					s.terminalFocused = true
				} else {
					s.terminalFocused = false
				}
				if s.panel == PanelFiles && s.fileTree == nil {
					if wd, err := os.Getwd(); err == nil {
						s.fileTree = NewFileTree(wd)
					}
				}
				if s.panel == PanelProblems {
					s.updateProblems()
				}
				if s.panel == PanelGit {
					s.gitScroll = 0
					s.requestGitRefresh(true)
				}
				if s.panel == PanelSettings {
					s.settingsScroll = 0
				}
			}
			return
		}
	}

	// Barre de statut : langue
	if !s.home && len(s.tabs) > 0 && hit(s.statusLangRect, x, y) {
		s.openLanguagePicker()
		return
	}

	// Panneau inférieur
	if s.panel != PanelNone && hit(s.panelRect, x, y) {
		switch s.panel {
		case PanelFiles:
			if s.fileTree != nil {
				for i, rect := range s.fileRects {
					if hit(rect, x, y) && i < len(s.fileEntries) {
						e := s.fileEntries[i]
						if e.isDir {
							s.fileTree.ToggleDir(e.path)
						} else {
							s.openFileInTab(e.path)
						}
						return
					}
				}
			}
		case PanelProblems:
			for i, rect := range s.problemRects {
				if hit(rect, x, y) && i < len(s.problemItems) {
					p := s.problemItems[i]
					if !p.isLSP && p.tab != nil {
						for ti, tab := range s.tabs {
							if tab == p.tab {
								s.switchTab(ti)
								p.tab.editor.GotoPosition(p.line+1, p.col+1)
								p.tab.editor.EnsureCursorVisible(s.visibleLines)
								break
							}
						}
					}
					return
				}
			}
		case PanelGit:
			s.handleGitPanelClick(x, y)
		case PanelSettings:
			for i, rect := range s.settingsRects {
				if hit(rect, x, y) && i < len(s.settingsActions) {
					action := s.settingsActions[i]
					switch action {
					case "font_dec":
						s.changeFontSize(-1)
					case "font_inc":
						s.changeFontSize(+1)
					case "tab_dec":
						if s.tabWidth > 1 {
							s.tabWidth--
							s.persistSettings()
						}
					case "tab_inc":
						if s.tabWidth < 16 {
							s.tabWidth++
							s.persistSettings()
						}
					case "autosave":
						s.autosave = !s.autosave
						s.persistSettings()
					case "format_on_save":
						s.formatOnSave = !s.formatOnSave
						s.persistSettings()
					case "format_now":
						s.formatCurrentDocument()
					case "lsp_import_vsix":
						s.inputMode = "vsix"
						s.inputBuffer = ""
					default:
						switch {
						case strings.HasPrefix(action, "ui_"):
							s.setUILanguage(strings.TrimPrefix(action, "ui_"))
							s.reloadFont()
						case strings.HasPrefix(action, "lsp_install_"):
							s.startLSPInstall(strings.TrimPrefix(action, "lsp_install_"))
						}
					}
					return
				}
			}
			for i, rect := range s.themeRects {
				if hit(rect, x, y) {
					s.themeIndex = i
					applyTheme(i)
					s.persistSettings()
					return
				}
			}
		case PanelTerminal:
			s.terminalFocused = true
			return
		}
		return
	}

	// Écran d'accueil
	if s.home || len(s.tabs) == 0 {
		for i, rect := range s.welcomeRects {
			if hit(rect, x, y) {
				switch i {
				case 0:
					s.newTab()
				case 1:
					s.openFileDialog()
				case 2:
					s.openFolderDialog()
				}
				return
			}
		}
		return
	}

	// Éditeur
	if len(s.tabs) > 0 && hit(s.editorRect, x, y) {
		ed := s.tabs[s.currentTab].editor
		gutter := s.editorGutter(ed)
		ed.SetCursorFromScreen(x, y, s.editorRect.X, s.editorRect.Y, EDITOR_PAD, s.lineH, s.charW, gutter, EDITOR_TEXT_PAD, int32(s.tabWidth))
		if sdl.GetModState()&sdl.KMOD_SHIFT == 0 {
			ed.anchor = ed.cursor
		}
		s.dragging = true
		s.terminalFocused = false
	}
}

func handleMouseUp(s *AppState) { s.dragging = false }

func handleMouseMotion(s *AppState, x, y int32) {
	if s.picker != nil {
		return
	}
	if !s.dragging || s.home || len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor
	gutter := s.editorGutter(ed)
	// Auto-scroll si la souris sort verticalement de l'éditeur.
	if y < s.editorRect.Y {
		ed.ScrollLines(-1, s.visibleLines)
	} else if y > s.editorRect.Y+s.editorRect.H {
		ed.ScrollLines(1, s.visibleLines)
	}
	ed.SetCursorFromScreen(x, y, s.editorRect.X, s.editorRect.Y, EDITOR_PAD, s.lineH, s.charW, gutter, EDITOR_TEXT_PAD, int32(s.tabWidth))
}

func handleMouseWheel(s *AppState, amount int32) {
	if amount == 0 {
		return
	}
	if s.picker != nil {
		s.pickerWheel(amount)
		return
	}
	if s.langPicker || s.confirm != nil {
		return
	}
	if s.completionWheel(amount) {
		return
	}
	if s.panel != PanelNone && hit(s.panelRect, s.mouseX, s.mouseY) {
		step := int(amount * 3)
		switch s.panel {
		case PanelFiles:
			s.fileScroll -= step
		case PanelProblems:
			s.problemsScroll -= step
		case PanelSettings:
			s.settingsScroll -= step
		case PanelGit:
			s.gitScroll -= step
		case PanelTerminal:
			if s.terminal != nil {
				s.terminalScroll += step
				hist := s.terminal.HistoryLen()
				if s.terminalScroll > hist {
					s.terminalScroll = hist
				}
				if s.terminalScroll < 0 {
					s.terminalScroll = 0
				}
			}
		}
		return
	}
	if !s.home && len(s.tabs) > 0 && hit(s.editorRect, s.mouseX, s.mouseY) {
		ed := s.tabs[s.currentTab].editor
		ed.ScrollLines(-int(amount*3), s.visibleLines)
	}
}

func handleKeyDown(s *AppState, sym sdl.Keycode, mod uint16) {
	shift := mod&sdl.KMOD_SHIFT != 0
	ctrl := mod&sdl.KMOD_CTRL != 0

	// Une touche non textuelle (ou un événement sans TextInput) ne doit pas
	// laisser un caractère supprimé en attente et avaler la frappe suivante.
	if s.suppressText {
		s.suppressText = false
	}

	// --- Sélecteur de fichiers ---
	if s.picker != nil {
		s.pickerKeyDown(sym, mod)
		return
	}

	// --- Sélecteur de langue ---
	if s.langPicker {
		items := s.filteredLanguages()
		switch sym {
		case sdl.K_ESCAPE:
			s.langPicker = false
		case sdl.K_UP:
			if s.langSel > 0 {
				s.langSel--
			} else {
				s.langSel = len(items) - 1
			}
		case sdl.K_DOWN:
			if s.langSel < len(items)-1 {
				s.langSel++
			} else {
				s.langSel = 0
			}
		case sdl.K_PAGEUP:
			s.langSel -= 8
			if s.langSel < 0 {
				s.langSel = 0
			}
		case sdl.K_PAGEDOWN:
			s.langSel += 8
			if s.langSel >= len(items) {
				s.langSel = len(items) - 1
			}
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			if len(items) > 0 && s.langSel >= 0 && s.langSel < len(items) {
				s.applyLanguageChoice(items[s.langSel])
			}
		case sdl.K_BACKSPACE:
			if len(s.langFilter) > 0 {
				_, size := utf8.DecodeLastRuneInString(s.langFilter)
				s.langFilter = s.langFilter[:len(s.langFilter)-size]
				s.langSel = 0
				s.langScroll = 0
			}
		}
		return
	}

	// --- Boîte de confirmation ---
	if s.confirm != nil {
		if sym == sdl.K_ESCAPE {
			s.confirm = nil
			s.pendingCloseTab = -1
			s.pendingQuitSave = false
		}
		return
	}

	// --- Saisie de texte (recherche, goto, save as, open) ---
	if s.inputMode != "" {
		switch sym {
		case sdl.K_ESCAPE:
			s.inputMode = ""
			s.inputBuffer = ""
			s.pendingAfterSaveClose = -1
			s.pendingQuitSave = false
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			s.executeInputMode()
		case sdl.K_BACKSPACE:
			if len(s.inputBuffer) > 0 {
				_, size := utf8.DecodeLastRuneInString(s.inputBuffer)
				s.inputBuffer = s.inputBuffer[:len(s.inputBuffer)-size]
			}
		case sdl.K_u:
			if ctrl {
				s.inputBuffer = ""
			}
		}
		return
	}

	if s.ctxVisible && sym == sdl.K_ESCAPE {
		s.ctxVisible = false
		return
	}

	// --- Échap ferme le panneau inférieur (Settings, Terminal, Files, ...) ---
	if sym == sdl.K_ESCAPE && s.panel != PanelNone {
		s.closeCompletion()
		s.panel = PanelNone
		s.terminalFocused = false
		return
	}

	// --- Popup d'autocomplétion ---
	if s.comp.visible && len(s.tabs) > 0 && s.comp.editor == s.tabs[s.currentTab].editor {
		consumed := true
		switch sym {
		case sdl.K_ESCAPE:
			s.closeCompletion()
		case sdl.K_DOWN:
			s.completionMove(1)
		case sdl.K_UP:
			s.completionMove(-1)
		case sdl.K_PAGEDOWN:
			s.completionPage(1)
		case sdl.K_PAGEUP:
			s.completionPage(-1)
		case sdl.K_p:
			if ctrl && shift {
				s.completionMove(-1)
			} else {
				consumed = false
			}
		case sdl.K_n:
			if ctrl && shift {
				s.completionMove(1)
			} else {
				consumed = false
			}
		case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_TAB:
			if sym == sdl.K_TAB && shift {
				s.closeCompletion()
			} else {
				s.acceptCompletion()
			}
		case sdl.K_LEFT, sdl.K_RIGHT, sdl.K_HOME, sdl.K_END:
			s.closeCompletion()
			consumed = false
		case sdl.K_BACKSPACE, sdl.K_DELETE:
			consumed = false
		default:
			consumed = false
		}
		if consumed {
			return
		}
	}

	// --- Terminal focalisé ---
	if s.terminalFocused && s.terminal != nil {
		switch sym {
		case sdl.K_ESCAPE:
			s.terminalFocused = false
		case sdl.K_v:
			if ctrl {
				if data := readClipboard(); len(data) > 0 {
					s.termWrite(data)
				}
				return
			}
			s.termWrite([]byte("v"))
		case sdl.K_RETURN, sdl.K_KP_ENTER:
			s.termWrite([]byte("\r"))
		case sdl.K_BACKSPACE:
			s.termWrite([]byte{127})
		case sdl.K_TAB:
			if shift {
				s.termWrite([]byte("\x1b[Z"))
			} else {
				s.termWrite([]byte("\t"))
			}
		case sdl.K_UP:
			s.termWrite([]byte("\x1b[A"))
		case sdl.K_DOWN:
			s.termWrite([]byte("\x1b[B"))
		case sdl.K_RIGHT:
			s.termWrite([]byte("\x1b[C"))
		case sdl.K_LEFT:
			s.termWrite([]byte("\x1b[D"))
		case sdl.K_HOME:
			s.termWrite([]byte("\x1b[H"))
		case sdl.K_END:
			s.termWrite([]byte("\x1b[F"))
		case sdl.K_PAGEUP:
			s.termWrite([]byte("\x1b[5~"))
		case sdl.K_PAGEDOWN:
			s.termWrite([]byte("\x1b[6~"))
		case sdl.K_DELETE:
			s.termWrite([]byte("\x1b[3~"))
		default:
			if ctrl && sym >= sdl.K_a && sym <= sdl.K_z {
				s.termWrite([]byte{byte(sym-'a') + 1})
			}
		}
		return
	}

	// --- Raccourcis globaux ---
	if ctrl {
		switch sym {
		case sdl.K_n:
			s.newTab()
			return
		case sdl.K_o:
			if shift {
				s.openFolderDialog()
			} else {
				s.openFileDialog()
			}
			return
		case sdl.K_q:
			s.requestQuit()
			return
		case sdl.K_TAB:
			if shift {
				s.nextTab(-1)
			} else {
				s.nextTab(1)
			}
			return
		case sdl.K_g:
			if shift {
				s.toggleGitPanel()
				return
			}
		case sdl.K_l:
			if shift && !s.home {
				s.openLanguagePicker()
				return
			}
		case sdl.K_i:
			if shift && !s.home {
				s.formatCurrentDocument()
				return
			}
		case sdl.K_SPACE:
			if !s.home && len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
				s.scheduleCompletion(s.tabs[s.currentTab].editor, 1, "", true, 0)
				return
			}
		case sdl.K_EQUALS, sdl.K_KP_PLUS:
			s.changeFontSize(+1)
			return
		case sdl.K_MINUS, sdl.K_KP_MINUS:
			s.changeFontSize(-1)
			return
		}
	}

	if mod&sdl.KMOD_ALT != 0 && shift && sym == sdl.K_f {
		if !s.home {
			s.formatCurrentDocument()
		}
		return
	}

	// Sur l'écran d'accueil, aucune touche ne doit modifier l'éditeur caché.
	if s.home || len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor

	switch sym {
	case sdl.K_ESCAPE:
		if ed.HasSelection() {
			ed.anchor = ed.cursor
		} else if !s.navigateBack() {
			// Échap sans sélection ni onglet précédent : retour à l'accueil.
			s.showHome()
		}
	case sdl.K_BACKSPACE:
		if ctrl {
			ed.DeleteWordBack()
		} else {
			ed.DeleteBack()
		}
		ed.NotifyChange()
		s.afterEditorEditForCompletion(ed)
	case sdl.K_DELETE:
		if ctrl {
			ed.DeleteWordForward()
		} else {
			ed.DeleteForward()
		}
		ed.NotifyChange()
		s.afterEditorEditForCompletion(ed)
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		s.closeCompletion()
		ed.AutoIndent(s.tabWidth)
		ed.NotifyChange()
	case sdl.K_TAB:
		s.closeCompletion()
		if shift {
			ed.OutdentLine(s.tabWidth)
		} else {
			ed.InsertText(strings.Repeat(" ", s.tabWidth))
		}
		ed.NotifyChange()
	case sdl.K_LEFT:
		if ctrl {
			ed.MoveWordLeft(shift)
		} else {
			ed.MoveLeft(shift)
		}
	case sdl.K_RIGHT:
		if ctrl {
			ed.MoveWordRight(shift)
		} else {
			ed.MoveRight(shift)
		}
	case sdl.K_UP:
		ed.MoveUp(shift)
	case sdl.K_DOWN:
		ed.MoveDown(shift)
	case sdl.K_HOME:
		if ctrl {
			ed.MoveDocStart(shift)
		} else {
			ed.MoveHome(shift)
		}
	case sdl.K_END:
		if ctrl {
			ed.MoveDocEnd(shift)
		} else {
			ed.MoveEnd(shift)
		}
	case sdl.K_PAGEUP:
		ed.MovePage(-s.visibleLines, shift)
	case sdl.K_PAGEDOWN:
		ed.MovePage(s.visibleLines, shift)
	case sdl.K_s:
		if ctrl {
			if shift {
				s.pendingAfterSaveClose = -1
				s.startSaveAs(ed)
			} else {
				s.saveCurrent()
			}
		}
	case sdl.K_w:
		if ctrl {
			s.requestCloseTab(s.currentTab)
		}
	case sdl.K_z:
		if ctrl {
			if shift {
				ed.Redo()
			} else {
				ed.Undo()
			}
			ed.NotifyChange()
		}
	case sdl.K_y:
		if ctrl {
			ed.Redo()
			ed.NotifyChange()
		}
	case sdl.K_a:
		if ctrl {
			ed.SelectAll()
		}
	case sdl.K_c:
		if ctrl {
			copyToClipboard(ed)
		}
	case sdl.K_x:
		if ctrl {
			copyToClipboard(ed)
			ed.DeleteBack()
			ed.NotifyChange()
		}
	case sdl.K_v:
		if ctrl {
			pasteFromClipboard(ed)
			ed.NotifyChange()
		}
	case sdl.K_f:
		if ctrl {
			s.inputMode = "find"
			s.inputBuffer = ""
		}
	case sdl.K_g:
		if ctrl {
			s.inputMode = "goto"
			s.inputBuffer = ""
		}
	case sdl.K_F3:
		if s.lastSearch != "" {
			if shift {
				// Recherche précédente : dernière occurrence avant la sélection courante
				selS, _ := ed.SelectionRange()
				best := -1
				pos := 0
				for {
					idx := ed.FindNext(s.lastSearch, pos)
					if idx < 0 || idx >= selS {
						break
					}
					best = idx
					pos = idx + 1
				}
				if best >= 0 {
					ed.FindNext(s.lastSearch, best)
				} else {
					ed.FindNext(s.lastSearch, 0)
				}
				ed.EnsureCursorVisible(s.visibleLines)
			} else {
				if pos := ed.FindNext(s.lastSearch, ed.cursor); pos >= 0 {
					ed.EnsureCursorVisible(s.visibleLines)
				}
			}
		}
	case sdl.K_F5:
		if s.fileTree != nil {
			s.fileTree.Refresh()
		}
		if s.panel == PanelGit {
			s.requestGitRefresh(true)
		}
	}
}

func handleTextInput(s *AppState, txt string) {
	if len(txt) == 0 {
		return
	}
	if s.suppressText {
		s.suppressText = false
		return
	}
	if s.picker != nil {
		s.pickerTextInput(txt)
		return
	}
	if s.langPicker {
		s.langFilter += txt
		s.langSel = 0
		s.langScroll = 0
		return
	}
	if s.confirm != nil {
		return
	}
	if s.inputMode != "" {
		s.inputBuffer += txt
		return
	}
	if s.terminalFocused && s.terminal != nil {
		s.termWrite([]byte(txt))
		return
	}
	if s.home || len(s.tabs) == 0 {
		return
	}
	ed := s.tabs[s.currentTab].editor
	if len(txt) == 1 {
		c := txt[0]
		switch c {
		case '{':
			s.closeCompletion()
			ed.AutoPair('{', '}')
			ed.NotifyChange()
			return
		case '(':
			s.closeCompletion()
			ed.AutoPair('(', ')')
			ed.NotifyChange()
			return
		case '[':
			s.closeCompletion()
			ed.AutoPair('[', ']')
			ed.NotifyChange()
			return
		case '"', '\'':
			if ed.CharAtCursor() == c {
				s.closeCompletion()
				ed.MoveRight(false)
				return
			}
			s.closeCompletion()
			ed.AutoPair(c, c)
			ed.NotifyChange()
			s.afterEditorTyped(ed, txt)
			return
		case '}', ')', ']':
			if ed.CharAtCursor() == c {
				s.closeCompletion()
				ed.MoveRight(false)
				return
			}
		}
	}
	ed.InsertText(txt)
	ed.NotifyChange()
	s.afterEditorTyped(ed, txt)
}

// ---------- Main ----------

func main() {
	cliOpts, handled, code := handleCLI(os.Args[1:], os.Stdout, os.Stderr)
	if handled {
		os.Exit(code)
	}

	settings := loadSettings()
	setUILanguage(settings.UILanguage)
	applyTheme(settings.ThemeIndex)

	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		fmt.Println("sdl.Init:", err)
		os.Exit(1)
	}
	defer sdl.Quit()

	if err := ttf.Init(); err != nil {
		fmt.Println("ttf.Init:", err)
		os.Exit(1)
	}
	defer ttf.Quit()

	window, err := sdl.CreateWindow("Exodia",
		sdl.WINDOWPOS_CENTERED, sdl.WINDOWPOS_CENTERED,
		WINDOW_W_DEFAULT, WINDOW_H_DEFAULT,
		sdl.WINDOW_SHOWN|sdl.WINDOW_RESIZABLE)
	if err != nil {
		fmt.Println("CreateWindow:", err)
		os.Exit(1)
	}
	defer window.Destroy()

	renderer, err := sdl.CreateRenderer(window, -1, sdl.RENDERER_ACCELERATED|sdl.RENDERER_PRESENTVSYNC)
	if err != nil {
		renderer, err = sdl.CreateRenderer(window, -1, sdl.RENDERER_SOFTWARE|sdl.RENDERER_PRESENTVSYNC)
		if err != nil {
			renderer, err = sdl.CreateRenderer(window, -1, sdl.RENDERER_SOFTWARE)
		}
	}
	if err != nil {
		fmt.Println("CreateRenderer:", err)
		os.Exit(1)
	}
	defer renderer.Destroy()
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)

	logo, logoW, logoH, _ := createLogoTexture(renderer)
	if logo != nil {
		defer logo.Destroy()
	}
	setWindowLogoIcon(window)

	font, err := loadFont(settings.FontSize)
	if err != nil {
		fmt.Println("loadFont:", err)
		os.Exit(1)
	}
	defer func() {
		if font != nil {
			font.Close()
		}
	}()
	defer clearTextCache()

	s := &AppState{
		fontSize:              settings.FontSize,
		tabWidth:              settings.TabWidth,
		autosave:              settings.Autosave,
		autosaveInterval:      settings.AutosaveInterval,
		themeIndex:            settings.ThemeIndex,
		formatOnSave:          settings.FormatOnSave,
		font:                  font,
		logo:                  logo,
		logoW:                 logoW,
		logoH:                 logoH,
		panel:                 PanelNone,
		pendingAfterSaveClose: -1,
		pendingCloseTab:       -1,
	}

	// Ouvre les fichiers/dossiers passés en arguments (exodia ., exodia main.go,
	// exodia --file main.go --line 42, exodia --folder ~/projet…).
	openPathsFromCLI(s, cliOpts)

	sdl.StartTextInput()
	defer sdl.StopTextInput()
	sdl.EventState(sdl.DROPFILE, sdl.ENABLE)

	autosaveTicker := time.NewTicker(250 * time.Millisecond)
	defer autosaveTicker.Stop()
	lastProblems := time.Now()

	running := true
	for running {
		frameStart := time.Now()
		w, h := window.GetSize()

		for {
			ev := sdl.PollEvent()
			if ev == nil {
				break
			}
			switch e := ev.(type) {
			case *sdl.QuitEvent:
				s.requestQuit()
			case *sdl.MouseButtonEvent:
				s.mouseX, s.mouseY = e.X, e.Y
				if e.Type == sdl.MOUSEBUTTONDOWN {
					handleMouseDown(s, e.X, e.Y, e.Button)
				} else if e.Type == sdl.MOUSEBUTTONUP {
					handleMouseUp(s)
				}
			case *sdl.MouseMotionEvent:
				s.mouseX, s.mouseY = e.X, e.Y
				if e.State&1 != 0 {
					handleMouseMotion(s, e.X, e.Y)
				}
			case *sdl.MouseWheelEvent:
				handleMouseWheel(s, e.Y)
			case *sdl.TextInputEvent:
				handleTextInput(s, textInputToString(e.Text))
			case *sdl.KeyboardEvent:
				if e.Type == sdl.KEYDOWN {
					handleKeyDown(s, e.Keysym.Sym, e.Keysym.Mod)
				}
			case *sdl.DropEvent:
				if e.Type == sdl.DROPFILE && e.File != "" {
					s.openPath(e.File)
				}
			}
		}

		s.pollNativePicker()
		s.pollFormatter()
		s.pollLSPInstall()
		s.pollGit()
		s.tickCompletion()
		s.pollCompletion()
		// Actualise le panneau dès qu'un serveur publie des diagnostics.
		if lspDiagsChanged.Swap(false) && s.panel == PanelProblems {
			s.updateProblems()
		}

		select {
		case <-autosaveTicker.C:
			s.tickAutosave()
			if s.panel == PanelProblems && time.Since(lastProblems) >= 700*time.Millisecond {
				s.updateProblems()
				lastProblems = time.Now()
			}
		default:
		}

		if s.quit {
			running = false
		}

		computeLayout(s, int32(w), int32(h))
		beginTextFrame()

		setColor(renderer, currentTheme.Bg)
		_ = renderer.Clear()

		drawTopBar(renderer, s, int32(w))
		drawFileBar(renderer, s, int32(w))
		if s.home || len(s.tabs) == 0 {
			drawWelcome(renderer, s, int32(w), int32(h))
		} else {
			drawEditor(renderer, s)
		}
		if s.panel != PanelNone {
			drawPanel(renderer, s)
		}
		drawStatusBar(renderer, s, int32(w), int32(h))
		drawBottomTabs(renderer, s, int32(w), int32(h))
		drawContextMenu(renderer, s)
		if s.comp.visible {
			s.drawCompletion(renderer)
		}
		if s.langPicker {
			drawLangPicker(renderer, s)
		}
		if s.confirm != nil {
			drawConfirm(renderer, s)
		}
		if s.picker != nil {
			s.drawFilePicker(renderer)
		}

		renderer.Present()

		if elapsed := time.Since(frameStart); elapsed < 16*time.Millisecond {
			sdl.Delay(uint32((16*time.Millisecond - elapsed) / time.Millisecond))
		}
	}

	if s.terminal != nil {
		s.terminal.Close()
	}
	ShutdownAllLSP()
	s.persistSettings()
}
