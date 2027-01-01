package main

// Complétion des bibliothèques dans les lignes d'import.
// Les fournisseurs C/C++ et Go sont dans completion_c.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type libraryContext struct {
	Kind       string
	Start      int
	Prefix     string
	PrefixText string
	Suffix     string
}

func (c *libraryContext) insertText(ed *Editor, label string) string {
	ins := c.PrefixText + label
	// Pas de fermeture après un dossier (sys/) ni si elle est déjà présente.
	if c.Suffix != "" && !strings.HasSuffix(label, "/") {
		var next byte
		if ed != nil {
			next = ed.CharAtCursor()
		}
		if next != c.Suffix[0] {
			ins += c.Suffix
		}
	}
	return ins
}

type libEntry struct {
	label   string
	detail  string
	kind    int
	popular bool
}

type LibraryProvider interface {
	Name() string
	Languages() []string
	DetectContext(ed *Editor, line string, lineStart, lineIdx int) *libraryContext
	GetEntries(ed *Editor, ctx *libraryContext) []libEntry
}

func libDetailStd() string     { return tr("bibliothèque standard", "standard library") }
func libDetailLib() string     { return tr("bibliothèque", "library") }
func libDetailSys() string     { return tr("en-tête système", "system header") }
func libDetailProject() string { return tr("projet", "project") }

// ---------- Cache ----------

type libCacheEntry struct {
	items []string
	at    time.Time
	busy  bool
}

var (
	libCacheMu sync.Mutex
	libCache   = map[string]*libCacheEntry{}
)

const libCacheTTL = 45 * time.Second

// cachedLibStrings sert aux lectures rapides de fichiers (synchrone).
func cachedLibStrings(key string, fn func() []string) []string {
	libCacheMu.Lock()
	if e := libCache[key]; e != nil && time.Since(e.at) < libCacheTTL {
		defer libCacheMu.Unlock()
		return e.items
	}
	libCacheMu.Unlock()
	items := fn()
	libCacheMu.Lock()
	libCache[key] = &libCacheEntry{items: items, at: time.Now()}
	libCacheMu.Unlock()
	return items
}

// asyncLibStrings sert aux recherches lentes : elle ne bloque jamais et
// renvoie la liste de secours en attendant le résultat.
func asyncLibStrings(key string, fallback []string, fn func() []string) []string {
	libCacheMu.Lock()
	defer libCacheMu.Unlock()
	e := libCache[key]
	if e == nil {
		e = &libCacheEntry{items: fallback}
		libCache[key] = e
	}
	if !e.busy && time.Since(e.at) >= 10*libCacheTTL {
		e.busy = true
		go func() {
			items := fn()
			libCacheMu.Lock()
			e.items, e.at, e.busy = items, time.Now(), false
			libCacheMu.Unlock()
			if OnLibraryIndexReady != nil {
				OnLibraryIndexReady()
			}
		}()
	}
	return e.items
}

