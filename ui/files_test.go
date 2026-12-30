package ui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

func writeTestFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeTestPNG(t *testing.T, name string, w, h int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadAttachment(t *testing.T) {
	path := writeTestFile(t, "notes.md", "# Title\n\nsome notes\n")

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if att.Name != "notes.md" || att.Kind != "text" {
		t.Errorf("bad attachment meta: %+v", att)
	}
	if att.Text != "# Title\n\nsome notes" {
		t.Errorf("bad text: %q", att.Text)
	}
	if att.Truncated {
		t.Error("small file must not be truncated")
	}
	if att.Path != path {
		t.Errorf("path = %q, want %q", att.Path, path)
	}
}

func TestReadAttachmentExpandsHome(t *testing.T) {
	home := t.TempDir()
	testhome.Set(t, home)
	if err := os.WriteFile(filepath.Join(home, "todo.txt"), []byte("task"), 0o644); err != nil {
		t.Fatal(err)
	}

	att, err := readAttachment("~/todo.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if att.Name != "todo.txt" || att.Text != "task" {
		t.Errorf("bad attachment: %+v", att)
	}
}

func TestReadAttachmentErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := readAttachment(filepath.Join(dir, "missing.txt")); err == nil {
		t.Error("missing file should error")
	}
	if _, err := readAttachment(dir); err == nil {
		t.Error("directory should error")
	}
	if _, err := readAttachment(writeTestFile(t, "program.bin", "\x00\x01")); err == nil {
		t.Error("unsupported extension should error")
	}
}

func TestReadAttachmentTruncates(t *testing.T) {
	big := strings.Repeat("a", attachmentMaxTextSize+500)
	path := writeTestFile(t, "big.txt", big)

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !att.Truncated {
		t.Error("large file should be flagged truncated")
	}
	if len(att.Text) != attachmentMaxTextSize {
		t.Errorf("text length = %d, want %d", len(att.Text), attachmentMaxTextSize)
	}
	if att.Size != int64(len(big)) {
		t.Errorf("size = %d, want full file size %d", att.Size, len(big))
	}
}

func TestFileCommandAttachesPending(t *testing.T) {
	a := searchChatApp(t)
	path := writeTestFile(t, "notes.md", "hello world")

	a.input.SetValue("/file " + path)
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if len(a.pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(a.pending))
	}
	if a.pending[0].Name != "notes.md" {
		t.Errorf("pending name = %q", a.pending[0].Name)
	}
	if a.input.Value() != "" {
		t.Errorf("input should be cleared after /file, got %q", a.input.Value())
	}
	if !strings.Contains(stripANSI(a.View()), "notes.md") {
		t.Error("tray should show pending attachment name")
	}
}

func TestFileCommandQuotedPathWithSpaces(t *testing.T) {
	a := searchChatApp(t)
	path := writeTestFile(t, "my notes.txt", "content")

	a.input.SetValue("/file \"" + path + "\"")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if len(a.pending) != 1 || a.pending[0].Name != "my notes.txt" {
		t.Fatalf("pending = %+v", a.pending)
	}
}

func TestFileCommandDuplicateRejected(t *testing.T) {
	a := searchChatApp(t)
	path := writeTestFile(t, "notes.md", "hello")

	for i := 0; i < 2; i++ {
		a.input.SetValue("/file " + path)
		a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}

	if len(a.pending) != 1 {
		t.Fatalf("pending = %d, want 1 (dup rejected)", len(a.pending))
	}
}

func TestFileCommandNoArgOpensPicker(t *testing.T) {
	a := searchChatApp(t)

	a.input.SetValue("/file")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.state != stateFilePicker {
		t.Fatalf("state = %v, want stateFilePicker", a.state)
	}
	if cmd == nil {
		t.Fatal("picker open should return Init cmd")
	}
	view := stripANSI(a.View())
	for _, want := range []string{"attach", "esc back to chat"} {
		if !strings.Contains(view, want) {
			t.Errorf("picker view missing %q:\n%s", want, view)
		}
	}

	// esc returns to chat without attaching anything
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting {
		t.Fatalf("esc should return to chat, state = %v", a.state)
	}
	if len(a.pending) != 0 {
		t.Errorf("esc should not attach, pending = %+v", a.pending)
	}
}

