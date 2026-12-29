package ui

import (
	"bytes"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// Read-only agent tools: file reading, listing, search, globbing, URL
// fetching and web search. None of these change anything on disk.

// ---- read-only tools -------------------------------------------------------

func readFileTool(path string, offset, limit int) toolResult {
	full, err := resolveAgentPath(path)
	if err != nil {
		return errResult("error: %s", err)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return errResult("error: %s", err)
	}
	if looksBinary(data) {
		return errResult("error: %s is a binary file", path)
	}

	if offset <= 0 && limit <= 0 {
		if len(data) > agentReadLimit {
			return errResult(
				"error: file is %d bytes (limit %d) — call read_file again with offset/limit to read a slice of lines",
				len(data), agentReadLimit,
			)
		}
		return okResult(string(data))
	}

	if len(data) > agentGrepFileLimit {
		return errResult("error: file is too large for line slicing (%d bytes)", len(data))
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	start := offset
	if start < 1 {
		start = 1
	}
	if start > len(lines) {
		return errResult("error: offset %d is past the end (%d lines)", offset, len(lines))
	}
	end := len(lines)
	if limit > 0 && start-1+limit < end {
		end = start - 1 + limit
	}
	body := strings.Join(lines[start-1:end], "\n")
	if end-start+1 < len(lines) {
		body = fmt.Sprintf("(showing lines %d–%d of %d)\n%s", start, end, len(lines), body)
	}
	return okResult(body)
}

func listFilesTool(path string) toolResult {
	full, err := resolveAgentPath(path)
	if err != nil {
		return errResult("error: %s", err)
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return errResult("error: %s", err)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return entries[i].Name() < entries[j].Name()
	})
	var sb strings.Builder
	for _, e := range entries {
		if e.IsDir() {
			fmt.Fprintf(&sb, "%s/\n", e.Name())
		} else {
			info, ierr := e.Info()
			if ierr != nil {
				fmt.Fprintf(&sb, "%s\n", e.Name())
				continue
			}
			fmt.Fprintf(&sb, "%s  (%d bytes)\n", e.Name(), info.Size())
		}
	}
	if sb.Len() == 0 {
		return okResult("(empty directory)")
	}
	return okResult(sb.String())
}

// agentFile is one regular file found by the agent's tree walker.
type agentFile struct {
	rel string // slash-separated path relative to the search root
	abs string
}

// agentWalk lists regular files under root with the same safety rules as the
// file picker's fuzzy index: hidden entries, symlinks and dependency/system
// directories are skipped, and hard caps keep giant trees responsive.
func agentWalk(root string) []agentFile {
	var out []agentFile

	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		if len(out) >= agentWalkMaxEntries || depth > agentWalkMaxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(out) >= agentWalkMaxEntries {
				return
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() && !entry.IsDir() {
				continue
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if entry.IsDir() {
				if fileSearchExcludedDirs[name] {
					continue
				}
				walk(filepath.Join(dir, name), childRel, depth+1)
				continue
			}
			out = append(out, agentFile{
				rel: childRel,
				abs: filepath.Join(dir, name),
			})
		}
	}

	walk(root, "", 0)
	return out
}

func grepFilesTool(pattern, path, include string, maxResults int) toolResult {
	if pattern == "" {
		return errResult("error: grep_files requires a 'pattern' argument")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return errResult("error: invalid pattern: %s", err)
	}
	root := "."
	if path != "" {
		root = path
	}

	full, err := resolveAgentPath(root)
	if err != nil {
		return errResult("error: %s", err)
	}
	if maxResults < 1 {
		maxResults = agentGrepDefaultMax
	}
	if maxResults > agentGrepHardMax {
		maxResults = agentGrepHardMax
	}

	var includeRe *regexp.Regexp
	if include != "" {
		if includeRe, err = globRegex(include); err != nil {
			return errResult("error: invalid include glob: %s", err)
		}
	}

	var sb strings.Builder
	matches := 0
	scanned := 0
	for _, f := range agentWalk(full) {
		if matches >= maxResults {
			break
		}
		if includeRe != nil && !includeRe.MatchString(f.rel) && !includeRe.MatchString(filepath.Base(f.rel)) {
			continue
		}
		info, err := os.Stat(f.abs)
		if err != nil || info.Size() > agentGrepFileLimit {
			continue
		}
		data, err := os.ReadFile(f.abs)
		if err != nil || looksBinary(data) {
			continue
		}
		scanned++
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				matches++
				text := strings.TrimSpace(line)
				if len(text) > agentGrepMaxLine {
					text = text[:agentGrepMaxLine] + "…"
				}
				fmt.Fprintf(&sb, "%s:%d: %s\n", f.rel, i+1, text)
				if matches >= maxResults {
					break
				}
			}
		}
	}
	if matches == 0 {
		return okResult(fmt.Sprintf("(no matches for %q in %d files)", pattern, scanned))
	}
	out := sb.String()
	if matches >= maxResults {
		out = fmt.Sprintf("(showing first %d matches)\n%s", maxResults, out)
	}
	return okResult(out)
}