func toolOutput(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func appendSortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// ---------- Détection du contexte ----------

var (
	reCInclude = regexp.MustCompile(`^\s*#\s*include\s+([<"])([^>"]*)$`)
	reGoSingle = regexp.MustCompile(`^\s*import\s+(?:[\w.]+\s+)?"([^"]*)$`)
	reGoBlock  = regexp.MustCompile(`^\s*(?:[\w.]+\s+)?"([^"]*)$`)
	reGoBare   = regexp.MustCompile(`^\s*import\s+([^\s"()` + "`" + `]*)$`)
	rePython   = regexp.MustCompile(`^\s*(?:from\s+|import\s+(?:[\w. ]+,\s*)*)([\w.]*)$`)
	reJS       = regexp.MustCompile(`(?:(?:^|[^\w$])(?:import|from|require)\s*|(?:require|require\.resolve|import)\s*\(\s*)["']([^"']*)$`)
	reRustUse  = regexp.MustCompile(`^\s*(?:pub\s+)?use\s+([\w:]*)$`)
	reRustExt  = regexp.MustCompile(`^\s*extern\s+crate\s+(\w*)$`)
	reDart     = regexp.MustCompile(`^\s*(?:import|export|part(?:\s+of)?)\s+["']([^"']*)$`)
	reRuby     = regexp.MustCompile(`(?:^|\W)(?:require|require_relative|load)\s*\(?\s*["']([^"']*)$`)
	reLua      = regexp.MustCompile(`(?:^|\W)require\s*\(?\s*["']([^"']*)$`)
	reZig      = regexp.MustCompile(`@import\s*\(\s*"([^"]*)$`)
	reGleam    = regexp.MustCompile(`^\s*import\s+([\w/]*)$`)
	reJava     = regexp.MustCompile(`^\s*import\s+(?:static\s+)?([\w.*]*)$`)
	reDotted   = regexp.MustCompile(`^\s*import\s+([\w.*]*)$`)
	reCSharp   = regexp.MustCompile(`^\s*using\s+([\w.]*)$`)
	rePHP      = regexp.MustCompile(`^\s*use\s+([\w\\]*)$`)
)

// matchContext : le dernier groupe de re est le préfixe tapé.
func matchContext(re *regexp.Regexp, kind, line string, lineStart int, suffix string) *libraryContext {
	m := re.FindStringSubmatchIndex(line)
	if m == nil {
		return nil
	}
	start := m[len(m)-2]
	return &libraryContext{Kind: kind, Start: lineStart + start, Prefix: line[start:], Suffix: suffix}
}

// quotedContext ferme avec le même guillemet que celui qui a été ouvert.
func quotedContext(re *regexp.Regexp, kind, line string, lineStart int) *libraryContext {
	c := matchContext(re, kind, line, lineStart, "")
	if c != nil {
		at := c.Start - lineStart
		c.Suffix = line[at-1 : at]
	}
	return c
}

func detectCIncludeContext(line string, lineStart int) *libraryContext {
	m := reCInclude.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	kind, closer := "c-include-sys", ">"
	if m[1] == `"` {
		kind, closer = "c-include-local", `"`
	}
	return matchContext(reCInclude, kind, line, lineStart, closer)
}

func inGoImportBlock(ed *Editor, lineStart int) bool {
	if lineStart <= 0 {
		return false
	}
	in := false
	for _, l := range strings.Split(string(ed.buffer.GetRange(0, lineStart)), "\n") {
		s := strings.TrimSpace(l)
		if in {
			in = !strings.HasPrefix(s, ")")
		} else if rest, ok := strings.CutPrefix(s, "import"); ok {
			rest = strings.TrimSpace(rest)
			in = strings.HasPrefix(rest, "(") && !strings.Contains(rest, ")")
		}
	}
	return in
}

func detectGoImportContext(ed *Editor, line string, lineStart, lineIdx int) *libraryContext {
	if c := matchContext(reGoSingle, "go-import", line, lineStart, `"`); c != nil {
		return c
	}
	if inGoImportBlock(ed, lineStart) {
		return matchContext(reGoBlock, "go-import", line, lineStart, `"`)
	}
	c := matchContext(reGoBare, "go-import-bare", line, lineStart, `"`)
	if c != nil {
		c.PrefixText = `"`
	}
	return c
}

// ---------- Registre ----------

type funcProvider struct {
	name    string
	langs   []string
	detect  func(line string, lineStart int) *libraryContext
	entries func(ed *Editor, ctx *libraryContext) []libEntry
}

func (p *funcProvider) Name() string        { return p.name }
func (p *funcProvider) Languages() []string { return p.langs }
func (p *funcProvider) DetectContext(_ *Editor, line string, lineStart, _ int) *libraryContext {
	return p.detect(line, lineStart)
}
func (p *funcProvider) GetEntries(ed *Editor, ctx *libraryContext) []libEntry {
	return p.entries(ed, ctx)
}

var libraryProviders []LibraryProvider

// RegisterProvider doit être appelée avant le démarrage de l'interface.
func RegisterProvider(p LibraryProvider) { libraryProviders = append(libraryProviders, p) }

func findProvider(lang string) LibraryProvider {
	for _, p := range libraryProviders {
		for _, l := range p.Languages() {
			if l == lang {
				return p
			}
		}
	}
	return nil
}

func completionLibraryContext(ed *Editor) *libraryContext {
	if ed == nil || len(ed.lineStarts) == 0 {
		return nil
	}
	p := findProvider(ed.Language())
	if p == nil {
		return nil
	}
	idx := ed.lineIndexAt(ed.cursor)
	if idx < 0 || idx >= len(ed.lineStarts) {
		return nil
	}
	start := ed.lineStarts[idx]
	if start > ed.cursor {
		return nil
	}
	return p.DetectContext(ed, string(ed.buffer.GetRange(start, ed.cursor-start)), start, idx)
}

func completionLibraryItems(ed *Editor, ctx *libraryContext) []LSPCompletionItem {
	if ed == nil || ctx == nil {
		return nil
	}
	p := findProvider(ed.Language())
	if p == nil {
		return nil
	}
	return buildLibraryItems(ed, ctx, p.GetEntries(ed, ctx))
}

func buildLibraryItems(ed *Editor, ctx *libraryContext, entries []libEntry) []LSPCompletionItem {
	items := make([]LSPCompletionItem, 0, len(entries))
	seen := map[string]bool{}
	for _, e := range entries {
		if e.label == "" || seen[e.label] {
			continue
		}
		seen[e.label] = true
		kind, order := e.kind, "1"
		if kind == 0 {
			kind = 9 // Module
		}
		if e.popular {
			order = "0"
		}
		items = append(items, LSPCompletionItem{
			Label:      e.label,
			Kind:       kind,
			Detail:     e.detail,
			InsertText: ctx.insertText(ed, e.label),
			SortText:   order + e.label,
		})
	}
	return items
}

// ---------- Projet ----------

func completionProjectRoot(ed *Editor) string {
	start := ""
	if ed != nil && ed.path != "" {
		start = filepath.Dir(ed.path)
	} else if wd, err := os.Getwd(); err == nil {
		start = wd
	}
	if start == "" {
		return ""
	}
	dir := start
	for i := 0; i < 12; i++ {
		for _, m := range strings.Fields(".git go.mod Cargo.toml package.json pubspec.yaml gleam.toml composer.json pyproject.toml setup.py") {
			if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return start
}

// walkSources appelle visit pour chaque fichier portant l'extension ext.
func walkSources(root, ext string, visit func(rel string)) {
	count := 0
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		name := d.Name()
		if d.IsDir() {
			skip := strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata" || name == "target"
			if rel != "." && (skip || strings.Count(rel, string(os.PathSeparator)) >= 4) {
				return filepath.SkipDir
			}
			return nil
		}
		if count++; count > 5000 {
			return filepath.SkipAll
		}
		if strings.HasSuffix(name, ext) {
			visit(filepath.ToSlash(rel))
		}
		return nil
	})
}

func toEntries(labels []string, detail string, popular map[string]bool) []libEntry {
	out := make([]libEntry, 0, len(labels))
	for _, l := range labels {
		out = append(out, libEntry{label: l, detail: detail, popular: popular[l]})
	}
	return out
}

// ---------- C / C++ ----------

var popularCHeaders = wordSet(`stdio.h stdlib.h string.h stdint.h stdbool.h stddef.h math.h time.h ctype.h errno.h
	limits.h assert.h signal.h unistd.h fcntl.h sys/types.h sys/stat.h sys/socket.h netinet/in.h arpa/inet.h
	pthread.h dirent.h stdarg.h inttypes.h float.h locale.h setjmp.h wchar.h complex.h`)

var popularCPPHeaders = wordSet(`iostream vector string algorithm map unordered_map set unordered_set memory functional
	utility optional variant array deque queue stack list tuple cmath cstdio cstdlib cstring fstream sstream iomanip
	chrono thread mutex atomic filesystem regex random numeric limits iterator type_traits stdexcept exception
	bitset string_view span ranges`)

func headerExtAllowed(name string, cpp bool) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".h", ".hpp", ".hh", ".hxx", ".inc", ".inl", ".ipp", ".tcc", ".def":
		return true
	case "":
		return cpp
	}
	return false
}

