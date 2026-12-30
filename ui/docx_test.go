package ui

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// buildTestDOCX assembles a minimal .docx (a ZIP with a word/document.xml
// part) whose paragraphs render exactly as passed. Multi-line strings in an
// item become one paragraph each.
func buildTestDOCX(paragraphs []string) []byte {
	var doc bytes.Buffer
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	doc.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		doc.WriteString(`<w:p><w:r><w:t>`)
		// minimal escaping for the fixture
		doc.WriteString(strings.ReplaceAll(strings.ReplaceAll(p, "&", "&amp;"), "<", "&lt;"))
		doc.WriteString(`</w:t></w:r></w:p>`)
	}
	doc.WriteString(`</w:body></w:document>`)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		panic(err)
	}
	w.Write(doc.Bytes())
	// A typical side-car part to prove selection by name, not order.
	other, _ := zw.Create("docProps/core.xml")
	other.Write([]byte(`<?xml version="1.0"?><cp:coreProperties xmlns:cp="x"/>`))
	zw.Close()
	return zipBuf.Bytes()
}

func writeTestDOCX(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadDOCXAttachment(t *testing.T) {
	path := writeTestDOCX(t, "report.docx", buildTestDOCX([]string{
		"Quarterly report",
		"Revenue is up & costs < budget",
		"",
		"Conclusion: ship it",
	}))

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("attach docx: %v", err)
	}
	if att.Kind != "text" {
		t.Errorf("docx should flow through the text pipeline, kind=%q", att.Kind)
	}
	if att.Name != "report.docx" {
		t.Errorf("name = %q", att.Name)
	}
	for _, want := range []string{"Quarterly report", "Revenue is up & costs < budget", "ship it"} {
		if !strings.Contains(att.Text, want) {
			t.Errorf("text missing %q in %q", want, att.Text)
		}
	}
	if strings.Count(att.Text, "\n") != 2 {
		t.Errorf("expected 3 non-empty lines (2 separators), got %d: %q", strings.Count(att.Text, "\n"), att.Text)
	}
}

func TestReadDOCXInvalidZip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.docx")
	if err := os.WriteFile(path, []byte("definitely not a zip file"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readAttachment(path)
	if err == nil || !strings.Contains(err.Error(), "not a valid Word document") {
		t.Fatalf("expected not-a-zip error, got %v", err)
	}
}

func TestReadDOCXMissingDocumentXML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.docx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("readme.txt")
	w.Write([]byte("not a word doc"))
	zw.Close()
	f.Close()

	_, err = readAttachment(path)
	if err == nil || !strings.Contains(err.Error(), "word/document.xml missing") {
		t.Fatalf("expected missing document.xml error, got %v", err)
	}
}

func TestReadDOCXEmptyText(t *testing.T) {
	path := writeTestDOCX(t, "blank.docx", buildTestDOCX(nil))
	_, err := readAttachment(path)
	if err == nil || !strings.Contains(err.Error(), "no readable text") {
		t.Fatalf("expected empty-text error, got %v", err)
	}
}

func TestDOCXAttachableAndSelectable(t *testing.T) {
	if !isAttachableFile("report.docx") {
		t.Error(".docx should be attachable")
	}
	if !isDOCXFile("Report.DOCX") {
		t.Error("extension match should be case-insensitive")
	}
	if isDOCXFile("report.txt") {
		t.Error("txt must not be treated as docx")
	}
	found := false
	for _, t2 := range pickerAllowedTypes() {
		if t2 == ".docx" {
			found = true
		}
	}
	if !found {
		t.Error("picker should allow .docx")
	}
}

func TestDOCXSendsThroughChatPipeline(t *testing.T) {
	testhome.Set(t, t.TempDir())
	var chatReq map[string]any
	chatTestServer(t, []string{"got the doc"}, &chatReq)

	path := writeTestDOCX(t, "plan.docx", buildTestDOCX([]string{"Step one: read the file", "Step two: write tests"}))
	a := searchChatApp(t)

	a.input.SetValue("/file " + path)
	a.SlashCommand()
	if len(a.pending) != 1 {
		t.Fatalf("docx not attached: %+v", a.pending)
	}

	a.input.SetValue("summarize this plan")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	var reqBody struct {
		Messages []ollama.Message `json:"messages"`
	}
	raw, _ := json.Marshal(chatReq)
	json.Unmarshal(raw, &reqBody)

	var userMsg *ollama.Message
	for i := range reqBody.Messages {
		if reqBody.Messages[i].Role == "user" {
			userMsg = &reqBody.Messages[i]
		}
	}
	if userMsg == nil {
		t.Fatal("no user message in chat request")
	}
	if !strings.Contains(userMsg.Content, "Step one: read the file") {
		t.Errorf("docx text missing from prompt content: %q", userMsg.Content[:min(400, len(userMsg.Content))])
	}
	if !strings.Contains(userMsg.Content, `Attached file "plan.docx"`) {
		t.Errorf("content missing docx mention: %q", userMsg.Content)
	}
}

func TestAttachmentIconDOCX(t *testing.T) {
	if got := attachmentIcon(ollama.Attachment{Name: "doc.docx", Kind: "text"}); got != "📘" {
		t.Errorf("docx icon = %q, want 📘", got)
	}
}
