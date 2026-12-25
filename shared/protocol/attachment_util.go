package protocol

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	PreviewKindMarkdown = "markdown"
	PreviewKindCode     = "code"
	PreviewKindText     = "text"
	PreviewKindImage    = "image"
	PreviewKindPDF      = "pdf"
	PreviewKindBinary   = "binary"

	AttachmentSourceUpload        = "upload"
	AttachmentSourceRunArtifact   = "run_artifact"
	AttachmentSourceWorkspaceFile = "workspace_file"
)

var (
	ErrPathOutOfScope = errors.New("path is outside authorized workspace")
	ErrPathNotFound   = errors.New("file not found")
	ErrPathNotRegular = errors.New("path is not a regular file")
)

type AttachmentClassification struct {
	MimeType    string
	PreviewKind string
	Language    string
	IsText      bool
}

var extClassificationMap = map[string]AttachmentClassification{
	// Markdown
	".md":       {MimeType: "text/markdown; charset=utf-8", PreviewKind: PreviewKindMarkdown, Language: "markdown", IsText: true},
	".markdown": {MimeType: "text/markdown; charset=utf-8", PreviewKind: PreviewKindMarkdown, Language: "markdown", IsText: true},
	".mdx":      {MimeType: "text/markdown; charset=utf-8", PreviewKind: PreviewKindMarkdown, Language: "markdown", IsText: true},

	// Plain text / logs / tabular
	".txt":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true},
	".text": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true},
	".log":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "log", IsText: true},
	".out":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "log", IsText: true},
	".err":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "log", IsText: true},
	".csv":  {MimeType: "text/csv; charset=utf-8", PreviewKind: PreviewKindText, Language: "csv", IsText: true},
	".tsv":  {MimeType: "text/tab-separated-values; charset=utf-8", PreviewKind: PreviewKindText, Language: "tsv", IsText: true},

	// Structured config / data
	".json":       {MimeType: "application/json; charset=utf-8", PreviewKind: PreviewKindCode, Language: "json", IsText: true},
	".jsonl":      {MimeType: "application/x-ndjson; charset=utf-8", PreviewKind: PreviewKindCode, Language: "json", IsText: true},
	".yaml":       {MimeType: "application/yaml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "yaml", IsText: true},
	".yml":        {MimeType: "application/yaml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "yaml", IsText: true},
	".toml":       {MimeType: "application/toml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "toml", IsText: true},
	".xml":        {MimeType: "application/xml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "xml", IsText: true},
	".ini":        {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ini", IsText: true},
	".conf":       {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ini", IsText: true},
	".cfg":        {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ini", IsText: true},
	".properties": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "properties", IsText: true},
	".env":        {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "bash", IsText: true},

	// Source code
	".go":      {MimeType: "text/x-go; charset=utf-8", PreviewKind: PreviewKindCode, Language: "go", IsText: true},
	".kt":      {MimeType: "text/x-kotlin; charset=utf-8", PreviewKind: PreviewKindCode, Language: "kotlin", IsText: true},
	".kts":     {MimeType: "text/x-kotlin; charset=utf-8", PreviewKind: PreviewKindCode, Language: "kotlin", IsText: true},
	".java":    {MimeType: "text/x-java-source; charset=utf-8", PreviewKind: PreviewKindCode, Language: "java", IsText: true},
	".swift":   {MimeType: "text/x-swift; charset=utf-8", PreviewKind: PreviewKindCode, Language: "swift", IsText: true},
	".js":      {MimeType: "text/javascript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "javascript", IsText: true},
	".mjs":     {MimeType: "text/javascript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "javascript", IsText: true},
	".cjs":     {MimeType: "text/javascript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "javascript", IsText: true},
	".jsx":     {MimeType: "text/javascript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "javascript", IsText: true},
	".ts":      {MimeType: "text/typescript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "typescript", IsText: true},
	".tsx":     {MimeType: "text/typescript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "typescript", IsText: true},
	".py":      {MimeType: "text/x-python; charset=utf-8", PreviewKind: PreviewKindCode, Language: "python", IsText: true},
	".rb":      {MimeType: "text/x-ruby; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ruby", IsText: true},
	".rs":      {MimeType: "text/x-rust; charset=utf-8", PreviewKind: PreviewKindCode, Language: "rust", IsText: true},
	".c":       {MimeType: "text/x-c; charset=utf-8", PreviewKind: PreviewKindCode, Language: "c", IsText: true},
	".h":       {MimeType: "text/x-c; charset=utf-8", PreviewKind: PreviewKindCode, Language: "c", IsText: true},
	".cc":      {MimeType: "text/x-c++; charset=utf-8", PreviewKind: PreviewKindCode, Language: "cpp", IsText: true},
	".cpp":     {MimeType: "text/x-c++; charset=utf-8", PreviewKind: PreviewKindCode, Language: "cpp", IsText: true},
	".cxx":     {MimeType: "text/x-c++; charset=utf-8", PreviewKind: PreviewKindCode, Language: "cpp", IsText: true},
	".hpp":     {MimeType: "text/x-c++; charset=utf-8", PreviewKind: PreviewKindCode, Language: "cpp", IsText: true},
	".cs":      {MimeType: "text/x-csharp; charset=utf-8", PreviewKind: PreviewKindCode, Language: "csharp", IsText: true},
	".php":     {MimeType: "text/x-php; charset=utf-8", PreviewKind: PreviewKindCode, Language: "php", IsText: true},
	".sh":      {MimeType: "text/x-shellscript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "bash", IsText: true},
	".bash":    {MimeType: "text/x-shellscript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "bash", IsText: true},
	".zsh":     {MimeType: "text/x-shellscript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "bash", IsText: true},
	".fish":    {MimeType: "text/x-shellscript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "bash", IsText: true},
	".sql":     {MimeType: "application/sql; charset=utf-8", PreviewKind: PreviewKindCode, Language: "sql", IsText: true},
	".html":    {MimeType: "text/html; charset=utf-8", PreviewKind: PreviewKindCode, Language: "html", IsText: true},
	".htm":     {MimeType: "text/html; charset=utf-8", PreviewKind: PreviewKindCode, Language: "html", IsText: true},
	".css":     {MimeType: "text/css; charset=utf-8", PreviewKind: PreviewKindCode, Language: "css", IsText: true},
	".scss":    {MimeType: "text/x-scss; charset=utf-8", PreviewKind: PreviewKindCode, Language: "css", IsText: true},
	".vue":     {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "html", IsText: true},
	".svelte":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "html", IsText: true},
	".proto":   {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "proto", IsText: true},
	".graphql": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "graphql", IsText: true},
	".gradle":  {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "groovy", IsText: true},
	".diff":    {MimeType: "text/x-diff; charset=utf-8", PreviewKind: PreviewKindCode, Language: "diff", IsText: true},
	".patch":   {MimeType: "text/x-diff; charset=utf-8", PreviewKind: PreviewKindCode, Language: "diff", IsText: true},

	// Images
	".png":  {MimeType: "image/png", PreviewKind: PreviewKindImage, IsText: false},
	".jpg":  {MimeType: "image/jpeg", PreviewKind: PreviewKindImage, IsText: false},
	".jpeg": {MimeType: "image/jpeg", PreviewKind: PreviewKindImage, IsText: false},
	".webp": {MimeType: "image/webp", PreviewKind: PreviewKindImage, IsText: false},
	".gif":  {MimeType: "image/gif", PreviewKind: PreviewKindImage, IsText: false},
	".bmp":  {MimeType: "image/bmp", PreviewKind: PreviewKindImage, IsText: false},
	".ico":  {MimeType: "image/x-icon", PreviewKind: PreviewKindImage, IsText: false},
	".heic": {MimeType: "image/heic", PreviewKind: PreviewKindImage, IsText: false},
	".avif": {MimeType: "image/avif", PreviewKind: PreviewKindImage, IsText: false},

	// PDF
	".pdf": {MimeType: "application/pdf", PreviewKind: PreviewKindPDF, IsText: false},
}

var basenameTextMap = map[string]AttachmentClassification{
	"dockerfile": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "dockerfile", IsText: true},
	"makefile":   {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "makefile", IsText: true},
	"gnumakefile": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "makefile", IsText: true},
	"jenkinsfile": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "groovy", IsText: true},
	"gemfile":    {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ruby", IsText: true},
	"podfile":    {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindCode, Language: "ruby", IsText: true},
	".gitignore": {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true},
	"license":    {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true},
	"readme":     {MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true},
}

// ClassifyAttachment determines normalized MIME type, preview kind, language, and text nature
// using filename extension first, then mimeHint, then byte content sniffing.
func ClassifyAttachment(filename, mimeHint string, sample []byte) AttachmentClassification {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(filename)))
	ext := strings.ToLower(filepath.Ext(base))
	if cls, ok := extClassificationMap[ext]; ok {
		return cls
	}
	if cls, ok := basenameTextMap[base]; ok {
		return cls
	}

	normHint := strings.ToLower(strings.TrimSpace(strings.Split(mimeHint, ";")[0]))
	switch {
	case normHint == "text/markdown" || normHint == "text/x-markdown":
		return AttachmentClassification{MimeType: "text/markdown; charset=utf-8", PreviewKind: PreviewKindMarkdown, Language: "markdown", IsText: true}
	case normHint == "application/pdf":
		return AttachmentClassification{MimeType: "application/pdf", PreviewKind: PreviewKindPDF, IsText: false}
	case strings.HasPrefix(normHint, "image/"):
		return AttachmentClassification{MimeType: normHint, PreviewKind: PreviewKindImage, IsText: false}
	case normHint == "application/json" || normHint == "application/ld+json":
		return AttachmentClassification{MimeType: "application/json; charset=utf-8", PreviewKind: PreviewKindCode, Language: "json", IsText: true}
	case normHint == "application/yaml" || normHint == "application/x-yaml" || normHint == "text/yaml":
		return AttachmentClassification{MimeType: "application/yaml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "yaml", IsText: true}
	case normHint == "application/xml" || normHint == "text/xml":
		return AttachmentClassification{MimeType: "application/xml; charset=utf-8", PreviewKind: PreviewKindCode, Language: "xml", IsText: true}
	case normHint == "application/javascript" || normHint == "text/javascript":
		return AttachmentClassification{MimeType: "text/javascript; charset=utf-8", PreviewKind: PreviewKindCode, Language: "javascript", IsText: true}
	case strings.HasPrefix(normHint, "text/"):
		return AttachmentClassification{MimeType: normHint + "; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true}
	}

	if len(sample) > 0 {
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(sample), ";")[0]))
		switch {
		case detected == "application/pdf":
			return AttachmentClassification{MimeType: "application/pdf", PreviewKind: PreviewKindPDF, IsText: false}
		case strings.HasPrefix(detected, "image/"):
			return AttachmentClassification{MimeType: detected, PreviewKind: PreviewKindImage, IsText: false}
		case strings.HasPrefix(detected, "text/") && !bytes.Contains(sample, []byte{0}):
			return AttachmentClassification{MimeType: "text/plain; charset=utf-8", PreviewKind: PreviewKindText, Language: "text", IsText: true}
		}
		if normHint == "" {
			normHint = detected
		}
	}

	if normHint == "" {
		normHint = "application/octet-stream"
	}
	return AttachmentClassification{
		MimeType:    normHint,
		PreviewKind: PreviewKindBinary,
		IsText:      false,
	}
}

// DecodeUTF8Safe safely decodes raw bytes into valid UTF-8, replacing any illegal byte sequences
// with U+FFFD. When hasMore is true, trailing incomplete UTF-8 lead/continuation bytes at the
// chunk boundary (up to 3 bytes) are left unconsumed so paginated reads never split a rune.
func DecodeUTF8Safe(raw []byte, hasMore bool) (text string, consumed int, replacedInvalid bool) {
	if len(raw) == 0 {
		return "", 0, false
	}
	slice := raw
	if hasMore {
		trim := trailingIncompleteUTF8Bytes(slice)
		if trim > 0 && trim < len(slice) {
			slice = slice[:len(slice)-trim]
		}
	}
	consumed = len(slice)
	if utf8.Valid(slice) {
		return string(slice), consumed, false
	}
	return strings.ToValidUTF8(string(slice), "\uFFFD"), consumed, true
}

func trailingIncompleteUTF8Bytes(b []byte) int {
	n := len(b)
	maxBack := 3
	if n < maxBack {
		maxBack = n
	}
	// Walk back at most 3 bytes looking for a multi-byte UTF-8 leading byte whose full width exceeds remaining bytes.
	for i := 1; i <= maxBack; i++ {
		c := b[n-i]
		// Continuation byte 10xxxxxx: keep walking back
		if c&0xC0 == 0x80 {
			continue
		}
		// ASCII byte 0xxxxxxx: complete sequence
		if c < 0x80 {
			return 0
		}
		var expected int
		switch {
		case c&0xE0 == 0xC0:
			expected = 2
		case c&0xF0 == 0xE0:
			expected = 3
		case c&0xF8 == 0xF0:
			expected = 4
		default:
			return 0
		}
		if i < expected {
			return i
		}
		return 0
	}
	return 0
}

// ValidateCleanRelPath ensures a client/stored relative path is non-empty, relative,
// contains no NUL/control bytes, and contains no ".." traversal segments.
func ValidateCleanRelPath(rawRel string) (string, error) {
	if rawRel == "" {
		return "", ErrPathOutOfScope
	}
	for i := 0; i < len(rawRel); i++ {
		if rawRel[i] < 0x20 || rawRel[i] == 0x7f {
			return "", ErrPathOutOfScope
		}
	}
	// Reject Windows drive prefix or leading slash/backslash
	if strings.HasPrefix(rawRel, "/") || strings.HasPrefix(rawRel, "\\") || filepath.IsAbs(rawRel) {
		return "", ErrPathOutOfScope
	}
	if len(rawRel) >= 2 && ((rawRel[0] >= 'a' && rawRel[0] <= 'z') || (rawRel[0] >= 'A' && rawRel[0] <= 'Z')) && rawRel[1] == ':' {
		return "", ErrPathOutOfScope
	}
	normalized := strings.ReplaceAll(rawRel, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", ErrPathOutOfScope
		}
	}
	cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(normalized)))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", ErrPathOutOfScope
	}
	return cleaned, nil
}

// ResolveContainedFile verifies that rootDir/relPath resolves to an existing regular file
// strictly inside rootDir after resolving ALL symlinks via EvalSymlinks.
func ResolveContainedFile(rootDir, relPath string) (string, os.FileInfo, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", nil, ErrPathOutOfScope
	}
	cleanRel, err := ValidateCleanRelPath(relPath)
	if err != nil {
		return "", nil, err
	}

	absRoot, err := filepath.Abs(filepath.Clean(rootDir))
	if err != nil {
		return "", nil, ErrPathOutOfScope
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, ErrPathNotFound
		}
		return "", nil, ErrPathOutOfScope
	}
	rootInfo, err := os.Stat(realRoot)
	if err != nil || !rootInfo.IsDir() {
		return "", nil, ErrPathOutOfScope
	}

	candidate := filepath.Join(realRoot, filepath.FromSlash(cleanRel))
	// Pre-check lexical containment before touching filesystem symlinks
	if relCheck, rErr := filepath.Rel(realRoot, candidate); rErr != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", nil, ErrPathOutOfScope
	}

	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, ErrPathNotFound
		}
		return "", nil, ErrPathOutOfScope
	}

	finalRel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || finalRel == "." || finalRel == ".." || strings.HasPrefix(finalRel, ".."+string(filepath.Separator)) || filepath.IsAbs(finalRel) {
		return "", nil, ErrPathOutOfScope
	}

	info, err := os.Stat(realTarget)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, ErrPathNotFound
		}
		return "", nil, ErrPathOutOfScope
	}
	if !info.Mode().IsRegular() {
		return "", nil, ErrPathNotRegular
	}
	return realTarget, info, nil
}

