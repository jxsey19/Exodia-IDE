package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// ---------- Gestionnaire de version (panneau Git) ----------

func (s *AppState) openGitPanel() {
	s.closeCompletion()
	s.panel = PanelGit
	s.terminalFocused = false
	s.gitScroll = 0
	s.requestGitRefresh(true)
}

func (s *AppState) toggleGitPanel() {
	if s.panel == PanelGit {
		s.panel = PanelNone
		s.terminalFocused = false
		return
	}
	s.openGitPanel()
}

// requestGitRefresh lance une lecture asynchrone de l'état Git pour ne jamais
// bloquer l'interface. Si une lecture est déjà en cours, elle est relancée dès
// son achèvement.
func (s *AppState) requestGitRefresh(force bool) {
	if s == nil {
		return
	}
	if s.gitCh != nil {
		if force {
			s.gitPendingAgain = true
		}
		return
	}
	dir := gitWorkspaceDir(s)
	s.gitLoading = true
	ch := make(chan GitInfo, 1)
	s.gitCh = ch
	go func() {
		ch <- loadGitInfo(dir)
	}()
}

// pollGit récupère le résultat de la dernière lecture Git.
func (s *AppState) pollGit() {
	if s.gitCh == nil {
		return
	}
	select {
	case info := <-s.gitCh:
		s.gitCh = nil
		s.gitLoading = false
		cur := gitWorkspaceDir(s)
		if info.Dir == cur {
			s.gitInfo = info
		}
		if s.gitPendingAgain || info.Dir != cur {
			s.gitPendingAgain = false
			s.requestGitRefresh(true)
		}
	default:
	}
}

// notifyGitChanged rafraîchit le panneau Version après une modification du
// dépôt (enregistrement, renommage, action Git…).
func (s *AppState) notifyGitChanged() {
	if s.panel == PanelGit {
		s.requestGitRefresh(true)
	}
}

func (s *AppState) gitRoot() string {
	if s.gitInfo.Root != "" {
		return s.gitInfo.Root
	}
	return findGitRoot(gitWorkspaceDir(s))
}

func (s *AppState) gitErrorMessage(err error) {
	if err == nil {
		return
	}
	s.alert(tr("Erreur Git", "Git error"), err.Error())
}

func (s *AppState) finishGitCommit(message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	root := s.gitRoot()
	if root == "" {
		return
	}
	if err := gitCommit(root, message); err != nil {
		s.gitErrorMessage(err)
	}
	s.requestGitRefresh(true)
}

func (s *AppState) finishGitBranch(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	root := s.gitRoot()
	if root == "" {
		return
	}
	if err := gitCreateBranch(root, name); err != nil {
		s.gitErrorMessage(err)
	}
	s.requestGitRefresh(true)
}

func (s *AppState) runGitPanelAction(action, path string) {
	switch action {
	case "git_refresh":
		s.requestGitRefresh(true)
	case "git_init":
		dir := gitWorkspaceDir(s)
		if err := gitInit(dir); err != nil {
			s.gitErrorMessage(err)
			return
		}
		// Un dépôt neuf dans un dossier de travail : on rafraîchit l'état.
		s.requestGitRefresh(true)
	case "git_stage_all":
		root := s.gitRoot()
		if root == "" {
			return
		}
		if err := gitStageAll(root); err != nil {
			s.gitErrorMessage(err)
			return
		}
		s.requestGitRefresh(true)
	case "git_unstage_all":
		root := s.gitRoot()
		if root == "" {
			return
		}
		if err := gitUnstageAll(root); err != nil {
			s.gitErrorMessage(err)
			return
		}
		s.requestGitRefresh(true)
	case "git_commit":
		if s.gitRoot() == "" {
			return
		}
		s.inputMode = "git_commit"
		s.inputBuffer = ""
	case "git_branch":
		if s.gitRoot() == "" {
			return
		}
		s.inputMode = "git_branch"
		s.inputBuffer = ""
	case "git_open":
		if path != "" {
			if st, err := os.Stat(path); err == nil && !st.IsDir() {
				s.openFileInTab(path)
			}
		}
	}
}

func (s *AppState) handleGitPanelClick(x, y int32) bool {
	for i, rect := range s.gitRects {
		if !hit(rect, x, y) {
			continue
		}
		if i >= len(s.gitActions) {
			continue
		}
		path := ""
		if i < len(s.gitPaths) {
			path = s.gitPaths[i]
		}
		s.runGitPanelAction(s.gitActions[i], path)
		return true
	}
	return false
}

