package fsutil

import (
	"path/filepath"
	"strings"
)

var extLanguageMap = map[string]string{
	".py": "python", ".pyi": "python",
	".js": "javascript", ".jsx": "jsx", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".tsx": "tsx",
	".vue": "vue", ".svelte": "svelte", ".astro": "astro",
	".go": "go", ".rs": "rust", ".java": "java",
	".kt": "kotlin", ".kts": "kotlin", ".scala": "scala", ".groovy": "groovy",
	".rb": "ruby", ".php": "php", ".cs": "csharp", ".fs": "fsharp", ".vb": "vbnet",
	".swift": "swift", ".m": "objectivec", ".mm": "objectivec",
	".c": "c", ".h": "c", ".cpp": "cpp", ".hpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hxx": "cpp", ".hh": "cpp",
	".lua": "lua", ".pl": "perl", ".r": "r", ".R": "r", ".jl": "julia", ".dart": "dart",
	".ex": "elixir", ".exs": "elixir", ".erl": "erlang",
	".sh": "bash", ".bash": "bash", ".zsh": "bash", ".fish": "fish", ".ps1": "powershell", ".psm1": "powershell",
	".html": "html", ".htm": "html", ".xhtml": "html",
	".css": "css", ".scss": "scss", ".sass": "sass", ".less": "less",
	".json": "json", ".jsonc": "jsonc", ".json5": "json5",
	".yml": "yaml", ".yaml": "yaml", ".toml": "toml",
	".ini": "ini", ".cfg": "ini", ".conf": "nginx", ".config": "xml", ".properties": "properties",
	".xml": "xml", ".plist": "xml",
	".mk": "makefile", ".mak": "makefile", ".cmake": "cmake", ".gradle": "groovy",
	".md": "markdown", ".markdown": "markdown", ".mdx": "mdx",
	".rst": "rst", ".adoc": "asciidoc", ".asciidoc": "asciidoc",
	".sql": "sql", ".graphql": "graphql", ".gql": "graphql", ".proto": "protobuf", ".prisma": "prisma",
	".service": "ini", ".socket": "ini", ".timer": "ini", ".target": "ini", ".mount": "ini",
}

var specialFileLanguageMap = map[string]string{
	"Dockerfile":          "dockerfile",
	"Containerfile":       "dockerfile",
	"Makefile":            "makefile",
	"makefile":            "makefile",
	"GNUmakefile":         "makefile",
	"Justfile":            "makefile",
	"justfile":            "makefile",
	"docker-compose.yml":  "yaml",
	"docker-compose.yaml": "yaml",
	"compose.yml":         "yaml",
	"compose.yaml":        "yaml",
	".env.example":        "bash",
	".env.sample":         "bash",
	".env.template":       "bash",
	".gitignore":          "bash",
	".exportignore":       "bash",
	".retaexport":         "ini",
	".dockerignore":       "bash",
	".editorconfig":       "bash",
	".nvmrc":              "bash",
	".python-version":     "bash",
	".ruby-version":       "bash",
	".node-version":       "bash",
	".tool-versions":      "bash",
}

// DetectLanguage infers syntax highlighting language.
func DetectLanguage(filePath, fallbackLang, defaultLang string) string {
	base := filepath.Base(filePath)
	if lang, ok := specialFileLanguageMap[base]; ok {
		return lang
	}
	ext := filepath.Ext(base)
	if lang, ok := extLanguageMap[ext]; ok {
		return lang
	}
	if lang, ok := extLanguageMap[strings.ToLower(ext)]; ok {
		return lang
	}
	clean := strings.ToLower(strings.TrimSpace(fallbackLang))
	if clean != "" {
		return clean
	}
	return defaultLang
}
