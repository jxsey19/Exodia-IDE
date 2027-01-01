<p align="center">
  <img src="src/assets/logo.png" alt="Exodia IDE Logo" width="128" />
</p>

<h1 align="center">Exodia IDE</h1>

<p align="center">
  <em>Light as an editor, powerful as an IDE, free as your code.</em>
</p>

**Exodia** is a lightweight Integrated Development Environment (IDE) written in **Go** with **SDL2**, built for a clean, fast Linux/NixOS workflow[cite: 2, 7].

## Preview

| Welcome Screen | Go Editing & Terminal |
| :---: | :---: |
| ![Exodia Welcome](docs/screenshots/welcome.png) | ![Editor and Terminal](docs/screenshots/editor-terminal.png) |

| Language Picker | Folder Picker |
| :---: | :---: |
| ![Language Picker](docs/screenshots/language-picker.png) | ![Open Folder](docs/screenshots/open-folder.png) |

| Settings & LSP | Context Menu |
| :---: | :---: |
| ![Settings and LSP](docs/screenshots/settings-lsp.png) | ![Context Menu](docs/screenshots/context-menu.png) |

Additional views included in the screenshot set:
- `docs/screenshots/files-overlay.png` — quick file search/list (*Fichiers - jose*)
- `docs/screenshots/problems.png` — *Problems* panel
- `docs/screenshots/version-git.png` — *Version* panel (Git initialization and tracking)
- `docs/screenshots/terminal-overlay.png` — active embedded terminal[cite: 6, 7, 8, 9, 10, 11]

*(Place your screenshots under `docs/screenshots/` using the filenames above, or adjust the paths to match your repository.)*

## Archive Contents (`exodia-edited.zip`)

The archive contains **54 entries** (631,226 bytes uncompressed) organized around the `exodia/` package:
- Core & editing: `buffer.go`, `editor.go`, `cli.go`, `main.go`, `logo.go`, `textcache.go`
- Languages, completion & LSP: `syntax.go`, `formatter.go`, `completion.go`, `completion_c.go`, `completion_library.go`, `lsp.go`, `lsp_installer.go`
- Navigation & Git: `file_tree.go`, `filepicker.go`, `git.go`, `git_ui.go`, `terminal.go`
- UI, themes & i18n: `ui_kit.go`, `theme.go`, `settings.go`, `i18n.go`, `translations.go`
- Dependencies & Nix: `go.mod`, `go.sum`, `shell.nix`
- Packaging & assets: `assets/logo.png`, `packaging/exodia.desktop`, `packaging/install-user.sh`, `packaging/README.md`, `hicolor` icons (16×16 to 512×512)
- Tests: `cli_test.go`, `completion_test.go`, `editor_test.go`, `formatter_test.go`, `helpers_test.go`, `i18n_test.go`, `language_ext_test.go`, `library_completion_test.go`, `lsp_installer_test.go`, `navigation_test.go`, `picker_test.go`, `support_test.go`, `syntax_test.go`, `terminal_test.go`, `version_git_test.go`[cite: 2]

## Quick Start & Installation

After extracting `exodia-edited.zip`, enter the `exodia` directory, build the binary inside `nix-shell` (or directly with Go and SDL2/SDL2_ttf installed on your system), run `packaging/install-user.sh` to install the desktop entry, icons, and user-level binary access, and launch `exodia`; you can also verify the suite with `go test ./...`[cite: 2]:

```bash
unzip exodia-edited.zip && cd exodia && nix-shell --run "go build -o exodia ." && chmod +x packaging/install-user.sh && ./packaging/install-user.sh && exodia
