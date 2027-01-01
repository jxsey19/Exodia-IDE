<p align="center">
  <img src="assets/logo.png" alt="Exodia IDE Logo" width="128" />
</p>

<h1 align="center">Exodia IDE</h1>

<p align="center">
  <em>Léger comme un éditeur, puissant comme un IDE, libre comme ton code.</em>
</p>

**Exodia** est un environnement de développement intégré (IDE) écrit en **Go** avec **SDL2**, pensé pour un workflow Linux/NixOS sobre et rapide[cite: 2, 7, 13].

## Aperçu

| Écran d'accueil | Édition Go & Terminal |
| :---: | :---: |
| ![Accueil Exodia](docs/screenshots/welcome.png) | ![Éditeur et terminal](docs/screenshots/editor-terminal.png) |

| Sélecteur de langage | Explorateur de dossiers |
| :---: | :---: |
| ![Sélecteur de langage](docs/screenshots/language-picker.png) | ![Ouvrir un dossier](docs/screenshots/open-folder.png) |

| Paramètres & LSP | Menu contextuel |
| :---: | :---: |
| ![Paramètres et LSP](docs/screenshots/settings-lsp.png) | ![Menu contextuel](docs/screenshots/context-menu.png)[cite: 6, 7, 8, 12, 13, 15] |

Autres vues incluses dans le dossier de captures :
- `docs/screenshots/files-overlay.png` — recherche/liste rapide des fichiers (*Fichiers - jose*)[cite: 10]
- `docs/screenshots/problems.png` — panneau *Problèmes*[cite: 9]
- `docs/screenshots/version-git.png` — panneau *Version* (initialisation et suivi Git)[cite: 11]
- `docs/screenshots/terminal-overlay.png` — terminal intégré actif[cite: 13]

*(Place tes captures d'écran dans `docs/screenshots/` avec les noms ci-dessus, ou adapte les chemins selon ton dépôt.)*

## Contenu de l'archive (`exodia-edited.zip`)

L'archive contient **54 entrées** (631 226 octets non compressés) organisées autour du paquet `exodia/` :
- Cœur & édition : `buffer.go`, `editor.go`, `cli.go`, `main.go`, `logo.go`, `textcache.go`
- Langages, complétion & LSP : `syntax.go`, `formatter.go`, `completion.go`, `completion_c.go`, `completion_library.go`, `lsp.go`, `lsp_installer.go`
- Navigation & Git : `file_tree.go`, `filepicker.go`, `git.go`, `git_ui.go`, `terminal.go`
- UI, thèmes & i18n : `ui_kit.go`, `theme.go`, `settings.go`, `i18n.go`, `translations.go`
- Dépendances & Nix : `go.mod`, `go.sum`, `shell.nix`
- Packaging & assets : `assets/logo.png`, `packaging/exodia.desktop`, `packaging/install-user.sh`, `packaging/README.md`, icônes `hicolor` (16×16 à 512×512)
- Tests : `cli_test.go`, `completion_test.go`, `editor_test.go`, `formatter_test.go`, `helpers_test.go`, `i18n_test.go`, `language_ext_test.go`, `library_completion_test.go`, `lsp_installer_test.go`, `navigation_test.go`, `picker_test.go`, `support_test.go`, `syntax_test.go`, `terminal_test.go`, `version_git_test.go`[cite: 2]

## Démarrage rapide & installation

Après extraction de `exodia-edited.zip`, place-toi dans le dossier `exodia`, compile le binaire dans l'environnement `nix-shell` (ou avec Go et les dépendances SDL2/SDL2_ttf déjà installées sur ton système), exécute le script `packaging/install-user.sh` pour installer l'entrée bureau, les icônes et l'accès utilisateur, puis lance `exodia` ; tu peux aussi vérifier l'ensemble avec `go test ./...`[cite: 2] :

```bash
unzip exodia-edited.zip && cd exodia && nix-shell --run "go build -o exodia ." && chmod +x packaging/install-user.sh && ./packaging/install-user.sh && exodia