func compilerIncludeDirs(lang string) []string {
	compilers, x := []string{"gcc", "cc", "clang"}, "-xc"
	envs := []string{"CPATH", "C_INCLUDE_PATH"}
	if lang == "cpp" {
		compilers, x = []string{"g++", "c++", "clang++"}, "-xc++"
		envs = []string{"CPATH", "CPLUS_INCLUDE_PATH"}
	}
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		d = strings.TrimSpace(d)
		if st, err := os.Stat(d); d != "" && !seen[d] && err == nil && st.IsDir() {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	for _, name := range compilers {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, name, "-E", "-Wp,-v", x, os.DevNull)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		var out bytes.Buffer
		cmd.Stderr = &out
		_ = cmd.Run()
		cancel()
		in := false
		for _, l := range strings.Split(out.String(), "\n") {
			switch {
			case strings.Contains(l, "search starts here:"):
				in = true
			case strings.Contains(l, "End of search list."):
				in = false
			case in:
				add(l)
			}
		}
		if len(dirs) > 0 {
			break
		}
	}
	for _, e := range envs {
		for _, d := range filepath.SplitList(os.Getenv(e)) {
			add(d)
		}
	}
	// Repli seulement : évite de mêler les en-têtes de l'hôte à ceux de Nix.
	if len(dirs) == 0 {
		add("/usr/local/include")
		add("/usr/include")
		add("/run/current-system/sw/include")
	}
	return dirs
}

