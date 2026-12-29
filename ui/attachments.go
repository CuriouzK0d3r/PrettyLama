package ui

import (
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	"github.com/charmbracelet/lipgloss"
)

// attachmentMaxTextSize caps how much of a text file is read into memory,
// persisted with the session, and sent to the model.
const attachmentMaxTextSize = 32 * 1024

// attachmentMaxImageSize caps the size of image files that may be attached.
const attachmentMaxImageSize = 20 * 1024 * 1024

// textExtensions lists file types that are attached as plain text.
var textExtensions = map[string]bool{
	".md":         true,
	".markdown":   true,
	".mdx":        true,
	".txt":        true,
	".text":       true,
	".go":         true,
	".py":         true,
	".ts":         true,
	".tsx":        true,
	".js":         true,
	".jsx":        true,
	".mjs":        true,
	".cjs":        true,
	".rs":         true,
	".rb":         true,
	".java":       true,
	".kt":         true,
	".swift":      true,
	".c":          true,
	".h":          true,
	".cpp":        true,
	".cc":         true,
	".hpp":        true,
	".cs":         true,
	".php":        true,
	".sh":         true,
	".bash":       true,
	".zsh":        true,
	".fish":       true,
	".ps1":        true,
	".lua":        true,
	".sql":        true,
	".json":       true,
	".yaml":       true,
	".yml":        true,
	".toml":       true,
	".ini":        true,
	".cfg":        true,
	".conf":       true,
	".env":        true,
	".csv":        true,
	".tsv":        true,
	".xml":        true,
	".html":       true,
	".htm":        true,
	".css":        true,
	".scss":       true,
	".log":        true,
	".diff":       true,
	".patch":      true,
	".makefile":   true,
	".dockerfile": true,
}

// imageExtensions lists image types that can be attached and sent to
// vision-capable models. WebP is accepted but its dimensions are not sniffed
// (not decodable with the standard library).
var imageExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
}

// isImageFile reports whether path looks like an attachable image.
func isImageFile(name string) bool {
	return imageExtensions[strings.ToLower(filepath.Ext(name))]
}

// isAttachableFile reports whether the file can be attached at all.
func isAttachableFile(name string) bool {
	return isTextFile(name) || isImageFile(name) || isPDFFile(name) || isDOCXFile(name)
}

// isTextFile reports whether path has an extension on the text allowlist.
// Well-known extensionless files (Makefile, Dockerfile, LICENSE) count too.
func isTextFile(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "makefile", "dockerfile", "license", "readme", ".gitignore", ".env":
		return true
	}
	return textExtensions[strings.ToLower(filepath.Ext(name))]
}

// expandPath resolves a leading ~ to the user's home directory.
func expandPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// readAttachment loads a text or image file for attachment. Large text files
// are truncated to attachmentMaxTextSize and flagged; images are kept as
// metadata only and re-read (base64-encoded) at send time.
func readAttachment(path string) (ollama.Attachment, error) {
	path = expandPath(path)

	info, err := os.Stat(path)
	if err != nil {
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: %w", filepath.Base(path), err)
	}
	if info.IsDir() {
		return ollama.Attachment{}, fmt.Errorf("%s is a directory", filepath.Base(path))
	}

	if isImageFile(path) {
		return readImageAttachment(path, info)
	}
	if isPDFFile(path) {
		return readPDFAttachment(path, info)
	}
	if isDOCXFile(path) {
		return readDOCXAttachment(path, info)
	}
	if !isTextFile(path) {
		return ollama.Attachment{}, fmt.Errorf("unsupported file type %q — attach text files (md, txt, code, csv...), PDFs (pdf), Word documents (docx), or images (png, jpg, gif, webp)", filepath.Ext(path))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: %w", filepath.Base(path), err)
	}

	att := ollama.Attachment{
		Path: path,
		Name: filepath.Base(path),
		Size: info.Size(),
		Kind: "text",
	}

	att.Text = string(data)
	if len(data) > attachmentMaxTextSize {
		att.Text = string(data[:attachmentMaxTextSize])
		att.Truncated = true
	}
	att.Text = strings.TrimRight(att.Text, "\n")

	return att, nil
}

