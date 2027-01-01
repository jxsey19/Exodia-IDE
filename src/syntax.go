package main

import (
	"path/filepath"
	"strings"
)

type TokenKind int

const (
	TokDefault TokenKind = iota
	TokKeyword
	TokString
	TokComment
	TokNumber
	TokType
)

type Token struct {
	Start int
	Len   int
	Kind  TokenKind
}

// LineState transporte l'état multi-lignes (commentaire bloc / chaîne multi-ligne)
// d'une ligne à la suivante.
type LineState struct {
	InBlock bool
	InMulti string
}

type LangDef struct {
	ID             string
	Name           string
	Exts           []string
	Files          []string
	Keywords       map[string]bool
	LineComments   []string
	BlockStart     string
	BlockEnd       string
	Quotes         string
	MultiStrings   []string
	CaseFold       bool
	HashDirective  bool
	HeuristicTypes bool
}

func kw(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

var languageOrder = []string{
	"go", "python", "js", "ts", "c", "cpp", "csharp", "java", "kotlin", "swift",
	"dart", "gleam", "rust", "zig", "ruby", "php", "lua", "shell", "sql", "html",
	"css", "json", "yaml", "toml", "xml", "markdown", "dockerfile", "makefile",
	"text",
}

var languageByID = map[string]*LangDef{}

var languageDefs = []*LangDef{
	{
		ID: "go", Name: "Go", Exts: []string{".go"},
		Keywords: kw("break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough",
			"for", "func", "go", "goto", "if", "import", "interface", "map", "package", "range", "return",
			"select", "struct", "switch", "type", "var", "true", "false", "nil", "iota"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{"`"}, HeuristicTypes: true,
	},
	{
		ID: "python", Name: "Python", Exts: []string{".py", ".pyw", ".pyi"},
		Keywords: kw("and", "as", "assert", "async", "await", "break", "class", "continue", "def", "del",
			"elif", "else", "except", "False", "finally", "for", "from", "global", "if", "import", "in",
			"is", "lambda", "None", "nonlocal", "not", "or", "pass", "raise", "return", "True", "try",
			"while", "with", "yield", "match", "case", "self"),
		LineComments: []string{"#"}, Quotes: "\"'", MultiStrings: []string{`"""`, `'''`},
		HeuristicTypes: true,
	},
	{
		ID: "js", Name: "JavaScript", Exts: []string{".js", ".jsx", ".mjs", ".cjs"},
		Keywords: kw("async", "await", "break", "case", "catch", "class", "const", "continue", "debugger",
			"default", "delete", "do", "else", "export", "extends", "finally", "for", "from", "function",
			"if", "import", "in", "instanceof", "let", "new", "null", "of", "return", "static", "super",
			"switch", "this", "throw", "true", "false", "try", "typeof", "undefined", "var", "void",
			"while", "yield"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{"`"}, HeuristicTypes: true,
	},
	{
		ID: "ts", Name: "TypeScript", Exts: []string{".ts", ".tsx", ".mts", ".cts"},
		Keywords: kw("abstract", "any", "as", "async", "await", "boolean", "break", "case", "catch", "class",
			"const", "continue", "declare", "default", "delete", "do", "else", "enum", "export", "extends",
			"false", "finally", "for", "from", "function", "get", "if", "implements", "import", "in",
			"instanceof", "interface", "is", "keyof", "let", "namespace", "never", "new", "null", "number",
			"of", "private", "protected", "public", "readonly", "return", "set", "static", "string", "super",
			"switch", "symbol", "this", "throw", "true", "try", "type", "typeof", "undefined", "unknown",
			"var", "void", "while", "yield"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{"`"}, HeuristicTypes: true,
	},
	{
		ID: "c", Name: "C", Exts: []string{".c", ".h"},
		Keywords: kw("auto", "break", "case", "char", "const", "continue", "default", "do", "double", "else",
			"enum", "extern", "float", "for", "goto", "if", "inline", "int", "long", "register", "restrict",
			"return", "short", "signed", "sizeof", "static", "struct", "switch", "typedef", "union",
			"unsigned", "void", "volatile", "while", "bool", "true", "false", "NULL", "size_t", "uint8_t",
			"uint16_t", "uint32_t", "uint64_t", "int8_t", "int16_t", "int32_t", "int64_t"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", HashDirective: true, HeuristicTypes: true,
	},
	{
		ID: "cpp", Name: "C++", Exts: []string{".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx"},
		Keywords: kw("alignas", "alignof", "auto", "bool", "break", "case", "catch", "char", "class",
			"const", "constexpr", "continue", "decltype", "default", "delete", "do", "double", "else",
			"enum", "explicit", "extern", "false", "float", "for", "friend", "if", "inline", "int",
			"long", "mutable", "namespace", "new", "noexcept", "nullptr", "operator", "private",
			"protected", "public", "return", "short", "signed", "sizeof", "static", "struct", "switch",
			"template", "this", "throw", "true", "try", "typedef", "typename", "union", "unsigned",
			"using", "virtual", "void", "volatile", "while", "std", "string", "vector", "size_t"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", HashDirective: true, HeuristicTypes: true,
	},
	{
		ID: "csharp", Name: "C#", Exts: []string{".cs"},
		Keywords: kw("abstract", "as", "async", "await", "base", "bool", "break", "byte", "case", "catch",
			"char", "checked", "class", "const", "continue", "decimal", "default", "delegate", "do",
			"double", "else", "enum", "event", "explicit", "extern", "false", "finally", "fixed", "float",
			"for", "foreach", "get", "goto", "if", "implicit", "in", "int", "interface", "internal", "is",
			"lock", "long", "namespace", "new", "null", "object", "operator", "out", "override", "params",
			"private", "protected", "public", "readonly", "ref", "return", "sbyte", "sealed", "set",
			"short", "sizeof", "static", "string", "struct", "switch", "this", "throw", "true", "try",
			"typeof", "uint", "ulong", "unchecked", "unsafe", "ushort", "using", "var", "virtual", "void",
			"volatile", "while"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", HeuristicTypes: true,
	},
	{
		ID: "java", Name: "Java", Exts: []string{".java"},
		Keywords: kw("abstract", "assert", "boolean", "break", "byte", "case", "catch", "char", "class",
			"const", "continue", "default", "do", "double", "else", "enum", "extends", "false", "final",
			"finally", "float", "for", "goto", "if", "implements", "import", "instanceof", "int",
			"interface", "long", "native", "new", "null", "package", "private", "protected", "public",
			"return", "short", "static", "strictfp", "super", "switch", "synchronized", "this", "throw",
			"throws", "transient", "true", "try", "void", "volatile", "while", "var", "record", "sealed"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{`"""`}, HeuristicTypes: true,
	},
	{
		ID: "kotlin", Name: "Kotlin", Exts: []string{".kt", ".kts"},
		Keywords: kw("abstract", "actual", "as", "break", "by", "catch", "class", "companion", "const",
			"constructor", "continue", "data", "do", "else", "enum", "expect", "false", "final", "finally",
			"for", "fun", "if", "import", "in", "init", "interface", "internal", "is", "lateinit", "null",
			"object", "open", "operator", "out", "override", "package", "private", "protected", "public",
			"return", "sealed", "super", "suspend", "this", "throw", "true", "try", "typealias", "val",
			"var", "when", "while", "yield"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{`"""`}, HeuristicTypes: true,
	},
	{
		ID: "swift", Name: "Swift", Exts: []string{".swift"},
		Keywords: kw("associatedtype", "as", "break", "case", "catch", "class", "continue", "default", "defer",
			"deinit", "do", "else", "enum", "extension", "fallthrough", "false", "fileprivate", "for",
			"func", "guard", "if", "import", "in", "init", "inout", "internal", "is", "let", "nil", "open",
			"operator", "private", "protocol", "public", "repeat", "rethrows", "return", "self", "static",
			"struct", "subscript", "super", "switch", "throw", "throws", "true", "try", "typealias",
			"var", "where", "while"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{`"""`}, HeuristicTypes: true,
	},
	{
		ID: "dart", Name: "Dart", Exts: []string{".dart"},
		Keywords: kw("abstract", "as", "assert", "async", "await", "base", "break", "case", "catch",
			"class", "const", "continue", "covariant", "default", "deferred", "do", "dynamic", "else",
			"enum", "export", "extends", "extension", "external", "factory", "false", "final", "finally",
			"for", "get", "hide", "if", "implements", "import", "in", "interface", "is", "late", "library",
			"mixin", "new", "null", "on", "operator", "part", "required", "rethrow", "return", "sealed",
			"set", "show", "static", "super", "switch", "sync", "this", "throw", "true", "try", "typedef",
			"var", "void", "when", "while", "with", "yield", "int", "double", "num", "bool", "String",
			"List", "Map", "Set", "Future", "Stream", "Object", "Iterable"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", MultiStrings: []string{`"""`, `'''`}, HeuristicTypes: true,
	},
	{
		ID: "gleam", Name: "Gleam", Exts: []string{".gleam"},
		Keywords: kw("as", "assert", "auto", "case", "const", "delegate", "derive", "echo", "else",
			"fn", "if", "implement", "import", "let", "macro", "opaque", "panic", "pub", "test",
			"todo", "type", "use"),
		LineComments: []string{"//"}, Quotes: "\"", HeuristicTypes: true,
	},
	{
		ID: "rust", Name: "Rust", Exts: []string{".rs"},
		Keywords: kw("as", "async", "await", "break", "const", "continue", "crate", "dyn", "else", "enum",
			"extern", "false", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod", "move",
			"mut", "pub", "ref", "return", "self", "Self", "static", "struct", "super", "trait", "true",
			"type", "unsafe", "use", "where", "while", "i8", "i16", "i32", "i64", "i128", "isize", "u8",
			"u16", "u32", "u64", "u128", "usize", "f32", "f64", "bool", "char", "str", "String", "Vec",
			"Option", "Result", "Some", "None", "Ok", "Err"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", HeuristicTypes: true,
	},
	{
		ID: "zig", Name: "Zig", Exts: []string{".zig", ".zon"},
		Keywords: kw("align", "allowzero", "and", "anyframe", "anytype", "asm", "async", "await", "break",
			"callconv", "catch", "comptime", "const", "continue", "defer", "else", "enum", "errdefer",
			"error", "export", "extern", "false", "fn", "for", "if", "inline", "linksection", "noalias",
			"noinline", "nosuspend", "null", "opaque", "or", "orelse", "packed", "pub", "resume",
			"return", "struct", "suspend", "switch", "test", "threadlocal", "true", "try", "union",
			"unreachable", "usingnamespace", "var", "volatile", "while", "undefined"),
		LineComments: []string{"//"}, Quotes: "\"'", HeuristicTypes: true,
	},
	{
		ID: "ruby", Name: "Ruby", Exts: []string{".rb", ".rake", ".gemspec"},
		Keywords: kw("alias", "and", "begin", "break", "case", "class", "def", "defined?", "do", "else",
			"elsif", "end", "ensure", "false", "for", "if", "in", "module", "next", "nil", "not", "or",
			"redo", "rescue", "retry", "return", "self", "super", "then", "true", "undef", "unless",
			"until", "when", "while", "yield", "require"),
		LineComments: []string{"#"}, Quotes: "\"'", MultiStrings: []string{"`"}, HeuristicTypes: true,
	},
	{
		ID: "php", Name: "PHP", Exts: []string{".php"},
		Keywords: kw("abstract", "and", "array", "as", "break", "callable", "case", "catch", "class", "clone",
			"const", "continue", "declare", "default", "do", "echo", "else", "elseif", "empty", "enddeclare",
			"endfor", "endforeach", "endif", "endswitch", "endwhile", "eval", "exit", "extends", "final",
			"finally", "fn", "for", "foreach", "function", "global", "goto", "if", "implements", "include",
			"include_once", "instanceof", "interface", "isset", "list", "match", "namespace", "new", "or",
			"print", "private", "protected", "public", "require", "require_once", "return", "static",
			"switch", "throw", "trait", "true", "false", "null", "try", "unset", "use", "var", "while",
			"xor", "yield"),
		LineComments: []string{"//", "#"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "\"'", HeuristicTypes: true,
	},
	{
		ID: "lua", Name: "Lua", Exts: []string{".lua"},
		Keywords: kw("and", "break", "do", "else", "elseif", "end", "false", "for", "function", "goto",
			"if", "in", "local", "nil", "not", "or", "repeat", "return", "then", "true", "until", "while"),
		LineComments: []string{"--"}, BlockStart: "--[[", BlockEnd: "]]",
		Quotes: "\"'", HeuristicTypes: false,
	},
	{
		ID: "shell", Name: "Shell", Exts: []string{".sh", ".bash", ".zsh", ".fish", ".ksh"},
		Keywords: kw("if", "then", "else", "elif", "fi", "for", "while", "until", "do", "done", "case",
			"esac", "in", "function", "select", "time", "return", "exit", "break", "continue", "local",
			"export", "readonly", "declare", "unset", "echo", "cd", "read", "source", "set", "true",
			"false"),
		LineComments: []string{"#"}, Quotes: "\"'", MultiStrings: []string{"`"}, HeuristicTypes: false,
	},
	{
		ID: "sql", Name: "SQL", Exts: []string{".sql"},
		Keywords: kw("select", "from", "where", "insert", "into", "values", "update", "set", "delete",
			"create", "table", "drop", "alter", "add", "column", "index", "view", "join", "inner", "left",
			"right", "outer", "on", "as", "and", "or", "not", "null", "is", "in", "like", "between",
			"order", "by", "group", "having", "limit", "offset", "distinct", "union", "all", "case", "when",
			"then", "else", "end", "primary", "key", "foreign", "references", "default", "unique", "check",
			"constraint", "begin", "commit", "rollback", "transaction"),
		LineComments: []string{"--"}, BlockStart: "/*", BlockEnd: "*/",
		Quotes: "'\"", CaseFold: true, HeuristicTypes: false,
	},
	{
		ID: "html", Name: "HTML", Exts: []string{".html", ".htm", ".xhtml"},
		BlockStart: "<!--", BlockEnd: "-->", Quotes: "\"'", CaseFold: true,
	},
	{
		ID: "css", Name: "CSS", Exts: []string{".css", ".scss", ".less"},
		Keywords:   kw("important", "media", "import", "keyframes", "font-face", "supports", "root", "from", "to"),
		BlockStart: "/*", BlockEnd: "*/", Quotes: "\"'", CaseFold: true, HeuristicTypes: false,
	},
	{
		ID: "json", Name: "JSON", Exts: []string{".json", ".jsonc"},
		Keywords:     kw("true", "false", "null"),
		LineComments: []string{"//"}, BlockStart: "/*", BlockEnd: "*/", Quotes: "\"",
	},
	{
		ID: "yaml", Name: "YAML", Exts: []string{".yaml", ".yml"},
		Keywords:     kw("true", "false", "null", "yes", "no", "on", "off", "~"),
		LineComments: []string{"#"}, Quotes: "\"'", CaseFold: true, HeuristicTypes: false,
	},
	{
		ID: "toml", Name: "TOML", Exts: []string{".toml"},
		Keywords:     kw("true", "false"),
		LineComments: []string{"#"}, Quotes: "\"'", MultiStrings: []string{`"""`, `'''`}, HeuristicTypes: false,
	},
	{
		ID: "xml", Name: "XML", Exts: []string{".xml", ".xsd", ".xsl", ".svg", ".ui"},
		BlockStart: "<!--", BlockEnd: "-->", Quotes: "\"'", CaseFold: true,
	},
	{
		ID: "markdown", Name: "Markdown", Exts: []string{".md", ".markdown", ".mdown"},
		Quotes: "`", HeuristicTypes: false,
	},
	{
		ID: "dockerfile", Name: "Dockerfile", Files: []string{"dockerfile", "containerfile"},
		Exts: []string{".dockerfile"},
		Keywords: kw("FROM", "RUN", "CMD", "LABEL", "EXPOSE", "ENV", "ADD", "COPY", "ENTRYPOINT", "VOLUME",
			"USER", "WORKDIR", "ARG", "ONBUILD", "STOPSIGNAL", "HEALTHCHECK", "SHELL", "AS"),
		LineComments: []string{"#"}, Quotes: "\"'", CaseFold: true, HeuristicTypes: false,
	},
	{
		ID: "makefile", Name: "Makefile", Files: []string{"makefile", "gnumakefile", "bsdmakefile"},
		Exts: []string{".mk", ".mak"},
		Keywords: kw("ifeq", "ifneq", "ifdef", "ifndef", "else", "endif", "include", "define", "endef",
			"export", "unexport", "override", "phony", "PHONY", "wildcard", "patsubst", "shell"),
		LineComments: []string{"#"}, Quotes: "\"'", CaseFold: true, HeuristicTypes: false,
	},
	{
		ID: "text", Name: "Plain Text",
	},
}

func init() {
	for _, d := range languageDefs {
		languageByID[d.ID] = d
	}
}

// detectLang devine le langage d'un fichier à partir de son extension / nom.
func detectLang(path string) string {
	if path == "" {
		return ""
	}
	base := strings.ToLower(filepath.Base(path))
	for _, d := range languageDefs {
		for _, f := range d.Files {
			if base == f {
				return d.ID
			}
		}
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != "" {
		for _, d := range languageDefs {
			for _, e := range d.Exts {
				if e == ext {
					return d.ID
				}
			}
		}
	}
	return ""
}

func langName(lang string) string {
	if d, ok := languageByID[lang]; ok {
		return d.Name
	}
	return "Plain Text"
}

// languageExtension retourne l'extension canonique d'un langage (utilisée
// lorsqu'on change la langue d'un fichier pour renommer son extension).
func languageExtension(lang string) string {
	if lang == "" || lang == "text" {
		return ".txt"
	}
	if d, ok := languageByID[lang]; ok && len(d.Exts) > 0 && d.Exts[0] != "" {
		return d.Exts[0]
	}
	if lang == "" {
		return ".txt"
	}
	return "." + strings.ToLower(lang)
}

func tokenizeLine(line string, lang string) []Token {
	toks, _ := tokenizeLineState(line, lang, LineState{})
	return toks
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c >= 0x80
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// tokenizeLineState tokenize une ligne en gérant l'état multi-lignes.
func tokenizeLineState(line string, langID string, st LineState) ([]Token, LineState) {
	def := languageByID[langID]
	if def == nil || def.ID == "text" {
		if len(line) == 0 {
			return nil, LineState{}
		}
		return []Token{{0, len(line), TokDefault}}, LineState{}
	}

	var tokens []Token
	add := func(start, end int, kind TokenKind) {
		if end <= start {
			return
		}
		if kind == TokDefault && len(tokens) > 0 {
			last := &tokens[len(tokens)-1]
			if last.Kind == TokDefault && last.Start+last.Len == start {
				last.Len = end - last.Start
				return
			}
		}
		tokens = append(tokens, Token{start, end - start, kind})
	}

	i := 0
	// Suite d'un commentaire bloc ou d'une chaîne multi-ligne.
	if st.InBlock && def.BlockStart != "" {
		if idx := strings.Index(line, def.BlockEnd); idx >= 0 {
			add(0, idx+len(def.BlockEnd), TokComment)
			i = idx + len(def.BlockEnd)
			st.InBlock = false
		} else {
			add(0, len(line), TokComment)
			return tokens, st
		}
	} else {
		st.InBlock = false
	}
	if st.InMulti != "" {
		delim := st.InMulti
		if idx := strings.Index(line[i:], delim); idx >= 0 {
			end := i + idx + len(delim)
			add(i, end, TokString)
			i = end
			st.InMulti = ""
		} else {
			add(i, len(line), TokString)
			return tokens, st
		}
	}

	n := len(line)
	for i < n {
		c := line[i]

		// Commentaire bloc
		if def.BlockStart != "" && strings.HasPrefix(line[i:], def.BlockStart) {
			rest := i + len(def.BlockStart)
			if idx := strings.Index(line[rest:], def.BlockEnd); idx >= 0 {
				end := rest + idx + len(def.BlockEnd)
				add(i, end, TokComment)
				i = end
				continue
			}
			add(i, n, TokComment)
			st.InBlock = true
			return tokens, st
		}

		// Commentaires ligne
		if len(def.LineComments) > 0 {
			matched := false
			for _, lc := range def.LineComments {
				if strings.HasPrefix(line[i:], lc) {
					add(i, n, TokComment)
					matched = true
					break
				}
			}
			if matched {
				return tokens, st
			}
		}

		// Chaînes multi-lignes (triple quotes, backtick, template...)
		if len(def.MultiStrings) > 0 {
			matched := false
			for _, del := range def.MultiStrings {
				if strings.HasPrefix(line[i:], del) {
					rest := i + len(del)
					if idx := strings.Index(line[rest:], del); idx >= 0 {
						end := rest + idx + len(del)
						add(i, end, TokString)
						i = end
					} else {
						add(i, n, TokString)
						st.InMulti = del
						return tokens, st
					}
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}

		// Chaînes simples / doubles
		if strings.IndexByte(def.Quotes, c) >= 0 {
			quote := c
			j := i + 1
			for j < n {
				if line[j] == '\\' {
					j += 2
					continue
				}
				if line[j] == quote {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			add(i, j, TokString)
			i = j
			continue
		}

		// Directive préprocesseur C/C++ (#include, #define...)
		if def.HashDirective && c == '#' {
			j := i + 1
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			for j < n && isIdentPart(line[j]) {
				j++
			}
			add(i, j, TokKeyword)
			i = j
			continue
		}

		// Nombres
		if c >= '0' && c <= '9' {
			j := i
			for j < n {
				ch := line[j]
				if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '.' {
					j++
					continue
				}
				if (ch == '+' || ch == '-') && j > i && (line[j-1] == 'e' || line[j-1] == 'E') {
					j++
					continue
				}
				break
			}
			add(i, j, TokNumber)
			i = j
			continue
		}

		// Identifiants / mots-clés
		if isIdentStart(c) {
			j := i
			for j < n && isIdentPart(line[j]) {
				j++
			}
			word := line[i:j]
			lookup := word
			if def.CaseFold {
				lookup = strings.ToLower(word)
			}
			isKW := def.Keywords[word] || def.Keywords[lookup]
			if !isKW && def.CaseFold {
				isKW = def.Keywords[strings.ToUpper(word)]
			}
			if isKW {
				add(i, j, TokKeyword)
			} else if def.HeuristicTypes && word[0] >= 'A' && word[0] <= 'Z' {
				add(i, j, TokType)
			} else {
				add(i, j, TokDefault)
			}
			i = j
			continue
		}

		// Autres (ponctuation, espaces)
		add(i, i+1, TokDefault)
		i++
	}
	return tokens, st
}

// ---------- Cache d'états de lignes (pour la coloration multi-lignes) ----------

func (e *Editor) resetSyntax() {
	e.syntaxLang = ""
	e.lineStates = nil
}

// invalidateLineStatesFrom jette les états à partir de la ligne donnée (inclus).
func (e *Editor) invalidateLineStatesFrom(line int) {
	if line < 0 {
		line = 0
	}
	if line+1 < len(e.lineStates) {
		e.lineStates = e.lineStates[:line+1]
	}
}

// EnsureLineStates garantit que l'état de départ de chaque ligne jusqu'à upTo
// est calculé, de façon incrémentale.
func (e *Editor) EnsureLineStates(lang string, upTo int) []LineState {
	if e.syntaxLang != lang {
		e.syntaxLang = lang
		e.lineStates = nil
	}
	lineCount := len(e.lineStarts)
	if upTo >= lineCount {
		upTo = lineCount - 1
	}
	if len(e.lineStates) == 0 {
		e.lineStates = append(e.lineStates, LineState{})
	}
	for len(e.lineStates) <= upTo && len(e.lineStates) < lineCount {
		idx := len(e.lineStates) - 1
		line := string(e.lineBytes(idx))
		_, next := tokenizeLineState(line, lang, e.lineStates[idx])
		e.lineStates = append(e.lineStates, next)
	}
	if len(e.lineStates) > lineCount {
		e.lineStates = e.lineStates[:lineCount]
	}
	return e.lineStates
}
