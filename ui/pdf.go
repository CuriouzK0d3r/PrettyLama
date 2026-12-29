package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	"github.com/ledongthuc/pdf"
)

// attachmentMaxPDFSize caps the size of PDF files that may be attached.
const attachmentMaxPDFSize = 20 * 1024 * 1024

// isPDFFile reports whether path looks like a PDF document.
func isPDFFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".pdf")
}

// readPDFAttachment extracts the text of a PDF document into a text
// attachment. The extracted text flows through the regular text-attachment
// pipeline (inline persistence, preview cards, prompt context), capped at
// attachmentMaxTextSize like any other text file.
func readPDFAttachment(path string, info os.FileInfo) (ollama.Attachment, error) {
	if info.Size() > attachmentMaxPDFSize {
		return ollama.Attachment{}, fmt.Errorf("%s is %s — PDFs are capped at %s",
			filepath.Base(path), humanSize(info.Size()), humanSize(attachmentMaxPDFSize))
	}

	att := ollama.Attachment{
		Path: path,
		Name: filepath.Base(path),
		Size: info.Size(),
		Kind: "text",
	}

	f, r, err := pdf.Open(path)
	if err != nil {
		if isEncryptedPDFError(err) {
			return ollama.Attachment{}, fmt.Errorf("%s is password-protected — PrettyLama can't read encrypted PDFs", att.Name)
		}
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: %v", att.Name, err)
	}
	defer f.Close()

	text, err := extractPDFText(r)
	if err != nil {
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: %v", att.Name, err)
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return ollama.Attachment{}, fmt.Errorf("%s has no readable text — it may be a scanned (image-only) PDF", att.Name)
	}

	if len(text) > attachmentMaxTextSize {
		text = text[:attachmentMaxTextSize]
		att.Truncated = true
	}
	att.Text = strings.TrimRight(text, "\n")

	return att, nil
}

// extractPDFText pulls the plain text out of every page. Page-level decode
// failures are skipped (a single broken page shouldn't sink the attachment);
// an all-pages-failed document yields empty text, which the caller reports
// as "no readable text".
func extractPDFText(r *pdf.Reader) (string, error) {
	var sb strings.Builder
	pages := r.NumPage()
	for i := 1; i <= pages; i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue
		}
		sb.WriteString(text)
		if sb.Len() > attachmentMaxTextSize {
			break
		}
	}
	return sb.String(), nil
}

// isEncryptedPDFError recognizes the password prompt error the pdf library
// raises for encrypted documents.
func isEncryptedPDFError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "password") || strings.Contains(msg, "encrypt")
}
