# Intégration au menu d'applications Linux

Le dossier `packaging/` contient l'entrée Freedesktop `.desktop`, les tailles
d'icône PNG et un installateur utilisateur.

Depuis le dossier `src/` :

```bash
./packaging/install-user.sh
```

L'installateur utilise le binaire `./exodia` déjà présent dans ce dossier.
Il installe le binaire dans `~/.local/bin`, l'entrée dans
`~/.local/share/applications` et les icônes dans
`~/.local/share/icons/hicolor`.

Assure-toi que `~/.local/bin` est dans le `PATH`.