func TestFileCommandErrors(t *testing.T) {
	a := searchChatApp(t)

	a.input.SetValue("/file /nonexistent/nope.txt")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "⚠") {
		t.Fatalf("expected error message, got %+v", a.messages)
	}
}

func TestCtrlXRemovesLastPending(t *testing.T) {
	a := searchChatApp(t)
	a.pending = []ollama.Attachment{
		{Name: "one.txt", Kind: "text", Text: "1"},
		{Name: "two.txt", Kind: "text", Text: "2"},
	}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	if len(a.pending) != 1 || a.pending[0].Name != "one.txt" {
		t.Fatalf("pending after ctrl+x = %+v", a.pending)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	if len(a.pending) != 0 {
		t.Fatalf("pending should be empty, got %+v", a.pending)
	}
}

func TestCtrlUClearsPending(t *testing.T) {
	a := searchChatApp(t)
	a.pending = []ollama.Attachment{{Name: "one.txt", Kind: "text"}}
	a.input.SetValue("draft")

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlU})

	if len(a.pending) != 0 {
		t.Error("ctrl+u should clear pending attachments")
	}
	if a.input.Value() != "" {
		t.Error("ctrl+u should clear input")
	}
}

func TestSendWithAttachmentsFullFlow(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t)
	content := "# Spec\n\nline one\nline two\nline three\nline four\nline five\n"
	a.input.SetValue("/file " + writeTestFile(t, "spec.md", content))
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 {
		t.Fatal("attachment not pending")
	}

	a.input.SetValue("what does this say?")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	if len(a.pending) != 0 {
		t.Error("pending should be consumed on send")
	}
	if len(a.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(a.messages))
	}
	sent := a.messages[0]
	if sent.Role != "user" || sent.Content != "what does this say?" {
		t.Errorf("bad user message: %+v", sent)
	}
	if len(sent.Attachments) != 1 || sent.Attachments[0].Name != "spec.md" {
		t.Errorf("bad attachments: %+v", sent.Attachments)
	}
	view := stripANSI(a.View())
	if !strings.Contains(view, "spec.md") {
		t.Error("transcript should render the attachment card")
	}
	if strings.Contains(view, "line four") {
		t.Error("full file content must not be dumped into the transcript")
	}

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
	for _, want := range []string{"what does this say?", `Attached file "spec.md"`, "# Spec", "line five"} {
		if !strings.Contains(userMsg.Content, want) {
			t.Errorf("request content missing %q:\n%s", want, userMsg.Content)
		}
	}
}

func TestSendAttachmentsWithoutText(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t)
	a.pending = []ollama.Attachment{{Name: "a.txt", Kind: "text", Text: "aaa", Size: 3}}

	// empty input with pending attachments must still send
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	if len(a.messages) != 1 || len(a.messages[0].Attachments) != 1 {
		t.Fatalf("expected user message with attachment, got %+v", a.messages)
	}

	var reqBody struct {
		Messages []ollama.Message `json:"messages"`
	}
	raw, _ := json.Marshal(chatReq)
	json.Unmarshal(raw, &reqBody)
	last := reqBody.Messages[len(reqBody.Messages)-1]
	if !strings.Contains(last.Content, "Attached file \"a.txt\"") {
		t.Errorf("attachment context missing from request: %q", last.Content)
	}
}