type gitDrawRow struct {
	kind   string // section, file, commit, info, error
	text   string
	detail string
	extra  string
	badge  string
	action string
	path   string
	color  sdl.Color
}

func gitBadgeColor(f GitFile) sdl.Color {
	switch {
	case f.Conflict():
		return currentTheme.Error
	case f.Untracked():
		return currentTheme.Info
	case f.X != ' ' && f.X != '?':
		return currentTheme.String
	case f.Y == 'D':
		return currentTheme.Error
	default:
		return currentTheme.Warning
	}
}

func drawGitPanel(r *sdl.Renderer, s *AppState, rect sdl.Rect, pad int32) {
	lineH := s.lineH + 4
	btnH := s.lineH + 4
	s.gitRects = s.gitRects[:0]
	s.gitActions = s.gitActions[:0]
	s.gitPaths = s.gitPaths[:0]

	x := rect.X + pad
	y := rect.Y + pad
	maxX := rect.X + rect.W - pad

	addBtn := func(label, action string) {
		bw := textWidth(s.font, label) + 24
		if bw < 44 {
			bw = 44
		}
		if x+bw > maxX {
			x = rect.X + pad
			y += btnH + 6
		}
		br := sdl.Rect{X: x, Y: y, W: bw, H: btnH}
		hovered := hit(br, s.mouseX, s.mouseY)
		bg := currentTheme.BgButton
		textCol := currentTheme.TextBright
		if hovered {
			bg = lighter(currentTheme.BgButton, 1.3)
		}
		setColor(r, bg)
		fillRoundRect(r, br, RADIUS_SM)
		setColor(r, currentTheme.Border)
		strokeRoundRect(r, br, RADIUS_SM)
		lw := textWidth(s.font, label)
		drawText(r, s.font, br.X+(br.W-lw)/2, br.Y+2, label, textCol)
		s.gitRects = append(s.gitRects, br)
		s.gitActions = append(s.gitActions, action)
		s.gitPaths = append(s.gitPaths, "")
		x += bw + 8
	}

	info := s.gitInfo
	if info.Repo {
		addBtn(tr("Tout indexer", "Stage all"), "git_stage_all")
		addBtn(tr("Désindexer", "Unstage all"), "git_unstage_all")
		addBtn(tr("Valider…", "Commit…"), "git_commit")
		addBtn(tr("Branche…", "Branch…"), "git_branch")
		addBtn(tr("Rafraîchir", "Refresh"), "git_refresh")
	} else {
		addBtn(tr("Initialiser le dépôt", "Initialize repository"), "git_init")
		addBtn(tr("Rafraîchir", "Refresh"), "git_refresh")
	}
	y += btnH + 8
	contentW := rect.W - 2*pad

	if s.gitLoading {
		drawText(r, s.font, rect.X+pad, y, tr("Chargement de l'état Git…", "Loading Git status…"), currentTheme.TextMuted)
		y += lineH
	}
	if info.Err != "" {
		txt := truncateToWidth(s.font, info.Err, contentW)
		drawText(r, s.font, rect.X+pad, y, txt, currentTheme.Error)
		y += lineH
	}
	if info.Repo {
		branch := info.Branch
		if branch == "" {
			branch = "—"
		}
		status := tr("Branche : ", "Branch: ") + branch
		if info.Upstream != "" {
			status += " → " + info.Upstream
		}
		if info.Ahead > 0 {
			status += fmt.Sprintf("  ↑%d", info.Ahead)
		}
		if info.Behind > 0 {
			status += fmt.Sprintf("  ↓%d", info.Behind)
		}
		staged := info.StagedCount()
		unstaged := len(info.Files) - staged
		status += fmt.Sprintf("   •   %d %s, %d %s",
			staged, tr("indexé(s)", "staged"),
			unstaged, tr("non indexé(s)", "unstaged"))
		status = truncateToWidth(s.font, status, contentW)
		drawText(r, s.font, rect.X+pad, y, status, currentTheme.TextBright)
		y += lineH
	} else if !s.gitLoading && info.Err == "" {
		drawText(r, s.font, rect.X+pad, y, tr("Aucun dépôt Git dans ce dossier.", "No Git repository in this folder."), currentTheme.Text)
		y += lineH
		drawText(r, s.font, rect.X+pad, y, tr("Initialisez un dépôt pour suivre les versions.", "Initialize a repository to track versions."), currentTheme.TextMuted)
		y += lineH
	}

	if !info.Repo {
		return
	}

	var rows []gitDrawRow
	rows = append(rows, gitDrawRow{
		kind: "section",
		text: fmt.Sprintf(tr("Fichiers modifiés (%d)", "Changed files (%d)"), len(info.Files)),
	})
	if len(info.Files) == 0 {
		rows = append(rows, gitDrawRow{kind: "info", text: tr("Aucune modification.", "No changes.")})
	}
	for _, f := range info.Files {
		label := f.Path
		if f.OrigPath != "" {
			label = f.OrigPath + " → " + f.Path
		}
		action := "git_open"
		if f.X == 'D' || f.Y == 'D' {
			action = ""
		}
		rows = append(rows, gitDrawRow{
			kind:   "file",
			text:   label,
			badge:  f.Badge(),
			action: action,
			path:   filepath.Join(info.Root, f.Path),
			color:  gitBadgeColor(f),
		})
	}
	rows = append(rows, gitDrawRow{
		kind: "section",
		text: fmt.Sprintf(tr("Journal (%d)", "History (%d)"), len(info.Log)),
	})
	if len(info.Log) == 0 {
		rows = append(rows, gitDrawRow{kind: "info", text: tr("Aucun commit.", "No commits.")})
	}
	for _, c := range info.Log {
		extra := c.Author
		if c.When != "" {
			if extra != "" {
				extra += " · "
			}
			extra += c.When
		}
		rows = append(rows, gitDrawRow{
			kind:   "commit",
			text:   c.Hash,
			detail: c.Subject,
			extra:  extra,
		})
	}

	bodyTop := y + 2
	bodyH := rect.Y + rect.H - bodyTop - 4
	if bodyH < lineH {
		return
	}
	rowH := lineH
	visible := int(bodyH / rowH)
	if visible < 1 {
		visible = 1
	}
	maxScroll := len(rows) - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	s.gitMaxScroll = maxScroll
	if s.gitScroll > maxScroll {
		s.gitScroll = maxScroll
	}
	if s.gitScroll < 0 {
		s.gitScroll = 0
	}

	oldClip := saveRenderClip(r)
	clip := sdl.Rect{X: rect.X + 1, Y: bodyTop, W: rect.W - 2, H: bodyH}
	_ = r.SetClipRect(&clip)

	for i := 0; i < visible; i++ {
		idx := s.gitScroll + i
		if idx >= len(rows) {
			break
		}
		row := rows[idx]
		ry := bodyTop + int32(i)*rowH
		rowRect := sdl.Rect{X: rect.X + 6, Y: ry - 1, W: rect.W - 12, H: rowH}
		hovered := hit(rowRect, s.mouseX, s.mouseY)
		if hovered && row.action != "" {
			setColor(r, lighter(currentTheme.BgPanel, 1.35))
			fillRoundRect(r, rowRect, 4)
		}
		switch row.kind {
		case "section":
			drawText(r, s.font, rect.X+pad, ry, row.text, currentTheme.Accent)
		case "info":
			drawText(r, s.font, rect.X+pad, ry, row.text, currentTheme.TextMuted)
		case "error":
			drawText(r, s.font, rect.X+pad, ry, truncateToWidth(s.font, row.text, contentW), currentTheme.Error)
		case "file":
			badge := row.badge
			if badge == "" {
				badge = " "
			}
			drawText(r, s.font, rect.X+pad, ry, badge, row.color)
			labelX := rect.X + pad + 26
			maxLabel := int32(rect.X+rect.W-pad) - labelX
			drawText(r, s.font, labelX, ry, truncateToWidth(s.font, row.text, maxLabel), currentTheme.Text)
		case "commit":
			drawText(r, s.font, rect.X+pad, ry, row.text, currentTheme.Accent)
			hashW := int32(78)
			tx := rect.X + pad + hashW
			rest := row.detail
			if row.extra != "" {
				rest += "  ·  " + row.extra
			}
			maxRest := int32(rect.X+rect.W-pad) - tx
			drawText(r, s.font, tx, ry, truncateToWidth(s.font, rest, maxRest), currentTheme.Text)
		}
		if row.action != "" {
			s.gitRects = append(s.gitRects, rowRect)
			s.gitActions = append(s.gitActions, row.action)
			s.gitPaths = append(s.gitPaths, row.path)
		}
	}
	restoreRenderClip(r, oldClip)

	if maxScroll > 0 {
		endIdx := s.gitScroll + visible
		if endIdx > len(rows) {
			endIdx = len(rows)
		}
		infoTxt := fmt.Sprintf("%d–%d / %d", s.gitScroll+1, endIdx, len(rows))
		iw := textWidth(s.font, infoTxt)
		drawText(r, s.font, rect.X+rect.W-iw-16, bodyTop-1, infoTxt, currentTheme.TextMuted)
	}
}
