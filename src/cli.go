package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	exodiaVersion   = "1.0"
	exodiaCopyright = "Copyright © 2027 Exodia"
)

func exodiaVersionLine() string {
	return "Exodia " + exodiaVersion + " — " + exodiaCopyright
}

type CLIOptions struct {
	Help       bool
	Version    bool
	OpenPaths  []string
	Line       int
	LSPList    bool
	LSPInstall []string
	LSPRemove  []string
	VSIXSource string
	VSIXLang   string
	VSIXServer string
	VSIXArgs   []string
}

func splitCommaList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseCLI(args []string) (CLIOptions, error) {
	var opts CLIOptions
	positionalOnly := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if positionalOnly {
			opts.OpenPaths = append(opts.OpenPaths, a)
			continue
		}
		if a == "--" {
			positionalOnly = true
			continue
		}
		if a == "-" {
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			key := a
			val := ""
			hasEq := false
			if eq := strings.Index(a, "="); eq > 0 {
				key = a[:eq]
				val = a[eq+1:]
				hasEq = true
			}
			takeVal := func() (string, bool) {
				if hasEq {
					return val, true
				}
				if i+1 < len(args) {
					i++
					return args[i], true
				}
				return "", false
			}
			switch key {
			case "-h", "--help":
				opts.Help = true
			case "-v", "--version":
				opts.Version = true
			case "-f", "--file", "--open":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : chemin manquant", key)
				}
				opts.OpenPaths = append(opts.OpenPaths, v)
			case "-d", "--folder", "--dir", "--directory":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : dossier manquant", key)
				}
				opts.OpenPaths = append(opts.OpenPaths, v)
			case "-l", "--line":
				v, ok := takeVal()
				if !ok {
					return opts, fmt.Errorf("option %s : numéro de ligne manquant", key)
				}
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 {
					return opts, fmt.Errorf("option %s : numéro de ligne invalide %q", key, v)
				}
				opts.Line = n
			case "--lsp-list":
				opts.LSPList = true
			case "--lsp-install", "--install-lsp":
				if hasEq {
					opts.LSPInstall = append(opts.LSPInstall, splitCommaList(val)...)
					break
				}
				added := 0
				for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					parts := splitCommaList(args[i])
					opts.LSPInstall = append(opts.LSPInstall, parts...)
					added += len(parts)
				}
				if added == 0 {
					return opts, fmt.Errorf("option %s : langage(s) manquant(s)", key)
				}
			case "--lsp-install-vsix", "--install-vsix", "--vsix":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : fichier, URL ou publisher.extension manquant", key)
				}
				opts.VSIXSource = v
			case "--lang", "--language":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : langage manquant", key)
				}
				opts.VSIXLang = v
			case "--server":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : chemin du serveur manquant", key)
				}
				opts.VSIXServer = v
			case "--server-arg":
				v, ok := takeVal()
				if !ok {
					return opts, fmt.Errorf("option %s : argument manquant", key)
				}
				opts.VSIXArgs = append(opts.VSIXArgs, v)
			case "--lsp-remove", "--remove-lsp":
				v, ok := takeVal()
				if !ok || v == "" {
					return opts, fmt.Errorf("option %s : langage manquant", key)
				}
				opts.LSPRemove = append(opts.LSPRemove, splitCommaList(v)...)
			default:
				return opts, fmt.Errorf("option inconnue : %s", key)
			}
			continue
		}
		opts.OpenPaths = append(opts.OpenPaths, a)
	}
	return opts, nil
}

func printCLIUsage(w io.Writer) {
	fmt.Fprintf(w, "Exodia %s — IDE léger pour le code\n\n", exodiaVersion)
	fmt.Fprint(w, `

Utilisation :
  exodia [options] [fichier|dossier...]
  exodia .                              ouvrir le dossier courant
  exodia main.go                        ouvrir un fichier
  exodia --file main.go --line 42       ouvrir un fichier à la ligne 42
  exodia --folder ~/projet              ouvrir un dossier de travail

Options :
  -h, --help                            afficher cette aide
  -v, --version                         afficher la version
  -f, --file, --open <chemin>           ouvrir un fichier (répétable)
  -d, --folder, --dir <dossier>         ouvrir un dossier (répétable)
  -l, --line <n>                        positionner le curseur à la ligne n
  --lsp-list                            lister les serveurs LSP et leur état
  --lsp-install <lang...>|all           installer un ou plusieurs serveurs LSP
  --lsp-install-vsix <source>           installer depuis un .vsix, une URL ou
                                        publisher.extension[@version] (Open VSX /
                                        VS Code Marketplace)
      --lang <langage>                  forcer le langage du serveur installé
      --server <chemin>                 chemin relatif du serveur dans le VSIX
      --server-arg <argument>           argument supplémentaire (répétable)
  --lsp-remove <lang...>                retirer un serveur LSP personnalisé

Langages LSP installables : go, rust, c, cpp, python, js, ts, bash, lua, java,
zig, ruby, dart, gleam (ou "all"). Les VSIX installés sont enregistrés dans :
  `+lspConfigPath()+`
`)
	fmt.Fprintln(w, "\n"+exodiaCopyright)
}