// fetchURLMaxBytes caps what fetch_url reads in one call.
const fetchURLMaxBytes = 128 * 1024

// fetchURLTool GETs a public web page and returns its text content with
// HTML stripped. Guards run before any dial: only http(s), no embedded
// credentials, no loopback/private/link-local/unspecified hosts. Known
// limitation: a public DNS name resolving to a private address is not
// caught (the guard does not pin DNS) — acceptable for a local dev tool.
func fetchURLTool(rawURL string) toolResult {
	if strings.TrimSpace(rawURL) == "" {
		return errResult("error: fetch_url requires a 'url' argument")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return errResult("error: invalid URL %q", rawURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errResult("error: only http and https URLs are supported (got %q)", u.Scheme)
	}
	if u.User != nil {
		return errResult("error: URLs with credentials are not allowed")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errResult("error: refusing to fetch internal host %q", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errResult("error: refusing to fetch private address %q", host)
		}
	}

	body, contentType, err := ollama.FetchURL(rawURL, fetchURLMaxBytes)
	if err != nil {
		return errResult("error: fetch failed: %s", err)
	}
	if !contentTypeAllowed(contentType) {
		return errResult("error: binary content at %s", rawURL)
	}
	text := stripHTML(string(body))
	if len(text) > fetchURLMaxBytes {
		text = text[:fetchURLMaxBytes] + "\n…(truncated)"
	}
	return okResult(text)
}

// contentTypeAllowed reports whether a fetched page's content type is
// presentable text to the model: any text/*, JSON, or unknown (empty).
func contentTypeAllowed(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	return ct == "" || strings.HasPrefix(ct, "text/") || ct == "application/json"
}

// stripHTML removes script/style blocks, converts common block tags to
// newlines, strips all remaining tags, and collapses whitespace runs so
// fetched pages read as plain text.
func stripHTML(s string) string {
	lowered := strings.ToLower(s)
	var sb strings.Builder
	sb.Grow(len(s))
	for _, tag := range []string{"script", "style", "noscript", "template"} {
		start := 0
		for {
			o := strings.Index(lowered[start:], "<"+tag)
			if o < 0 {
				break
			}
			o += start
			c := strings.Index(lowered[o:], ">")
			if c < 0 {
				break
			}
			// Cut through the matching close tag.
			e := strings.Index(lowered[o+c:], "</"+tag)
			if e < 0 {
				s = s[:o] + s[o+c+1:]
				lowered = lowered[:o] + lowered[o+c+1:]
				start = o
				continue
			}
			end := o + c + e
			gt := strings.Index(lowered[end:], ">")
			if gt < 0 {
				break
			}
			s = s[:o] + s[end+gt+1:]
			lowered = lowered[:o] + lowered[end+gt+1:]
			start = o
		}
	}

	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
			sb.WriteByte(' ')
		case r == '>':
			inTag = false
			sb.WriteByte(' ')
		case inTag:
			// swallow
		case r == '\n' || r == '\t' || r == '\r':
			sb.WriteByte('\n')
		default:
			sb.WriteRune(r)
		}
	}

	out := sb.String()
	var clean strings.Builder
	prevNL := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if !prevNL {
				clean.WriteByte('\n')
				prevNL = true
			}
			continue
		}
		clean.WriteString(line)
		clean.WriteByte('\n')
		prevNL = false
	}
	return strings.TrimSpace(clean.String())
}

