package ui

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// attachmentMaxDOCXSize caps the size of Word documents that may be
// attached. Mirrors the PDF cap: .docx files are ZIP containers that
// typically compress well, so 20 MB is generous.
const attachmentMaxDOCXSize = 20 * 1024 * 1024

// isDOCXFile reports whether path looks like a Word document.
func isDOCXFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".docx")
}

// w namespace prefix used when decoding word/document.xml. Field-local
// names are what matter; the namespace URI is bound in the decode step.
type wDocument struct {
	Body wBody `xml:"body"`
}

type wBody struct {
	Paragraphs []wParagraph `xml:"p"`
}

type wParagraph struct {
	Runs []wRun `xml:"r"`
}

type wRun struct {
	Texts []wText `xml:"t"`
}

type wText struct {
	Value string `xml:",chardata"`
}

// readDOCXAttachment extracts the text of a Word document into a text
// attachment. The extracted text flows through the regular text-attachment
// pipeline (inline persistence, preview cards, prompt context), capped at
// attachmentMaxTextSize like any other text file. Paragraphs become lines;
// tabs and line/section breaks within a paragraph become spaces.
func readDOCXAttachment(path string, info os.FileInfo) (ollama.Attachment, error) {
	if info.Size() > attachmentMaxDOCXSize {
		return ollama.Attachment{}, fmt.Errorf("%s is %s — Word documents are capped at %s",
			filepath.Base(path), humanSize(info.Size()), humanSize(attachmentMaxDOCXSize))
	}

	att := ollama.Attachment{
		Path: path,
		Name: filepath.Base(path),
		Size: info.Size(),
		Kind: "text",
	}

	f, err := zip.OpenReader(path)
	if err != nil {
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: not a valid Word document (%v)", att.Name, err)
	}
	defer f.Close()

	var docXML io.ReadCloser
	for _, zf := range f.File {
		if zf.Name == "word/document.xml" {
			rc, err := zf.Open()
			if err != nil {
				return ollama.Attachment{}, fmt.Errorf("cannot read %s: %v", att.Name, err)
			}
			defer rc.Close()
			docXML = rc
			break
		}
	}
	if docXML == nil {
		return ollama.Attachment{}, fmt.Errorf("%s is not a valid Word document — word/document.xml missing", att.Name)
	}

	text, err := extractDOCXText(docXML)
	if err != nil {
		return ollama.Attachment{}, fmt.Errorf("cannot read %s: %v", att.Name, err)
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return ollama.Attachment{}, fmt.Errorf("%s has no readable text — it may contain only images or tracked shapes", att.Name)
	}

	if len(text) > attachmentMaxTextSize {
		text = text[:attachmentMaxTextSize]
		att.Truncated = true
	}
	att.Text = strings.TrimRight(text, "\n")

	return att, nil
}

// extractDOCXText decodes word/document.xml and renders each paragraph as a
// line, joining the run texts within it. Elements that act like spaces or
// breaks inside a paragraph (w:tab, w:br, w:cr) are treated as whitespace.
// A decode failure (truncated or non-XML payload) is an error, mirroring the
// PDF path's strictness; individual unreadable *characters* (control codes
// stripped below) do not fail the document.
func extractDOCXText(r io.Reader) (string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	var doc wDocument
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	if err := dec.Decode(&doc); err != nil {
		return "", err
	}

	var sb strings.Builder
	for _, p := range doc.Body.Paragraphs {
		for _, run := range p.Runs {
			for _, t := range run.Texts {
				sb.WriteString(cleanDOCTXText(t.Value))
			}
		}
		sb.WriteByte('\n')
	}
	// Collapse runs of blank lines so an airy document stays compact.
	return strings.TrimSpace(collapseBlankLines(sb.String())), nil
}

// cleanDOCTXText strips control characters XML kept as chardata and
// normalizes inner whitespace: carriage returns and vertical tabs collapse
// to the enclosing document's line model.
func cleanDOCTXText(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 && c != '\t' {
			b = append(b, ' ')
			continue
		}
		b = append(b, c)
	}
	return string(b)
}

// collapseBlankLines squashes 2+ consecutive newlines to one, mirroring the
// PDF extractor's tolerance of airy layouts.
func collapseBlankLines(s string) string {
	var out []rune
	prevNL := false
	for _, r := range s {
		if r == '\n' {
			if prevNL {
				continue
			}
			prevNL = true
		} else {
			prevNL = false
		}
		out = append(out, r)
	}
	return string(out)
}