// ---------- Go ----------

var staticGoPackages = strings.Fields(`bufio bytes compress/gzip container/list context crypto crypto/aes crypto/cipher
	crypto/hmac crypto/rand crypto/sha256 crypto/tls database/sql embed encoding/base64 encoding/binary encoding/csv
	encoding/hex encoding/json encoding/xml errors flag fmt go/ast go/format go/parser go/token hash html
	html/template image io io/fs log log/slog maps math math/big math/rand mime net net/http net/netip net/smtp
	net/url os os/exec os/signal os/user path path/filepath reflect regexp runtime slices sort strconv strings sync
	sync/atomic testing text/template time unicode unicode/utf8 unsafe`)

var popularGoPackages = wordSet(`fmt os strings strconv errors io bytes bufio time math sort context net/http
	encoding/json path/filepath sync flag log regexp os/exec net/url crypto/rand`)

func goStdlibPackages() []string {
	return asyncLibStrings("go-std", staticGoPackages, func() []string {
		set := map[string]bool{}
		for _, p := range staticGoPackages {
			set[p] = true
		}
		for _, p := range strings.Fields(toolOutput("go", "list", "std")) {
			if !strings.Contains(p, "internal") && !strings.HasPrefix(p, "vendor/") {
				set[p] = true
			}
		}
		return appendSortedSet(set)
	})
}

func goModFile(root string) (module string, requires []string) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(l), "require "))
		if len(f) >= 2 && f[0] == "module" {
			module = strings.Trim(f[1], `"`)
		} else if len(f) >= 2 && strings.Contains(f[0], ".") && strings.HasPrefix(f[1], "v") {
			requires = append(requires, f[0])
		}
	}
	return
}

func libraryGoEntries(ed *Editor) []libEntry {
	entries := toEntries(goStdlibPackages(), libDetailStd(), popularGoPackages)
	root := completionProjectRoot(ed)
	module, requires := goModFile(root)
	// Sous-paquets des dépendances (ex. go-sdl2/sdl), fournis par go list.
	deps := asyncLibStrings("go-deps:"+root, requires, func() []string {
		set := map[string]bool{}
		for _, m := range requires {
			set[m] = true
			for _, p := range strings.Fields(toolOutput("go", "list", "-C", root, m+"/...")) {
				set[p] = true
			}
		}
		return appendSortedSet(set)
	})
	entries = append(entries, toEntries(deps, libDetailLib(), nil)...)
	if module == "" {
		return entries
	}
	local := cachedLibStrings("go-local:"+root, func() []string {
		set := map[string]bool{}
		walkSources(root, ".go", func(rel string) {
			if !strings.HasSuffix(rel, "_test.go") {
				set[pathJoinModule(module, filepath.ToSlash(filepath.Dir(rel)))] = true
			}
		})
		return appendSortedSet(set)
	})
	return append(entries, toEntries(local, libDetailProject(), nil)...)
}

