package ui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// buildTestPDFStream assembles a minimal single-page PDF whose content
// stream is stream, computing the xref offsets as objects are appended so
// the parser can resolve every reference.
func buildTestPDFStream(stream string) []byte {
	var buf bytes.Buffer
	offsets := make([]int, 6) // 1-based object numbers

	writeObj := func(num int, body string) {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}

	buf.WriteString("%PDF-1.4\n")
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] "+
		"/Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>")
	writeObj(4, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	xrefOff := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	buf.WriteString("trailer\n<< /Size 6 /Root 1 0 R >>\n")
	fmt.Fprintf(&buf, "startxref\n%d\n%%%%EOF\n", xrefOff)
	return buf.Bytes()
}

// buildTestPDF builds a PDF showing a single text line.
func buildTestPDF(text string) []byte {
	return buildTestPDFStream(fmt.Sprintf("BT /F1 24 Tf 72 720 Td (%s) Tj ET", text))
}

func writeTestPDF(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadPDFAttachment(t *testing.T) {
	path := writeTestPDF(t, "doc.pdf", buildTestPDF("Hello PrettyLama"))

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if att.Kind != "text" {
		t.Errorf("kind = %q, want text (PDF text flows through the text pipeline)", att.Kind)
	}
	if att.Name != "doc.pdf" || att.Path != path {
		t.Errorf("bad meta: %+v", att)
	}
	if !strings.Contains(att.Text, "Hello PrettyLama") {
		t.Errorf("extracted text missing sentence: %q", att.Text)
	}
	if att.Truncated {
		t.Error("small PDF must not be truncated")
	}
}

func TestReadPDFAttachmentTruncates(t *testing.T) {
	text := strings.Repeat("abc ", attachmentMaxTextSize)
	path := writeTestPDF(t, "big.pdf", buildTestPDF(text))

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !att.Truncated {
		t.Error("large PDF should be flagged truncated")
	}
	if len(att.Text) != attachmentMaxTextSize {
		t.Errorf("text length = %d, want %d", len(att.Text), attachmentMaxTextSize)
	}
	if att.Size <= attachmentMaxTextSize {
		t.Errorf("size = %d, want the full PDF size", att.Size)
	}
}

func TestReadPDFAttachmentNoText(t *testing.T) {
	// a page whose content stream draws but never shows text
	path := writeTestPDF(t, "empty.pdf", buildTestPDFStream("1 0 0 RG 2 w"))

	_, err := readAttachment(path)
	if err == nil {
		t.Fatal("text-free PDF should error")
	}
	if !strings.Contains(err.Error(), "no readable text") {
		t.Errorf("error should explain the empty extraction: %v", err)
	}
}

func TestReadPDFAttachmentTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "huge.pdf")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(attachmentMaxPDFSize + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()

	_, err = readAttachment(path)
	if err == nil {
		t.Fatal("oversized PDF should error")
	}
	if !strings.Contains(err.Error(), "capped") {
		t.Errorf("error should mention the cap: %v", err)
	}
}

func TestReadAttachmentCorruptPDF(t *testing.T) {
	path := writeTestFile(t, "broken.pdf", "this is definitely not a pdf")

	if _, err := readAttachment(path); err == nil {
		t.Error("corrupt PDF should error")
	}
}

func TestPDFIsAttachableAndSelectable(t *testing.T) {
	if !isAttachableFile("report.pdf") {
		t.Error(".pdf should be attachable")
	}
	if !isPDFFile("Report.PDF") {
		t.Error("extension match should be case-insensitive")
	}
	if isPDFFile("report.txt") {
		t.Error("txt must not be treated as pdf")
	}

	found := false
	for _, ext := range pickerAllowedTypes() {
		if ext == ".pdf" {
			found = true
		}
	}
	if !found {
		t.Error("picker AllowedTypes missing .pdf")
	}
}

func TestAttachmentIconPDF(t *testing.T) {
	if got := attachmentIcon(ollama.Attachment{Name: "doc.pdf", Kind: "text"}); got != "📕" {
		t.Errorf("pdf icon = %q, want 📕", got)
	}
	if got := attachmentIcon(ollama.Attachment{Name: "notes.md", Kind: "text"}); got != "📎" {
		t.Errorf("text icon = %q, want 📎", got)
	}
}

func TestPDFAttachmentCardAndContext(t *testing.T) {
	a := searchChatApp(t)
	att := ollama.Attachment{
		Path: "/tmp/doc.pdf", Name: "doc.pdf", Size: 4096, Kind: "text",
		Text: "pdf body text",
	}
	msg := ChatMessage{Attachments: []ollama.Attachment{att}}

	cards := stripANSI(a.renderAttachmentCards(msg, CurrentTheme, 60))
	for _, want := range []string{"📕", "doc.pdf", "pdf body text"} {
		if !strings.Contains(cards, want) {
			t.Errorf("pdf card missing %q: %s", want, cards)
		}
	}

	ctx := attachmentContext(msg)
	if !strings.Contains(ctx, "Attached file \"doc.pdf\"") || !strings.Contains(ctx, "pdf body text") {
		t.Errorf("pdf text missing from prompt context: %q", ctx)
	}
}
