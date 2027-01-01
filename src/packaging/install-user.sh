#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$ROOT/exodia"
DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
BIN_HOME="$HOME/.local/bin"
ICON_ROOT="$DATA_HOME/icons/hicolor"
APP_DIR="$DATA_HOME/applications"

if [[ ! -x "$BIN" ]]; then
  echo "Erreur : binaire Exodia introuvable ou non exécutable : $BIN" >&2
  echo "Place le binaire compilé nommé 'exodia' à la racine du projet." >&2
  exit 1
fi

mkdir -p "$BIN_HOME" "$APP_DIR"
install -m755 "$BIN" "$BIN_HOME/exodia"
cp "$ROOT/packaging/exodia.desktop" "$APP_DIR/exodia.desktop"

for size in 16 24 32 48 64 128 256 512; do
  src="$ROOT/packaging/icons/hicolor/${size}x${size}/apps/exodia.png"
  dst="$ICON_ROOT/${size}x${size}/apps/exodia.png"
  mkdir -p "$(dirname "$dst")"
  install -m644 "$src" "$dst"
done

# Permet au menu d'applications de trouver immédiatement l'entrée et l'icône.
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APP_DIR" || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -f -t "$ICON_ROOT" >/dev/null 2>&1 || true
fi

echo "Exodia installé pour l'utilisateur."
echo "Vérifie que $BIN_HOME est dans PATH, puis cherche 'Exodia' dans le menu."