func pathJoinModule(module, dir string) string {
	if dir == "." {
		return module
	}
	return module + "/" + dir
}

// ---------- Python ----------

var staticPythonModules = strings.Fields(`abc argparse array asyncio base64 bisect builtins calendar collections
	contextlib copy csv ctypes dataclasses datetime decimal difflib email enum errno fractions functools gc getpass
	glob gzip hashlib heapq html http importlib inspect io ipaddress itertools json logging math multiprocessing
	operator os pathlib pickle platform pprint queue random re secrets shutil signal socket sqlite3 ssl statistics
	string struct subprocess sys tempfile textwrap threading time timeit traceback types typing unittest urllib
	uuid venv warnings weakref xml zipfile zlib`)

var popularPython = wordSet(`os sys re json math random time datetime collections itertools functools pathlib
	subprocess threading typing dataclasses asyncio csv argparse logging`)

func pythonModules() []string {
	return asyncLibStrings("python", staticPythonModules, func() []string {
		set := map[string]bool{}
		for _, m := range staticPythonModules {
			set[m] = true
		}
		const script = `import pkgutil; print("\n".join(m.name for m in pkgutil.iter_modules() if not m.name.startswith("_")))`
		out := toolOutput("python3", "-c", script)
		if out == "" {
			out = toolOutput("python", "-c", script)
		}
		for _, m := range strings.Fields(out) {
			set[m] = true
		}
		return appendSortedSet(set)
	})
}

// ---------- JavaScript / TypeScript ----------

var nodeBuiltins = strings.Fields(`assert async_hooks buffer child_process cluster console constants crypto dgram
	diagnostics_channel dns domain events fs fs/promises http http2 https inspector module net os path path/posix
	path/win32 perf_hooks process punycode querystring readline repl stream stream/promises string_decoder sys test
	timers timers/promises tls trace_events tty url util v8 vm wasi worker_threads zlib`)

var popularNode = wordSet(`fs path http https os crypto child_process url util events stream buffer net process`)

func nodeModulesPackages(root string) []string {
	return cachedLibStrings("node:"+root, func() []string {
		set := map[string]bool{}
		nm := filepath.Join(root, "node_modules")
		entries, _ := os.ReadDir(nm)
		for _, e := range entries {
			name := e.Name()
			switch {
			case strings.HasPrefix(name, "."):
			case strings.HasPrefix(name, "@"):
				subs, _ := os.ReadDir(filepath.Join(nm, name))
				for _, s := range subs {
					set[name+"/"+s.Name()] = true
				}
			default:
				set[name] = true
			}
		}
		var pkg struct {
			Dependencies, DevDependencies, PeerDependencies map[string]string
		}
		if data, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil && json.Unmarshal(data, &pkg) == nil {
			for _, m := range []map[string]string{pkg.Dependencies, pkg.DevDependencies, pkg.PeerDependencies} {
				for name := range m {
					set[name] = true
				}
			}
		}
		return appendSortedSet(set)
	})
}

func jsEntries(ed *Editor, _ *libraryContext) []libEntry {
	entries := toEntries(nodeBuiltins, libDetailStd(), popularNode)
	for _, b := range nodeBuiltins {
		entries = append(entries, libEntry{label: "node:" + b, detail: libDetailStd()})
	}
	pkgs := nodeModulesPackages(completionProjectRoot(ed))
	return append(entries, toEntries(pkgs, tr("paquet npm", "npm package"), nil)...)
}

// ---------- Rust ----------