func printLSPList(w io.Writer) {
	reloadCustomLSPServers()
	statuses := lspManager.StatusSnapshot()
	fmt.Fprintf(w, "%-13s %-12s %-28s %s\n", "LANGAGE", "ÉTAT", "COMMANDE", "DÉTAILS")
	for _, st := range statuses {
		state := "absent"
		switch {
		case st.Running:
			state = fmt.Sprintf("actif:%d", st.PID)
		case st.Installed:
			state = "installé"
		case st.Busy:
			state = "en cours"
		}
		cmd := strings.TrimSpace(st.Command + " " + strings.Join(st.Args, " "))
		details := st.ResolvedPath
		if details == "" {
			details = st.Error
		}
		if details == "" && !st.Installed {
			details = "—"
		}
		fmt.Fprintf(w, "%-13s %-12s %-28s %s\n", st.Language, state, cmd, details)
	}
}

// handleCLI traite les arguments de ligne de commande.
// Retourne les options (pour le lancement graphique), handled=true si le
// programme doit quitter immédiatement, et le code de sortie.
func handleCLI(args []string, stdout, stderr io.Writer) (CLIOptions, bool, int) {
	opts, err := parseCLI(args)
	if err != nil {
		fmt.Fprintln(stderr, "Erreur :", err)
		fmt.Fprintln(stderr, "Utilisez « exodia --help » pour voir les options.")
		return opts, true, 2
	}
	if opts.Help {
		printCLIUsage(stdout)
		return opts, true, 0
	}
	if opts.Version {
		fmt.Fprintln(stdout, "Exodia", exodiaVersion)
		fmt.Fprintln(stdout, exodiaCopyright)
		return opts, true, 0
	}
	hasAction := len(opts.LSPRemove) > 0 || len(opts.LSPInstall) > 0 || opts.VSIXSource != ""
	if !hasAction && !opts.LSPList && (opts.VSIXLang != "" || opts.VSIXServer != "" || len(opts.VSIXArgs) > 0) {
		fmt.Fprintln(stderr, "Erreur : --lang/--server/--server-arg nécessitent --lsp-install-vsix")
		return opts, true, 2
	}
	if len(opts.LSPRemove) > 0 {
		for _, lang := range opts.LSPRemove {
			if err := removeCustomLSP(lang); err != nil {
				fmt.Fprintf(stderr, "Erreur (%s) : %v\n", lang, err)
				return opts, true, 1
			}
			fmt.Fprintf(stdout, "Serveur LSP retiré pour : %s\n", lang)
		}
	}
	if opts.VSIXSource != "" {
		err := InstallVSIX(VSIXInstallOptions{
			Source:     opts.VSIXSource,
			Language:   opts.VSIXLang,
			ServerPath: opts.VSIXServer,
			ServerArgs: opts.VSIXArgs,
			Out:        stdout,
		})
		if err != nil {
			fmt.Fprintln(stderr, "Erreur VSIX :", err)
			return opts, true, 1
		}
	}
	if len(opts.LSPInstall) > 0 {
		if err := RunLSPInstaller(opts.LSPInstall); err != nil {
			fmt.Fprintln(stderr, err)
			return opts, true, 1
		}
	}
	if opts.LSPList {
		printLSPList(stdout)
		return opts, true, 0
	}
	if hasAction {
		return opts, true, 0
	}
	return opts, false, 0
}

// openPathsFromCLI ouvre les chemins fournis au lancement de l'application.
// Un argument de la forme chemin:ligne (ex. main.go:42) positionne le curseur.
// Les fichiers sont ouverts avant les dossiers pour éviter qu'un dossier ouvert
// en premier ne crée un onglet vide en plus des fichiers demandés.
func openPathsFromCLI(s *AppState, opts CLIOptions) {
	var files, dirs []string
	fileLines := make(map[string]int)
	lineToGoto := 0
	for _, p := range opts.OpenPaths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		path := p
		line := 0
		if _, err := os.Stat(expandPath(p)); err != nil {
			if base, l, ok := splitPathLine(p); ok {
				path, line = base, l
			}
		}
		if st, err := os.Stat(expandPath(path)); err == nil && st.IsDir() {
			dirs = append(dirs, path)
			continue
		}
		files = append(files, path)
		if line > 0 {
			fileLines[path] = line
		}
	}
	for _, path := range files {
		s.openPath(path)
		if line := fileLines[path]; line > 0 {
			lineToGoto = line
		}
	}
	for _, path := range dirs {
		s.openPath(path)
	}
	if lineToGoto == 0 {
		lineToGoto = opts.Line
	}
	if lineToGoto > 0 && len(s.tabs) > 0 && s.currentTab >= 0 && s.currentTab < len(s.tabs) {
		ed := s.tabs[s.currentTab].editor
		ed.GotoLine(lineToGoto)
	}
}

// splitPathLine découpe « chemin:ligne » (le dernier segment après ':' doit
// être un nombre positif).
func splitPathLine(arg string) (string, int, bool) {
	idx := strings.LastIndex(arg, ":")
	if idx <= 0 || idx == len(arg)-1 {
		return "", 0, false
	}
	n, err := strconv.Atoi(arg[idx+1:])
	if err != nil || n < 1 {
		return "", 0, false
	}
	return arg[:idx], n, true
}
