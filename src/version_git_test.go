package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestVersionAndCopyright(t *testing.T) {
	if exodiaVersion != "1.0" {
		t.Fatalf("version = %q, want 1.0", exodiaVersion)
	}
	if !strings.Contains(exodiaCopyright, "Copyright") || !strings.Contains(exodiaCopyright, "©") {
		t.Fatalf("copyright inattendu : %q", exodiaCopyright)
	}

	var out, errOut bytes.Buffer
	_, handled, code := handleCLI([]string{"--version"}, &out, &errOut)
	if !handled || code != 0 {
		t.Fatalf("--version : handled=%v code=%d err=%q", handled, code, errOut.String())
	}
	ver := out.String()
	if !strings.Contains(ver, "Exodia 1.0") {
		t.Fatalf("sortie --version sans version 1.0 : %q", ver)
	}
	if !strings.Contains(ver, exodiaCopyright) {
		t.Fatalf("sortie --version sans copyright : %q", ver)
	}

	out.Reset()
	errOut.Reset()
	_, handled, code = handleCLI([]string{"--help"}, &out, &errOut)
	if !handled || code != 0 {
		t.Fatalf("--help : handled=%v code=%d err=%q", handled, code, errOut.String())
	}
	help := out.String()
	if !strings.Contains(help, "1.0") || !strings.Contains(help, exodiaCopyright) {
		t.Fatalf("aide sans version/copyright : %q", help)
	}
}

func TestParseGitStatusPorcelainNUL(t *testing.T) {
	out := "## main...origin/main [ahead 2, behind 1]\x00" +
		"?? nouveau.txt\x00" +
		" M modifie.go\x00" +
		"M  indexe.go\x00" +
		"R  nouveau.go\x00ancien.go\x00" +
		"UU conflit.go\x00"
	st := parseGitStatus(out)
	if st.Branch != "main" || st.Upstream != "origin/main" || st.Ahead != 2 || st.Behind != 1 {
		t.Fatalf("branche/upstream inattendu : %+v", st)
	}
	if len(st.Files) != 5 {
		t.Fatalf("fichiers = %d (%+v)", len(st.Files), st.Files)
	}
	if f := st.Files[0]; !f.Untracked() || f.Path != "nouveau.txt" || f.Badge() != "??" {
		t.Fatalf("fichier non suivi inattendu : %+v", f)
	}
	if f := st.Files[1]; f.Staged() || !f.Unstaged() || f.Badge() != "M" {
		t.Fatalf("fichier modifié inattendu : %+v", f)
	}
	if f := st.Files[2]; !f.Staged() || f.Unstaged() || f.Badge() != "M" {
		t.Fatalf("fichier indexé inattendu : %+v", f)
	}
	if f := st.Files[3]; f.Path != "nouveau.go" || f.OrigPath != "ancien.go" || !f.Staged() {
		t.Fatalf("renommage inattendu : %+v", f)
	}
	if f := st.Files[4]; !f.Conflict() || f.Badge() != "!" {
		t.Fatalf("conflit inattendu : %+v", f)
	}

	// En-tête de dépôt sans commit.
	st = parseGitStatus("## No commits yet on master\x00A  a.go\x00")
	if st.Branch != "master" || len(st.Files) != 1 || !st.Files[0].Staged() {
		t.Fatalf("dépôt initial inattendu : %+v", st)
	}
}

func TestParseGitLog(t *testing.T) {
	out := "abc123\x1fAlice\x1f2 hours ago\x1fInitial commit\x1e" +
		"def456\x1fBob\x1fyesterday\x1fFix bug\x1e"
	commits := parseGitLog(out)
	if len(commits) != 2 {
		t.Fatalf("commits = %d", len(commits))
	}
	if commits[0].Hash != "abc123" || commits[0].Author != "Alice" || commits[0].Subject != "Initial commit" {
		t.Fatalf("commit 0 inattendu : %+v", commits[0])
	}
	if commits[1].Subject != "Fix bug" {
		t.Fatalf("commit 1 inattendu : %+v", commits[1])
	}
}