var rustStd = strings.Fields(`any array ascii borrow boxed cell char clone cmp collections convert default env error
	f32 f64 ffi fmt fs future hash hint io iter marker mem net num ops option os panic path pin prelude primitive
	process ptr rc result slice str string sync task thread time vec`)

var popularRustStd = wordSet(`collections env fs io path process fmt mem option result string vec sync thread time`)

func cargoCrates(root string) []string {
	return cachedLibStrings("cargo:"+root, func() []string {
		set := wordSet("std core alloc proc_macro test")
		data, _ := os.ReadFile(filepath.Join(root, "Cargo.toml"))
		section := ""
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "[") {
				section = strings.Trim(line, "[] ")
				if _, dep, ok := strings.Cut(section, "dependencies."); ok {
					set[strings.ReplaceAll(dep, "-", "_")] = true
				}
				continue
			}
			if name, _, ok := strings.Cut(line, "="); ok && strings.HasSuffix(section, "dependencies") && !strings.HasPrefix(line, "#") {
				name, _, _ = strings.Cut(strings.TrimSpace(name), ".")
				set[strings.ReplaceAll(name, "-", "_")] = true
			}
		}
		return appendSortedSet(set)
	})
}

func detectRust(line string, lineStart int) *libraryContext {
	if c := matchContext(reRustExt, "rust-crate", line, lineStart, ""); c != nil {
		return c
	}
	c := matchContext(reRustUse, "rust-crate", line, lineStart, "")
	if c == nil {
		return nil
	}
	if i := strings.LastIndex(c.Prefix, "::"); i >= 0 {
		switch c.Prefix[:i] {
		case "std", "core", "alloc":
			c.Kind, c.Start, c.Prefix = "rust-std", c.Start+i+2, c.Prefix[i+2:]
		default:
			return nil
		}
	}
	return c
}

// ---------- Autres langages ----------

var javaCatalog = strings.Fields(`java.lang.String java.lang.Object java.lang.System java.lang.Math java.lang.Integer
	java.lang.Long java.lang.Double java.lang.Boolean java.lang.Character java.lang.StringBuilder java.lang.Thread
	java.lang.Runnable java.lang.Exception java.lang.RuntimeException java.util.* java.util.List java.util.ArrayList
	java.util.LinkedList java.util.Map java.util.HashMap java.util.LinkedHashMap java.util.TreeMap java.util.Set
	java.util.HashSet java.util.TreeSet java.util.Queue java.util.Deque java.util.ArrayDeque java.util.Collections
	java.util.Arrays java.util.Objects java.util.Optional java.util.Scanner java.util.Random java.util.UUID
	java.util.Comparator java.util.Iterator java.util.stream.* java.util.stream.Stream java.util.stream.Collectors
	java.util.concurrent.* java.util.concurrent.ConcurrentHashMap java.util.concurrent.ExecutorService
	java.util.concurrent.Executors java.util.regex.Pattern java.util.regex.Matcher java.io.* java.io.File
	java.io.IOException java.io.BufferedReader java.io.BufferedWriter java.io.FileReader java.io.FileWriter
	java.io.InputStream java.io.OutputStream java.nio.file.* java.nio.file.Files java.nio.file.Path
	java.nio.file.Paths java.net.* java.net.URI java.net.Socket java.net.http.HttpClient java.net.http.HttpRequest
	java.net.http.HttpResponse java.time.* java.time.LocalDate java.time.LocalDateTime java.time.Duration
	java.time.Instant java.math.BigDecimal java.math.BigInteger java.sql.Connection java.sql.DriverManager
	java.sql.ResultSet javax.swing.* javax.swing.JFrame javax.swing.JPanel javax.swing.JButton`)

var popularJava = wordSet(`java.util.List java.util.ArrayList java.util.Map java.util.HashMap java.util.Scanner java.io.File`)

var kotlinCatalog = append(strings.Fields(`kotlin.* kotlin.collections.* kotlin.io.* kotlin.math.* kotlin.text.*
	kotlin.sequences.* kotlin.ranges.* kotlin.system.* kotlin.concurrent.* kotlin.reflect.* kotlin.time.*
	kotlinx.coroutines.* kotlinx.coroutines.flow.*`), javaCatalog...)

