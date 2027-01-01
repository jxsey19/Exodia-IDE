package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// OnLibraryIndexReady, si défini, est appelé quand l'index est prêt.
// Il est appelé depuis une goroutine : il doit seulement poster un événement
// vers la boucle de l'interface, sans toucher directement à l'éditeur.
var OnLibraryIndexReady func()

// ---------- Fournisseur C / C++ ----------

type CProvider struct {
	mu   sync.Mutex
	dirs map[string][]string // langage -> dossiers d'en-têtes
	busy map[string]bool
}

func (p *CProvider) Name() string        { return "C/C++" }
func (p *CProvider) Languages() []string { return []string{"c", "cpp"} }

func (p *CProvider) DetectContext(ed *Editor, line string, lineStart, lineIdx int) *libraryContext {
	return detectCIncludeContext(line, lineStart)
}

// includeDirs ne bloque jamais : au premier appel, la recherche part en
// arrière-plan et la fonction renvoie nil.
func (p *CProvider) includeDirs(lang string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d, ok := p.dirs[lang]; ok {
		return d
	}
	if p.busy == nil {
		p.busy = map[string]bool{}
		p.dirs = map[string][]string{}
	}
	if !p.busy[lang] {
		p.busy[lang] = true
		go func() {
			d := compilerIncludeDirs(lang) // limité par des délais de 3 s
			p.mu.Lock()
			p.dirs[lang] = d
			p.busy[lang] = false
			p.mu.Unlock()
			if OnLibraryIndexReady != nil {
				OnLibraryIndexReady()
			}
		}()
	}
	return nil
}

// listHeaderLevel liste un seul niveau : les en-têtes et sous-dossiers de sub.
func listHeaderLevel(dirs []string, sub string, cpp bool) []string {
	seen := map[string]bool{}
	for _, root := range dirs {
		entries, err := os.ReadDir(filepath.Join(root, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			isDir := e.IsDir()
			// Liens symboliques, fréquents avec Nix.
			if e.Type()&os.ModeSymlink != 0 {
				st, err := os.Stat(filepath.Join(root, sub, name))
				if err != nil {
					continue
				}
				isDir = st.IsDir()
			}
			if isDir {
				seen[sub+name+"/"] = true
			} else if headerExtAllowed(name, cpp) {
				seen[sub+name] = true
			}
		}
	}
	return appendSortedSet(seen)
}

func (p *CProvider) GetEntries(ed *Editor, ctx *libraryContext) []libEntry {
	lang := ed.Language()
	cpp := lang == "cpp"
	popular := popularCHeaders
	if cpp {
		popular = popularCPPHeaders
	}

	// "sys/ty" -> on liste le dossier "sys/"
	sub := ctx.Prefix[:strings.LastIndex(ctx.Prefix, "/")+1]

	var entries []libEntry
	seen := map[string]bool{}
	add := func(labels []string, detail string) {
		for _, l := range labels {
			if seen[l] {
				continue
			}
			seen[l] = true
			entries = append(entries, libEntry{label: l, detail: detail, kind: 17, popular: popular[strings.ToLower(l)]})
		}
	}

	if ctx.Kind == "c-include-local" {
		var local []string
		if ed.path != "" {
			local = append(local, filepath.Dir(ed.path))
		}
		if root := completionProjectRoot(ed); root != "" {
			local = append(local, root, filepath.Join(root, "include"))
		}
		add(listHeaderLevel(local, sub, cpp), libDetailProject())
	}
	dirs := p.includeDirs(lang)
	if dirs == nil && sub == "" {
		// En attendant le compilateur : les en-têtes standard.
		add(appendSortedSet(popular), libDetailSys())
	}
	add(listHeaderLevel(dirs, sub, cpp), libDetailSys())
	return entries
}

// ---------- Fournisseur Go ----------

type GoProvider struct{}

func (p *GoProvider) Name() string        { return "Go" }
func (p *GoProvider) Languages() []string { return []string{"go"} }

func (p *GoProvider) DetectContext(ed *Editor, line string, lineStart, lineIdx int) *libraryContext {
	return detectGoImportContext(ed, line, lineStart, lineIdx)
}

func (p *GoProvider) GetEntries(ed *Editor, ctx *libraryContext) []libEntry {
	return libraryGoEntries(ed)
}