func TestValidateGitBranchName(t *testing.T) {
	for _, name := range []string{"feature/x", "fix-1", "main"} {
		if err := validateGitBranchName(name); err != nil {
			t.Errorf("branche %q refusée : %v", name, err)
		}
	}
	for _, name := range []string{"", "-bad", "a b", "a..b", "x.lock", "a~b", "a^b"} {
		if err := validateGitBranchName(name); err == nil {
			t.Errorf("branche invalide %q acceptée", name)
		}
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponible")
	}
}

func TestGitWorkflowIntegration(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	if err := gitInit(dir); err != nil {
		t.Fatalf("git init : %v", err)
	}
	if _, err := runGit(dir, "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "config", "user.name", "Test Exodia"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("bonjour\n"), 0644); err != nil {
		t.Fatal(err)
	}

	info := loadGitInfo(dir)
	if !info.Repo || info.Root != dir {
		t.Fatalf("dépôt non détecté : %+v", info)
	}
	if len(info.Files) != 1 || !info.Files[0].Untracked() || info.Files[0].Path != "a.txt" {
		t.Fatalf("statut initial inattendu : %+v", info.Files)
	}
	if info.StagedCount() != 0 {
		t.Fatalf("index initial non vide : %+v", info.Files)
	}

	if err := gitStageAll(dir); err != nil {
		t.Fatalf("stage : %v", err)
	}
	info = loadGitInfo(dir)
	if info.StagedCount() != 1 {
		t.Fatalf("fichier non indexé : %+v", info.Files)
	}
	if err := gitCommit(dir, "initial"); err != nil {
		t.Fatalf("commit : %v", err)
	}
	info = loadGitInfo(dir)
	if len(info.Files) != 0 {
		t.Fatalf("statut après commit non propre : %+v", info.Files)
	}
	if len(info.Log) != 1 || info.Log[0].Subject != "initial" {
		t.Fatalf("journal après commit inattendu : %+v", info.Log)
	}

	// Deuxième fichier : indexation puis désindexation.
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("nouveau\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := gitStageAll(dir); err != nil {
		t.Fatal(err)
	}
	info = loadGitInfo(dir)
	if info.StagedCount() != 1 {
		t.Fatalf("b.txt non indexé : %+v", info.Files)
	}
	if err := gitUnstageAll(dir); err != nil {
		t.Fatalf("unstage : %v", err)
	}
	info = loadGitInfo(dir)
	if info.StagedCount() != 0 {
		t.Fatalf("index non vidé : %+v", info.Files)
	}
	if len(info.Files) != 1 || !info.Files[0].Untracked() {
		t.Fatalf("b.txt devrait être non suivi : %+v", info.Files)
	}

	if err := gitCommit(dir, ""); err == nil {
		t.Fatal("commit avec message vide doit échouer")
	}
	if err := gitCreateBranch(dir, "feature/test"); err != nil {
		t.Fatalf("création branche : %v", err)
	}
	info = loadGitInfo(dir)
	if info.Branch != "feature/test" {
		t.Fatalf("branche active = %q", info.Branch)
	}

	// Dépôt absent.
	if other := t.TempDir(); loadGitInfo(other).Repo {
		t.Fatal("un dossier hors dépôt ne doit pas être détecté comme dépôt")
	}
}

func TestGitPanelActionOpensPromptAndCommit(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	if err := gitInit(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "config", "user.name", "Test Exodia"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := gitStageAll(dir); err != nil {
		t.Fatal(err)
	}

	s := &AppState{
		gitInfo:    GitInfo{Root: dir, Repo: true},
		gitRects:   []sdl.Rect{{X: 0, Y: 0, W: 40, H: 20}},
		gitActions: []string{"git_commit"},
		gitPaths:   []string{""},
	}
	if !s.handleGitPanelClick(5, 5) {
		t.Fatal("clic sur Valider non pris en charge")
	}
	if s.inputMode != "git_commit" {
		t.Fatalf("mode de saisie = %q", s.inputMode)
	}
	s.finishGitCommit("message de test")
	if s.confirm != nil {
		t.Fatalf("erreur inattendue lors du commit : %+v", s.confirm)
	}
	info := loadGitInfo(dir)
	if len(info.Log) != 1 || info.Log[0].Subject != "message de test" {
		t.Fatalf("commit absent : %+v", info.Log)
	}
}