var csharpCatalog = strings.Fields(`System System.Collections System.Collections.Generic System.Collections.Concurrent
	System.IO System.Linq System.Text System.Text.Json System.Text.RegularExpressions System.Threading
	System.Threading.Tasks System.Net System.Net.Http System.Net.Sockets System.Diagnostics System.Reflection
	System.Runtime.InteropServices System.Security.Cryptography System.Globalization System.Numerics System.Data
	System.Xml System.Xml.Linq System.Drawing System.Windows.Forms System.Buffers System.ComponentModel
	System.IO.Compression System.Timers`)

var swiftCatalog = strings.Fields(`Swift Foundation FoundationNetworking Dispatch Glibc Darwin Combine SwiftUI UIKit
	AppKit CoreData CoreGraphics CoreLocation CoreFoundation CoreImage CoreML ARKit SceneKit SpriteKit Metal MapKit
	WebKit AVFoundation Network Security CryptoKit Accelerate XCTest OSLog WidgetKit StoreKit UserNotifications
	Photos Vision Observation SwiftData Testing`)

var phpCatalog = strings.Fields(`DateTime DateTimeImmutable DateInterval DateTimeZone Exception RuntimeException
	InvalidArgumentException LogicException PDO PDOException ArrayObject ArrayIterator SplFileInfo SplFileObject
	DirectoryIterator JsonSerializable JsonException Closure Generator Iterator Traversable Countable Stringable
	Throwable stdClass ReflectionClass SimpleXMLElement DOMDocument ZipArchive Random\Randomizer Fiber WeakMap`)

var rubyCatalog = strings.Fields(`abbrev base64 benchmark bigdecimal cgi csv date debug delegate digest digest/sha2
	erb etc fileutils find forwardable io/console ipaddr json logger monitor net/http net/https net/smtp observer
	open-uri open3 openssl optparse ostruct pathname pp psych pty readline rexml/document ripper securerandom set
	shellwords singleton socket stringio strscan tempfile time timeout tmpdir tsort uri yaml zlib`)

var popularRuby = wordSet(`json yaml fileutils pathname time date set net/http uri logger csv`)

var dartCatalog = strings.Fields(`dart:async dart:collection dart:convert dart:core dart:developer dart:ffi dart:html
	dart:indexed_db dart:io dart:isolate dart:js_interop dart:math dart:typed_data dart:ui dart:web_gl dart:svg`)

var gleamCatalog = strings.Fields(`gleam/bit_array gleam/bool gleam/bytes_tree gleam/dict gleam/dynamic gleam/float
	gleam/function gleam/int gleam/io gleam/list gleam/option gleam/order gleam/pair gleam/result gleam/set
	gleam/string gleam/string_tree gleam/uri`)

func dartEntries(ed *Editor, _ *libraryContext) []libEntry {
	entries := toEntries(dartCatalog, libDetailStd(), wordSet("dart:io dart:async dart:math dart:convert"))
	root := completionProjectRoot(ed)
	pkgs := cachedLibStrings("dart:"+root, func() []string {
		var cfg struct{ Packages []struct{ Name string } }
		data, err := os.ReadFile(filepath.Join(root, ".dart_tool", "package_config.json"))
		if err != nil || json.Unmarshal(data, &cfg) != nil {
			return nil
		}
		var out []string
		for _, p := range cfg.Packages {
			out = append(out, "package:"+p.Name+"/")
		}
		return out
	})
	return append(entries, toEntries(pkgs, libDetailProject(), nil)...)
}

// projectModules liste les fichiers sources du projet sous forme de modules.
func projectModules(ed *Editor, sub, ext, sep string) []libEntry {
	root := completionProjectRoot(ed)
	if root == "" {
		return nil
	}
	mods := cachedLibStrings("modules:"+ext+":"+root, func() []string {
		var out []string
		walkSources(filepath.Join(root, sub), ext, func(rel string) {
			out = append(out, strings.ReplaceAll(strings.TrimSuffix(rel, ext), "/", sep))
		})
		return out
	})
	return toEntries(mods, libDetailProject(), nil)
}