func TestAttachmentPersistenceRoundTrip(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "hi", Attachments: []ollama.Attachment{
			{Path: "/tmp/x.md", Name: "x.md", Size: 12, Kind: "text", Text: "x content"},
		}},
		{Role: "assistant", Content: "hello"},
	}

	saved := a.messagesForSave()
	if len(saved) != 2 || len(saved[0].Attachments) != 1 {
		t.Fatalf("attachments lost on save: %+v", saved)
	}

	restored := messagesFromSession(saved)
	if len(restored) != 2 || len(restored[0].Attachments) != 1 {
		t.Fatalf("attachments lost on restore: %+v", restored)
	}
	att := restored[0].Attachments[0]
	if att.Name != "x.md" || att.Text != "x content" || att.Kind != "text" {
		t.Errorf("bad restored attachment: %+v", att)
	}

	// API rebuild from the restored message must include the file text
	api := a.buildAPIMessages()
	if !strings.Contains(api[0].Content, "x content") {
		t.Errorf("attachment text missing from API messages: %q", api[0].Content)
	}
}

func TestAttachmentSurvivesSessionSaveLoad(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "summarize", Attachments: []ollama.Attachment{
			{Path: "/tmp/y.txt", Name: "y.txt", Size: 4, Kind: "text", Text: "data"},
		}},
	}

	if err := storage.SaveSession(a.chatModel, a.messagesForSave(), ""); err != nil {
		t.Fatal(err)
	}
	hist, err := storage.LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(hist.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(hist.Sessions))
	}
	msgs := hist.Sessions[0].Messages
	if len(msgs) != 1 || len(msgs[0].Attachments) != 1 || msgs[0].Attachments[0].Text != "data" {
		t.Fatalf("attachment lost through storage: %+v", msgs)
	}
}

func TestAttachmentContextFencesNestedBackticks(t *testing.T) {
	path := writeTestFile(t, "readme.md", "before\n```\ncode\n```\nafter\n")
	att, err := readAttachment(path)
	if err != nil {
		t.Fatal(err)
	}

	ctx := attachmentContext(ChatMessage{Attachments: []ollama.Attachment{att}})

	if !strings.Contains(ctx, "````md\nbefore\n```\ncode\n```\nafter\n````") {
		t.Errorf("inner triple-backtick fence not preserved:\n%s", ctx)
	}
}

func TestAttachmentContextEmpty(t *testing.T) {
	if got := attachmentContext(ChatMessage{}); got != "" {
		t.Errorf("no attachments should yield empty context, got %q", got)
	}
	if got := attachmentContext(ChatMessage{Attachments: []ollama.Attachment{{Kind: "text"}}}); got != "" {
		t.Errorf("attachment without text should yield empty context, got %q", got)
	}
}

func TestRegenerateKeepsAttachments(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t)
	atts := []ollama.Attachment{{Name: "z.txt", Kind: "text", Text: "zzz", Size: 3}}
	a.messages = []ChatMessage{
		{Role: "user", Content: "q", Attachments: atts},
		{Role: "assistant", Content: "old answer"},
	}

	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	_ = cmd()

	if len(a.messages) != 1 || len(a.messages[0].Attachments) != 1 {
		t.Fatalf("regenerate should re-send user message with attachments: %+v", a.messages)
	}

	var reqBody struct {
		Messages []ollama.Message `json:"messages"`
	}
	raw, _ := json.Marshal(chatReq)
	json.Unmarshal(raw, &reqBody)
	last := reqBody.Messages[len(reqBody.Messages)-1]
	if !strings.Contains(last.Content, "zzz") {
		t.Errorf("attachment text missing from regenerate request: %q", last.Content)
	}
}

func TestNewChatClearsPending(t *testing.T) {
	a := searchChatApp(t)
	a.pending = []ollama.Attachment{{Name: "one.txt", Kind: "text"}}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlN})

	if len(a.pending) != 0 {
		t.Error("new chat should clear pending attachments")
	}
}

func TestFileInCommandListAndHelp(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c == "/file" {
			found = true
		}
	}
	if !found {
		t.Error("/file missing from slashCommands")
	}

	a := newTestApp(t)
	a.state = stateChatting
	a.showHelp = true
	view := stripANSI(a.View())
	if !strings.Contains(view, "/file") {
		t.Error("help panel missing /file")
	}
	// the help modal is scrollable; ctrl+x sits in the key section below
	// the commands, so scroll to the bottom and re-check
	a.modalScroll = a.modalScrollMax
	view = stripANSI(a.View())
	if !strings.Contains(view, "ctrl+x") {
		t.Error("help panel missing ctrl+x")
	}
}