// ResolveCandidateWithinRoots resolves a relative path or file:// / workspace-contained absolute path
// strictly against a server-provided allowlist of authorized workspace roots.
// Arbitrary paths outside authorizedRoots are always rejected with ErrPathOutOfScope.
func ResolveCandidateWithinRoots(rawPath string, authorizedRoots []string) (canonRoot string, relSlash string, realFile string, info os.FileInfo, err error) {
	p := strings.TrimSpace(rawPath)
	if p == "" || len(authorizedRoots) == 0 {
		return "", "", "", nil, ErrPathOutOfScope
	}
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		p = p[len("file://"):]
		if unesc, uErr := url.PathUnescape(p); uErr == nil {
			p = unesc
		}
	}
	// Strip line-range anchor (#L10-L20) if present from markdown links
	if idx := strings.Index(p, "#"); idx > 0 {
		p = p[:idx]
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return "", "", "", nil, ErrPathOutOfScope
		}
	}

	var firstNotFound error
	for _, root := range authorizedRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		absRoot, aErr := filepath.Abs(filepath.Clean(root))
		if aErr != nil {
			continue
		}
		realRoot, eErr := filepath.EvalSymlinks(absRoot)
		if eErr != nil {
			continue
		}

		var candidateRel string
		if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
			// Check against both absRoot (before symlink normalization of e.g. /var -> /private/var) and realRoot
			cleanP := filepath.Clean(p)
			rel, rErr := filepath.Rel(realRoot, cleanP)
			if rErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				rel, rErr = filepath.Rel(absRoot, cleanP)
			}
			if rErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				continue
			}
			candidateRel = filepath.ToSlash(rel)
		} else {
			validRel, vErr := ValidateCleanRelPath(p)
			if vErr != nil {
				return "", "", "", nil, ErrPathOutOfScope
			}
			candidateRel = validRel
		}

		rf, fi, cErr := ResolveContainedFile(realRoot, candidateRel)
		if cErr == nil {
			return realRoot, candidateRel, rf, fi, nil
		}
		if errors.Is(cErr, ErrPathNotFound) && firstNotFound == nil {
			firstNotFound = cErr
		}
	}
	if firstNotFound != nil {
		return "", "", "", nil, firstNotFound
	}
	return "", "", "", nil, ErrPathOutOfScope
}