func catalog(name string, langs string, re *regexp.Regexp, list []string, popular map[string]bool, suffix string) *funcProvider {
	return &funcProvider{name, []string{langs},
		func(l string, s int) *libraryContext { return matchContext(re, langs+"-import", l, s, suffix) },
		func(*Editor, *libraryContext) []libEntry { return toEntries(list, libDetailStd(), popular) }}
}

func init() {
	RegisterProvider(&CProvider{})
	RegisterProvider(&GoProvider{})
	RegisterProvider(&funcProvider{"Python", []string{"python"},
		func(l string, s int) *libraryContext { return matchContext(rePython, "python-module", l, s, "") },
		func(*Editor, *libraryContext) []libEntry {
			return toEntries(pythonModules(), libDetailLib(), popularPython)
		}})
	RegisterProvider(&funcProvider{"JavaScript/TypeScript", []string{"js", "ts"},
		func(l string, s int) *libraryContext { return quotedContext(reJS, "js-module", l, s) },
		jsEntries})
	RegisterProvider(&funcProvider{"Rust", []string{"rust"}, detectRust,
		func(ed *Editor, ctx *libraryContext) []libEntry {
			if ctx.Kind == "rust-std" {
				return toEntries(rustStd, libDetailStd(), popularRustStd)
			}
			return toEntries(cargoCrates(completionProjectRoot(ed)), libDetailProject(), wordSet("std core alloc"))
		}})
	RegisterProvider(catalog("Java", "java", reJava, javaCatalog, popularJava, ";"))
	RegisterProvider(catalog("Kotlin", "kotlin", reDotted, kotlinCatalog, popularJava, ""))
	RegisterProvider(catalog("C#", "csharp", reCSharp, csharpCatalog, nil, ";"))
	RegisterProvider(catalog("Swift", "swift", reDotted, swiftCatalog, nil, ""))
	RegisterProvider(catalog("PHP", "php", rePHP, phpCatalog, nil, ";"))
	RegisterProvider(&funcProvider{"Dart", []string{"dart"},
		func(l string, s int) *libraryContext { return quotedContext(reDart, "dart-import", l, s) },
		dartEntries})
	RegisterProvider(&funcProvider{"Gleam", []string{"gleam"},
		func(l string, s int) *libraryContext { return matchContext(reGleam, "gleam-import", l, s, "") },
		func(ed *Editor, _ *libraryContext) []libEntry {
			return append(toEntries(gleamCatalog, libDetailStd(), nil), projectModules(ed, "src", ".gleam", "/")...)
		}})
	RegisterProvider(&funcProvider{"Ruby", []string{"ruby"},
		func(l string, s int) *libraryContext { return quotedContext(reRuby, "ruby-require", l, s) },
		func(*Editor, *libraryContext) []libEntry { return toEntries(rubyCatalog, libDetailStd(), popularRuby) }})
	RegisterProvider(&funcProvider{"Lua", []string{"lua"},
		func(l string, s int) *libraryContext { return quotedContext(reLua, "lua-require", l, s) },
		func(ed *Editor, _ *libraryContext) []libEntry {
			std := strings.Fields("math string table io os package coroutine utf8 debug")
			return append(toEntries(std, libDetailStd(), nil), projectModules(ed, "", ".lua", ".")...)
		}})
	RegisterProvider(&funcProvider{"Zig", []string{"zig"},
		func(l string, s int) *libraryContext { return quotedContext(reZig, "zig-import", l, s) },
		func(ed *Editor, _ *libraryContext) []libEntry {
			out := toEntries([]string{"std", "builtin", "root"}, libDetailStd(), nil)
			root := completionProjectRoot(ed)
			files := cachedLibStrings("zig:"+root, func() []string {
				var f []string
				walkSources(root, ".zig", func(rel string) { f = append(f, rel) })
				return f
			})
			return append(out, toEntries(files, libDetailProject(), nil)...)
		}})
}