// readImageAttachment builds metadata for an image attachment. Dimensions
// are sniffed with the stdlib decoders (webp decodes via the x/image
// decoder registered by the terminal image renderer); the file content
// itself is only read at send time.
func readImageAttachment(path string, info os.FileInfo) (ollama.Attachment, error) {
	if info.Size() > attachmentMaxImageSize {
		return ollama.Attachment{}, fmt.Errorf("%s is %s — images are capped at %s", filepath.Base(path), humanSize(info.Size()), humanSize(attachmentMaxImageSize))
	}

	att := ollama.Attachment{
		Path: path,
		Name: filepath.Base(path),
		Size: info.Size(),
		Kind: "image",
	}

	if f, err := os.Open(path); err == nil {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			att.Width = cfg.Width
			att.Height = cfg.Height
		}
		f.Close()
	}

	return att, nil
}

// imageDims renders an image attachment's dimensions for notices
// ("640×480", or the size in bytes when unknown).
func imageDims(att ollama.Attachment) string {
	if att.Width > 0 && att.Height > 0 {
		return fmt.Sprintf("%d×%d", att.Width, att.Height)
	}
	return humanSize(att.Size)
}

// imageBases re-reads image attachments from disk and returns their
// base64-encoded payloads for the Ollama chat API, plus the names of files
// that are no longer available.
func imageBases(atts []ollama.Attachment) (images []string, missing []string) {
	for _, att := range atts {
		if att.Kind != "image" {
			continue
		}
		data, err := os.ReadFile(att.Path)
		if err != nil {
			missing = append(missing, att.Name)
			continue
		}
		images = append(images, base64.StdEncoding.EncodeToString(data))
	}
	return images, missing
}

// visionModelHints are substrings that identify vision-capable model families
// (llava, llama3.2-vision, qwen2.5-vl, gemma3, minicpm-v, moondream, ...).
var visionModelHints = []string{
	"llava", "vision", "-vl", "gemma3", "minicpm", "moondream",
	"pixtral", "gpt-oss", "omni",
}

// looksLikeVisionModel reports whether the model name matches a known
// vision-capable family. Used for a soft warning only.
func looksLikeVisionModel(model string) bool {
	m := strings.ToLower(model)
	for _, hint := range visionModelHints {
		if strings.Contains(m, hint) {
			return true
		}
	}
	return false
}