func TestFileTabCompletion(t *testing.T) {
	a := searchChatApp(t)

	a.input.SetValue("/fi")
	a.Update(tea.KeyMsg{Type: tea.KeyTab})

	if a.input.Value() != "/file " {
		t.Errorf("tab completion = %q, want %q", a.input.Value(), "/file ")
	}
}

func TestHumanSize(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{512, "512 B"},
		{2048, "2.0 KB"},
		{5 * 1024 * 1024, "5.0 MB"},
	}
	for _, c := range cases {
		if got := humanSize(c.n); got != c.want {
			t.Errorf("humanSize(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestReadImageAttachment(t *testing.T) {
	path := writeTestPNG(t, "cat.png", 3, 2)

	att, err := readAttachment(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if att.Kind != "image" {
		t.Errorf("kind = %q, want image", att.Kind)
	}
	if att.Width != 3 || att.Height != 2 {
		t.Errorf("dims = %d×%d, want 3×2", att.Width, att.Height)
	}
	if att.Text != "" {
		t.Errorf("image attachment must not carry text, got %q", att.Text)
	}
	if att.Name != "cat.png" || att.Size == 0 {
		t.Errorf("bad meta: %+v", att)
	}
}

func TestImageAttachmentTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(attachmentMaxImageSize + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if _, err := readAttachment(path); err == nil {
		t.Error("oversized image should error")
	}
}

func TestImageAttachmentSendFlow(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t)
	a.chatModel = "llava:13b"

	png := writeTestPNG(t, "cat.png", 3, 2)
	att, err := readAttachment(png)
	if err != nil {
		t.Fatal(err)
	}
	a.pending = []ollama.Attachment{att}

	a.input.SetValue("what is in this picture?")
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
	if len(userMsg.Images) != 1 {
		t.Fatalf("images = %d, want 1", len(userMsg.Images))
	}

	data, err := base64.StdEncoding.DecodeString(userMsg.Images[0])
	if err != nil {
		t.Fatalf("image is not valid base64: %v", err)
	}
	orig, _ := os.ReadFile(png)
	if !bytes.Equal(data, orig) {
		t.Error("decoded image bytes differ from the original file")
	}

	if !strings.Contains(userMsg.Content, `[Attached image "cat.png"`) {
		t.Errorf("content missing image mention: %q", userMsg.Content)
	}

	// llava looks vision-capable: no warning expected
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "may not support images") {
			t.Error("vision warning should not appear for llava")
		}
	}
}

func TestVisionModelWarning(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t) // chatModel = llama3.2, not vision
	a.pending = []ollama.Attachment{{Name: "cat.png", Kind: "image", Size: 100}}

	a.input.SetValue("describe this")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	warned := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "may not support images") {
			warned = true
		}
	}
	if !warned {
		t.Error("expected a soft warning for images with a non-vision model")
	}
}

func TestLooksLikeVisionModel(t *testing.T) {
	vision := []string{
		"llava:13b", "bakllava:7b", "llama3.2-vision:11b",
		"qwen2.5-vl:7b", "gemma3:12b", "minicpm-v:8b",
		"moondream:1.8b", "pixtral:12b", "gpt-oss:20b",
	}
	for _, m := range vision {
		if !looksLikeVisionModel(m) {
			t.Errorf("%s should look vision-capable", m)
		}
	}
	textOnly := []string{"llama3.2:3b", "deepseek-r1:14b", "mistral:7b", "qwen2.5-coder:7b", "gemma2:9b"}
	for _, m := range textOnly {
		if looksLikeVisionModel(m) {
			t.Errorf("%s should not look vision-capable", m)
		}
	}
}

