package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// GitCommit décrit une entrée du journal Git.
type GitCommit struct {
	Hash    string
	Author  string
	When    string
	Subject string
}

// GitFile décrit un fichier modifié tel que renvoyé par git status.
type GitFile struct {
	Path     string
	OrigPath string
	X, Y     byte
}

func (f GitFile) Untracked() bool { return f.X == '?' && f.Y == '?' }
func (f GitFile) Staged() bool    { return f.X != ' ' && f.X != '?' }
func (f GitFile) Unstaged() bool  { return f.Y != ' ' || f.Untracked() }

func (f GitFile) Conflict() bool {
	return f.X == 'U' || f.Y == 'U' || (f.X == 'A' && f.Y == 'A') || (f.X == 'D' && f.Y == 'D')
}

// Badge retourne le libellé court affiché dans le panneau de version.
func (f GitFile) Badge() string {
	if f.Untracked() {
		return "??"
	}
	if f.Conflict() {
		return "!"
	}
	if f.X != ' ' && f.X != '?' {
		return string(f.X)
	}
	if f.Y != ' ' {
		return string(f.Y)
	}
	return " "
}

// GitStatus est le résultat analysé de git status --porcelain=v1 -z -b.
type GitStatus struct {
	Branch   string
	Upstream string
	Ahead    int
	Behind   int
	Files    []GitFile
}

// GitInfo regroupe l'état complet du dépôt pour le panneau Version.
type GitInfo struct {
	Dir      string
	Root     string
	Repo     bool
	Branch   string
	Upstream string
	Ahead    int
	Behind   int
	Files    []GitFile
	Log      []GitCommit
	Err      string
}

func (g GitInfo) StagedCount() int {
	n := 0
	for _, f := range g.Files {
		if f.Staged() {
			n++
		}
	}
	return n
}

// gitWorkspaceDir choisit le dossier de travail : dossier ouvert, sinon
// dossier du fichier courant, sinon dossier courant du processus.
func gitWorkspaceDir(s *AppState) string {
	if s != nil {
		if s.fileTree != nil && s.fileTree.root != "" {
			return s.fileTree.root
		}
		if len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
			if p := s.tabs[s.currentTab].editor.path; p != "" {
				return filepath.Dir(p)
			}
		}
		for _, tab := range s.tabs {
			if tab != nil && tab.editor != nil && tab.editor.path != "" {
				return filepath.Dir(tab.editor.path)
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// runGit exécute git sans interaction et avec un délai maximal pour ne jamais
// bloquer l'interface.
func runGit(dir string, args ...string) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", errors.New("git introuvable dans le PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	full := make([]string, 0, len(args)+3)
	full = append(full, "-C", dir, "-c", "core.quotepath=false")
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"LC_ALL=C",
		"LANG=C",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("git : délai dépassé")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}

// findGitRoot retourne la racine du dépôt contenant dir, ou "" si dir n'est
// pas dans un dépôt Git.
func findGitRoot(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	root := strings.TrimSpace(out)
	if root == "" {
		return ""
	}
	return root
}

// parseGitStatusAnalyse la sortie de `git status --porcelain=v1 -z -b`.
func parseGitStatus(out string) GitStatus {
	var st GitStatus
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "## ") {
			parseGitBranchHeader(strings.TrimPrefix(tok, "## "), &st)
			continue
		}
		if len(tok) < 4 {
			continue
		}
		f := GitFile{X: tok[0], Y: tok[1], Path: tok[3:]}
		if f.X == 'R' || f.X == 'C' || f.Y == 'R' || f.Y == 'C' {
			if i+1 < len(tokens) && tokens[i+1] != "" {
				f.OrigPath = tokens[i+1]
				i++
			}
		}
		st.Files = append(st.Files, f)
	}
	return st
}