// attachmentContext renders the full text of a message's attachments into a
// block appended to the user's prompt when building API messages. Images get
// a short filename note (their pixels travel via the API images field). Text
// files are fenced with four backticks so content containing triple-backtick
// fences stays intact.
func attachmentContext(m ChatMessage) string {
	if len(m.Attachments) == 0 {
		return ""
	}

	var sb strings.Builder
	for _, att := range m.Attachments {
		if att.Kind == "image" {
			dims := ""
			if att.Width > 0 && att.Height > 0 {
				dims = fmt.Sprintf(", %d×%d", att.Width, att.Height)
			}
			fmt.Fprintf(&sb, "\n\n[Attached image %q (%s%s) follows]", att.Name, humanSize(att.Size), dims)
			continue
		}
		if att.Kind != "text" || att.Text == "" {
			continue
		}
		fmt.Fprintf(&sb, "\n\nAttached file %q (%s, %d lines", att.Name, humanSize(att.Size), countLines(att.Text))
		if att.Truncated {
			sb.WriteString(" · truncated")
		}
		sb.WriteString("):\n\n")
		fmt.Fprintf(&sb, "````%s\n%s\n````\n", strings.TrimPrefix(strings.ToLower(filepath.Ext(att.Name)), "."), att.Text)
	}
	return sb.String()
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func humanSize(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// attachmentIcon returns the tray/card icon for an attachment.
func attachmentIcon(att ollama.Attachment) string {
	if att.Kind == "image" {
		return "🖼"
	}
	if isPDFFile(att.Name) {
		return "📕"
	}
	if isDOCXFile(att.Name) {
		return "📘"
	}
	return "📎"
}

// pendingChips renders the numbered tray chips ("1📎 name · size") shared
// by the chat tray and the file-picker tray.
func pendingChips(pending []ollama.Attachment) string {
	var chips []string
	for i, att := range pending {
		chips = append(chips, fmt.Sprintf("%d%s %s · %s", i+1, attachmentIcon(att), att.Name, humanSize(att.Size)))
	}
	return strings.Join(chips, "  ")
}

// renderPendingTray renders the row of not-yet-sent attachments above the
// input line. Chips are numbered so /detach <n> can target one of them, and
// colored by attachment kind (image=accent, doc=secondary, text=primary).
func (a *App) renderPendingTray(t Theme) string {
	if len(a.pending) == 0 {
		return ""
	}

	var parts []string
	for i, att := range a.pending {
		color := t.Primary
		switch att.Kind {
		case "image":
			color = t.Accent
		case "pdf", "docx":
			color = t.Secondary
		}
		part := lipgloss.NewStyle().Foreground(color).Render(
			fmt.Sprintf("%d%s %s · %s", i+1, attachmentIcon(att), att.Name, humanSize(att.Size)))
		parts = append(parts, part)
	}
	row := strings.Join(parts, "  ")

	hint := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"  (enter to send · ctrl+x remove last · /detach <n|name|all>)",
	)

	line := truncateText(row, a.width-4-lipgloss.Width(hint)) + hint
	return lipgloss.NewStyle().
		PaddingLeft(2).
		Width(a.width).
		Render(line)
}

// renderAttachmentCards renders the compact file cards shown under a sent
// user message: name, size, line count, and a short preview for text files;
// for images the picture itself is drawn inline (falling back to a
// dimensions chip when it can't be shown).
func (a *App) renderAttachmentCards(msg ChatMessage, t Theme, w int) string {
	if len(msg.Attachments) == 0 || w < 24 {
		return ""
	}

	var sb strings.Builder
	for _, att := range msg.Attachments {
		var meta string
		if att.Kind == "image" {
			meta = fmt.Sprintf("🖼 %s", att.Name)
			if att.Width > 0 && att.Height > 0 {
				meta += fmt.Sprintf(" · %d×%d", att.Width, att.Height)
			}
			meta += " · " + humanSize(att.Size)
		} else {
			meta = fmt.Sprintf("%s %s · %s · %d lines", attachmentIcon(att), att.Name, humanSize(att.Size), countLines(att.Text))
			if att.Truncated {
				meta += " · truncated"
			}
		}
		sb.WriteString(lipgloss.NewStyle().Foreground(t.Accent).Render(truncateText(meta, w)))

		if att.Kind == "image" {
			if img := a.renderInlineImage(att.Path, w); img != "" {
				sb.WriteString("\n" + img)
			}
		} else {
			preview := attachmentPreview(att, w-2, 2)
			if preview != "" {
				sb.WriteString("\n" + lipgloss.NewStyle().Foreground(t.Subtle).Render(preview))
			}
		}
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// attachmentPreview returns up to maxLines leading non-empty lines of the
// attachment text, each truncated to width, with an ellipsis when clipped.
func attachmentPreview(att ollama.Attachment, width int, maxLines int) string {
	if att.Kind != "text" || att.Text == "" || width < 8 {
		return ""
	}

	var lines []string
	for _, ln := range strings.Split(att.Text, "\n") {
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" {
			continue
		}
		lines = append(lines, truncateText(trimmed, width))
	}
	if len(lines) == 0 {
		return ""
	}

	ellipsis := ""
	if len(lines) > maxLines {
		ellipsis = "\n…"
	}
	return strings.Join(lines[:min(maxLines, len(lines))], "\n") + ellipsis
}

// detachPending removes pending attachments identified by a 1-based tray
// number, a (partial) file name, or "all". With no argument it lists what
// is attached. Every outcome is reported as a system message.
func (a *App) detachPending(arg string) {
	if len(a.pending) == 0 {
		a.addSystemMessage("Nothing is attached — add files with /file.")
		return
	}
	arg = strings.TrimSpace(arg)

	if arg == "" {
		a.addSystemMessage(pendingListMessage(a.pending))
		return
	}

	if strings.EqualFold(arg, "all") || arg == "*" {
		n := len(a.pending)
		a.pending = nil
		a.addSystemMessage(fmt.Sprintf("Detached %s.", plural(n, "attachment")))
		return
	}

	if n, err := strconv.Atoi(arg); err == nil {
		if n < 1 || n > len(a.pending) {
			a.addSystemMessage(fmt.Sprintf("No attachment #%d — %s attached. Run /detach to list them.", n, plural(len(a.pending), "file")))
			return
		}
		att := a.pending[n-1]
		a.pending = append(a.pending[:n-1], a.pending[n:]...)
		a.addSystemMessage("Detached " + att.Name + ".")
		return
	}

	idx, candidates, ambiguous := findPendingAttachment(a.pending, arg)
	switch {
	case ambiguous:
		a.addSystemMessage("Several attachments match " + strconv.Quote(arg) + ": " +
			strings.Join(candidates, ", ") + " — be more specific or use /detach <number>.")
	case idx < 0:
		a.addSystemMessage("No attachment matching " + strconv.Quote(arg) + " — run /detach to list what's attached.")
	default:
		att := a.pending[idx]
		a.pending = append(a.pending[:idx], a.pending[idx+1:]...)
		a.addSystemMessage("Detached " + att.Name + ".")
	}
}

// pickerDetachKey maps a digit key pressed in the file picker to a detach
// target: 1–9 detach the matching numbered tray slot and 0 detaches
// everything (matching the numbering shown on the tray chips). Returns 0
// when the key is not a detach key.
func pickerDetachKey(key string) int {
	if len(key) != 1 {
		return 0
	}
	switch c := key[0]; {
	case c >= '1' && c <= '9':
		return int(c - '0')
	case c == '0':
		return -1 // detach all
	}
	return 0
}

// findPendingAttachment resolves a name query against the pending tray:
// an exact (case-insensitive) name wins, then a unique name prefix, then a
// fuzzy subsequence match — with ties reported as ambiguous. Returns the
// index into pending, the candidate names when ambiguous, and the flag.
func findPendingAttachment(pending []ollama.Attachment, query string) (int, []string, bool) {
	lower := strings.ToLower(query)

	for i, att := range pending {
		if strings.EqualFold(att.Name, query) {
			return i, nil, false
		}
	}

	var names []string
	for _, att := range pending {
		if strings.HasPrefix(strings.ToLower(att.Name), lower) {
			names = append(names, att.Name)
		}
	}
	if len(names) == 1 {
		for i, att := range pending {
			if att.Name == names[0] {
				return i, nil, false
			}
		}
	}
	if len(names) > 1 {
		return -1, names, true
	}

	// fuzzy subsequence: a strictly best score wins, ties stay ambiguous
	type scored struct {
		idx   int
		name  string
		score int
	}
	var matches []scored
	for i, att := range pending {
		if s, ok := fuzzyScore(query, att.Name); ok {
			matches = append(matches, scored{idx: i, name: att.Name, score: s})
		}
	}
	if len(matches) == 0 {
		return -1, nil, false
	}
	best := matches[0]
	runnerUp := 0
	for _, m := range matches[1:] {
		if m.score > best.score {
			best, runnerUp = m, best.score
		} else if m.score > runnerUp {
			runnerUp = m.score
		}
	}
	if len(matches) > 1 && best.score == runnerUp {
		names = make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.name
		}
		sort.Strings(names)
		return -1, names, true
	}
	return best.idx, nil, false
}

// pendingListMessage renders the numbered pending tray as a system message
// (what /detach shows with no argument).
func pendingListMessage(pending []ollama.Attachment) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s attached:", plural(len(pending), "file")))
	for i, att := range pending {
		fmt.Fprintf(&sb, "\n  %d%s %s · %s", i+1, attachmentIcon(att), att.Name, humanSize(att.Size))
	}
	sb.WriteString("\n/detach <number|name|all> removes them")
	return sb.String()
}

// plural formats "n file/files".
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// pickerAllowedTypes returns the extensions (and well-known filenames) the
// file picker lets the user select.
func pickerAllowedTypes() []string {
	types := make([]string, 0, len(textExtensions)+len(imageExtensions)+8)
	for ext := range textExtensions {
		types = append(types, ext)
	}
	for ext := range imageExtensions {
		types = append(types, ext)
	}
	types = append(types, ".pdf", ".docx")
	types = append(types, "Makefile", "Dockerfile", "LICENSE", "README", ".gitignore", ".env")
	sort.Strings(types)
	return types
}