func TestMissingImageNotice(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "look", Attachments: []ollama.Attachment{
			{Path: "/nonexistent/dir/cat.png", Name: "cat.png", Kind: "image", Width: 3, Height: 2},
		}},
	}

	msgs := a.buildAPIMessages()

	if len(msgs) < 1 || len(msgs[0].Images) != 0 {
		t.Errorf("missing file should produce no images, got %+v", msgs)
	}
	if !strings.Contains(msgs[0].Content, `[Attached image "cat.png"`) {
		t.Errorf("image mention should stay in content: %q", msgs[0].Content)
	}

	notified := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "cat.png") && strings.Contains(m.Content, "no longer available") {
			notified = true
		}
	}
	if !notified {
		t.Errorf("expected missing-image system notice, got %+v", a.messages)
	}
}

func TestImagesNotPersistedInSession(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "look", Attachments: []ollama.Attachment{
			{Path: "/tmp/cat.png", Name: "cat.png", Size: 100, Kind: "image", Width: 3, Height: 2},
		}},
	}

	if err := storage.SaveSession(a.chatModel, a.messagesForSave(), ""); err != nil {
		t.Fatal(err)
	}

	hist, err := storage.LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(hist)
	if strings.Contains(string(raw), `"images"`) || strings.Contains(string(raw), `"Images"`) {
		t.Error("base64 image payloads must never be persisted to history.json")
	}
	msgs := hist.Sessions[0].Messages
	if len(msgs) != 1 || len(msgs[0].Attachments) != 1 || msgs[0].Attachments[0].Name != "cat.png" {
		t.Fatalf("image metadata lost through storage: %+v", msgs)
	}
}

func TestImageAttachmentCard(t *testing.T) {
	a := searchChatApp(t)
	msg := ChatMessage{Attachments: []ollama.Attachment{
		{Name: "cat.png", Kind: "image", Size: 2048, Width: 1280, Height: 720},
	}}
	cards := stripANSI(a.renderAttachmentCards(msg, CurrentTheme, 60))
	for _, want := range []string{"cat.png", "1280×720", "2.0 KB"} {
		if !strings.Contains(cards, want) {
			t.Errorf("image card missing %q: %s", want, cards)
		}
	}
}

func TestFilePickerSelectFlow(t *testing.T) {
	testhome.Set(t, t.TempDir())
	a := NewApp()
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "notes.md"), []byte("picker notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "todo.txt"), []byte("task"), 0o644); err != nil {
		t.Fatal(err)
	}
	// NewApp creates ~/.prettylama. The picker hides dot-folders on Unix but
	// not on Windows (it uses the hidden attribute there), where it would be
	// listed first and enter would open it; remove it so the listing is the
	// same everywhere.
	if err := os.RemoveAll(filepath.Join(home, ".prettylama")); err != nil {
		t.Fatal(err)
	}

	a.input.SetValue("/file")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if a.state != stateFilePicker {
		t.Fatal("/file with no arg should open the picker")
	}

	// feed the Init cmd's directory listing back into the model
	a.Update(cmd())

	view := stripANSI(a.View())
	if !strings.Contains(view, "notes.md") || !strings.Contains(view, "todo.txt") {
		t.Fatalf("picker should list home files:\n%s", view)
	}

	// files sort alphabetically: notes.md is first
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 || a.pending[0].Name != "notes.md" {
		t.Fatalf("enter should attach the selected file, pending = %+v", a.pending)
	}
	if a.state != stateFilePicker {
		t.Error("picker should stay open for multi-select")
	}

	// duplicate selection is rejected
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 {
		t.Fatalf("duplicate attach should be rejected, pending = %+v", a.pending)
	}

	// move down and attach the second file
	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 2 || a.pending[1].Name != "todo.txt" {
		t.Fatalf("second attach failed, pending = %+v", a.pending)
	}

	// esc returns to chat with the tray populated
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting {
		t.Fatal("esc should return to chat")
	}
	if !strings.Contains(stripANSI(a.View()), "todo.txt") {
		t.Error("tray should show picked attachments back in chat")
	}
}