// globRegex translates a glob pattern into a regular expression: `**` spans
// path segments (a trailing `**/` is optional), `*` matches within one
// segment, `?` a single character.
func globRegex(pattern string) (*regexp.Regexp, error) {
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '*':
			j := i
			for j < len(pattern) && pattern[j] == '*' {
				j++
			}
			if j-i >= 2 {
				if j < len(pattern) && pattern[j] == '/' {
					sb.WriteString("(?:.*/)?")
					j++
				} else {
					sb.WriteString(".*")
				}
			} else {
				sb.WriteString("[^/]*")
			}
			i = j
		case '?':
			sb.WriteString("[^/]")
			i++
		default:
			sb.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
			i++
		}
	}
	sb.WriteString("$")
	return regexp.Compile(sb.String())
}

func globTool(pattern, path string) toolResult {
	if pattern == "" {
		return errResult("error: glob requires a 'pattern' argument")
	}
	re, err := globRegex(pattern)
	if err != nil {
		return errResult("error: invalid pattern: %s", err)
	}
	root := "."
	if path != "" {
		root = path
	}
	full, err := resolveAgentPath(root)
	if err != nil {
		return errResult("error: %s", err)
	}
	var hits []string
	rootOnly := !strings.Contains(pattern, "/")
	for _, f := range agentWalk(full) {
		if rootOnly {
			// Single-segment pattern: match only files in the root itself,
			// so `*.go` never picks up `deep/nested.go`.
			if !strings.Contains(f.rel, "/") && re.MatchString(f.rel) {
				hits = append(hits, f.rel)
			}
		} else if re.MatchString(f.rel) {
			hits = append(hits, f.rel)
		}
		if len(hits) >= agentGlobMaxResults {
			break
		}
	}
	if len(hits) == 0 {
		return okResult(fmt.Sprintf("(no files matching %q)", pattern))
	}
	out := strings.Join(hits, "\n")
	if len(hits) >= agentGlobMaxResults {
		out = fmt.Sprintf("(showing first %d)\n%s", agentGlobMaxResults, out)
	}
	return okResult(out)
}

func fileInfoTool(path string) toolResult {
	full, err := resolveAgentPath(path)
	if err != nil {
		return errResult("error: %s", err)
	}
	info, err := os.Stat(full)
	if err != nil {
		return errResult("error: %s", err)
	}
	kind := "file"
	if info.IsDir() {
		kind = "directory"
	}
	return okResult(fmt.Sprintf(
		"%s\n%d bytes · %s · modified %s",
		kind, info.Size(), info.Mode(), info.ModTime().Format("2006-01-02 15:04"),
	))
}

func looksBinary(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	return bytes.IndexByte(data[:n], 0) >= 0
}

// ---- web search tool --------------------------------------------------------

func webSearchTool(query string, maxResults int) toolResult {
	if query == "" {
		return errResult("error: web_search requires a 'query' argument")
	}
	if maxResults < 1 {
		maxResults = 5
	}
	if maxResults > 10 {
		maxResults = 10
	}
	results, err := ollama.WebSearch(query, maxResults)
	if err != nil {
		return errResult("error: %s", err)
	}
	var sb strings.Builder
	for i, r := range results {
		content := strings.TrimSpace(r.Content)
		if len(content) > 400 {
			content = content[:400] + "…"
		}
		fmt.Fprintf(&sb, "%d. %s\n   %s\n   %s\n\n", i+1, r.Title, r.URL, content)
	}
	return okResult(sb.String())
}
