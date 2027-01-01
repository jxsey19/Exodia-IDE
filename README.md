<p align="center"> <img src="src/assets/logo.png" alt="Exodia IDE Logo" width="128" /> </p>

<h1 align="center">Exodia IDE</h1>

<p align="center"> <em>Light as an editor, powerful as an IDE, free as your code.</em> </p>

**Exodia** is a lightweight Integrated Development Environment (IDE) written in **Go** with **SDL2**, built for a clean, fast Linux/NixOS workflow.

## Why Exodia?

I created **Exodia** to build the **perfect IDE** for my own workflow—something that does not force a trade-off between raw speed, keyboard-driven ergonomics, and real IDE tooling. Heavy Electron-based editors often feel bloated, while minimal terminal editors can require stitching together dozens of plugins just to get basic navigation, Git visibility, or language support. Exodia brings multi-tab editing, syntax highlighting, completion/LSP, an integrated terminal, and version control into one cohesive binary that feels native on Linux and NixOS.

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

* `docs/screenshots/files-overlay.png` — quick file search/list (*Fichiers - jose*)
* `docs/screenshots/problems.png` — *Problems* panel
* `docs/screenshots/version-git.png` — *Version* panel (Git initialization and tracking)
* `docs/screenshots/terminal-overlay.png` — active embedded terminal

*(Place your screenshots under `docs/screenshots/` using the filenames above, or adjust the paths to match your repository.)*

## Repository Contents

The project is organized around the `exodia` source tree in `src/` (which already includes a prebuilt binary alongside the Go sources):

* Core & editing: `buffer.go`, `editor.go`, `cli.go`, `main.go`, `logo.go`, `textcache.go`
* Languages, completion & LSP: `syntax.go`, `formatter.go`, `completion.go`, `completion_c.go`, `completion_library.go`, `lsp.go`, `lsp_installer.go`
* Navigation & Git: `file_tree.go`, `filepicker.go`, `git.go`, `git_ui.go`, `terminal.go`
* UI, themes & i18n: `ui_kit.go`, `theme.go`, `settings.go`, `i18n.go`, `translations.go`
* Dependencies & Nix: `go.mod`, `go.sum`, `shell.nix`
* Packaging & assets: `src/assets/logo.png`, `packaging/exodia.desktop`, `packaging/install-user.sh`, `packaging/README.md`, `hicolor` icons (16×16 to 512×512)
* Tests: `cli_test.go`, `completion_test.go`, `editor_test.go`, `formatter_test.go`, `helpers_test.go`, `i18n_test.go`, `language_ext_test.go`, `library_completion_test.go`, `lsp_installer_test.go`, `navigation_test.go`, `picker_test.go`, `support_test.go`, `syntax_test.go`, `terminal_test.go`, `version_git_test.go`

## Installation

### 1. Clone the Repository

```bash
git clone https://github.com/jxsey19/Exodia-IDE.git
cd Exodia-IDE
```

### 2. Install Using the Prebuilt Binary in `src/`

A prebuilt binary is already available inside `src/`, so you do not have to compile right away to install Exodia for your user account:

```bash
chmod +x packaging/install-user.sh
./packaging/install-user.sh
```

What `packaging/install-user.sh` handles:

* Copies the binary and user-level integration files.
* Installs the `.desktop` entry under `~/.local/share/applications/` and `hicolor` icons under `~/.local/share/icons/hicolor/`.

Ensure `~/.local/bin` is present in your `PATH` (if `exodia` is not found after installation):

```bash
echo "$PATH" | grep -q "$HOME/.local/bin" || echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc
source ~/.bashrc
```

Refresh desktop and icon caches if your launcher does not show Exodia immediately:

```bash
update-desktop-database ~/.local/share/applications 2>/dev/null || true
gtk-update-icon-cache -f -t ~/.local/share/icons/hicolor 2>/dev/null || true
```

Launch the IDE:

```bash
exodia
```

### 3. Optional: Rebuild from Source (NixOS / Nix)

If you want to recompile the binary inside the reproducible Nix environment before running the installer:

```bash
nix-shell --run "go build -o src/exodia ./src"
chmod +x packaging/install-user.sh
./packaging/install-user.sh
```

### 4. Optional: Rebuild from Source (Non-Nix Linux)

If you are not using Nix and want to rebuild from `src/`, install **Go**, **SDL2**, and **SDL2_ttf** (plus a C compiler and `pkg-config` if required by Cgo bindings):

* **Arch Linux:**

  ```bash
  sudo pacman -S go sdl2 sdl2_ttf base-devel
  ```
* **Debian / Ubuntu:**

  ```bash
  sudo apt update && sudo apt install -y golang-go libsdl2-dev libsdl2-ttf-dev build-essential pkg-config
  ```
* **Fedora:**

  ```bash
  sudo dnf install -y golang SDL2-devel SDL2_ttf-devel gcc pkg-config
  ```
* **Void Linux:**

  ```bash
  sudo xbps-install -S go SDL2-devel SDL2_ttf-devel base-devel pkg-config
  ```

Then rebuild and reinstall:

```bash
go build -o src/exodia ./src
chmod +x packaging/install-user.sh
./packaging/install-user.sh
```

### 5. Run Tests (Optional)

```bash
go test ./src/...
```

## License

No license is currently specified in this repository (all rights reserved by default).