func parseGitBranchHeader(h string, st *GitStatus) {
	h = strings.TrimSpace(h)
	switch {
	case strings.HasPrefix(h, "No commits yet on "):
		st.Branch = strings.TrimPrefix(h, "No commits yet on ")
		return
	case strings.HasPrefix(h, "Initial commit on "):
		st.Branch = strings.TrimPrefix(h, "Initial commit on ")
		return
	case h == "HEAD (no branch)":
		st.Branch = "HEAD"
		return
	}
	if idx := strings.Index(h, "..."); idx >= 0 {
		st.Branch = h[:idx]
		rest := h[idx+3:]
		if br := strings.Index(rest, " ["); br >= 0 {
			st.Upstream = rest[:br]
			info := strings.TrimSpace(strings.TrimSuffix(rest[br+2:], "]"))
			for _, part := range strings.Split(info, ",") {
				part = strings.TrimSpace(part)
				var n int
				if strings.HasPrefix(part, "ahead ") {
					if _, err := fmt.Sscanf(strings.TrimPrefix(part, "ahead "), "%d", &n); err == nil {
						st.Ahead = n
					}
				} else if strings.HasPrefix(part, "behind ") {
					if _, err := fmt.Sscanf(strings.TrimPrefix(part, "behind "), "%d", &n); err == nil {
						st.Behind = n
					}
				}
			}
		} else {
			st.Upstream = rest
		}
		return
	}
	st.Branch = h
}

// parseGitLogAnalyse la sortie de git log avec séparateurs 0x1f / 0x1e.
func parseGitLog(out string) []GitCommit {
	records := strings.Split(out, "\x1e")
	commits := make([]GitCommit, 0, len(records))
	for _, rec := range records {
		rec = strings.Trim(rec, "\n\r")
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, "\x1f")
		if len(parts) < 4 {
			continue
		}
		commits = append(commits, GitCommit{
			Hash:    strings.TrimSpace(parts[0]),
			Author:  strings.TrimSpace(parts[1]),
			When:    strings.TrimSpace(parts[2]),
			Subject: strings.TrimSpace(parts[3]),
		})
	}
	return commits
}

// loadGitInfo interroge Git pour le dossier de travail donné.
func loadGitInfo(dir string) GitInfo {
	info := GitInfo{Dir: dir}
	if dir == "" {
		return info
	}
	if _, err := exec.LookPath("git"); err != nil {
		info.Err = err.Error()
		return info
	}
	root := findGitRoot(dir)
	if root == "" {
		return info
	}
	info.Repo = true
	info.Root = root
	out, err := runGit(root, "status", "--porcelain=v1", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		info.Err = err.Error()
		return info
	}
	st := parseGitStatus(out)
	info.Branch = st.Branch
	info.Upstream = st.Upstream
	info.Ahead = st.Ahead
	info.Behind = st.Behind
	info.Files = st.Files
	if logOut, err := runGit(root, "log", "-n", "40", "--pretty=format:%h%x1f%an%x1f%ar%x1f%s%x1e"); err == nil {
		info.Log = parseGitLog(logOut)
	}
	return info
}

func gitInit(dir string) error {
	_, err := runGit(dir, "init")
	return err
}

func gitStageAll(root string) error {
	_, err := runGit(root, "add", "-A")
	return err
}

func gitUnstageAll(root string) error {
	if _, err := runGit(root, "reset", "-q"); err == nil {
		return nil
	}
	// Dépôt sans commit : reset peut échouer, on retire l'index explicitement.
	_, err := runGit(root, "rm", "-r", "--cached", "--ignore-unmatch", "-q", ".")
	return err
}

func gitCommit(root, message string) error {
	if strings.TrimSpace(message) == "" {
		return errors.New("message de validation vide")
	}
	_, err := runGit(root, "commit", "-m", message)
	return err
}

func validateGitBranchName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("nom de branche vide")
	}
	if strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\r\n~^:?*[\\") || strings.Contains(name, "..") || strings.HasSuffix(name, ".lock") {
		return fmt.Errorf("nom de branche invalide : %q", name)
	}
	return nil
}

func gitCreateBranch(root, name string) error {
	name = strings.TrimSpace(name)
	if err := validateGitBranchName(name); err != nil {
		return err
	}
	_, err := runGit(root, "checkout", "-b", name)
	return err
}
