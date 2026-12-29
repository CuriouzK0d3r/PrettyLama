package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// pngFixture encodes a tiny w×h PNG so the paste path has real bytes.
func pngFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withStubClipboard swaps the platform capture for a stub and restores it.
func withStubClipboard(t *testing.T, fn func() ([]byte, error)) {
	t.Helper()
	orig := clipboardImage
	clipboardImage = fn
	t.Cleanup(func() { clipboardImage = orig })
}

// TestPasteAttachesClipboardImage verifies /paste stores the image under
// ~/.prettylama/paste/ and drops it into the tray with sniffed dimensions.
func TestPasteAttachesClipboardImage(t *testing.T) {
	withStubClipboard(t, func() ([]byte, error) { return pngFixture(t, 3, 2), nil })

	a := searchChatApp(t)
	a.input.SetValue("/paste")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if len(a.pending) != 1 {
		t.Fatalf("pending attachments = %d, want 1", len(a.pending))
	}
	att := a.pending[0]
	if att.Kind != "image" || att.Width != 3 || att.Height != 2 {
		t.Errorf("attachment = %+v, want a 3×2 image", att)
	}
	if att.Path == "" {
		t.Error("pasted image needs a stable path (sessions re-read it)")
	}
	if _, err := os.Stat(att.Path); err != nil {
		t.Errorf("pasted image not written: %v", err)
	}
	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, ".prettylama", "paste"); filepath.Dir(att.Path) != want {
		t.Errorf("stored in %q, want %q", filepath.Dir(att.Path), want)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "Pasted image 3×2 attached") {
		t.Errorf("missing attach notice: %q", msg)
	}
}

// TestPasteReportsMissingImage verifies the no-image-on-clipboard error.
func TestPasteReportsMissingImage(t *testing.T) {
	withStubClipboard(t, func() ([]byte, error) { return nil, errNoClipboardImage })

	a := searchChatApp(t)
	a.input.SetValue("/paste")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if len(a.pending) != 0 {
		t.Errorf("nothing should attach, got %d", len(a.pending))
	}
	if msg := lastSystem(a); !strings.Contains(msg, "no image on the clipboard") {
		t.Errorf("expected the empty-clipboard note, got %q", msg)
	}
}

// TestPasteNormalizesNonPNG verifies a decodable non-PNG payload (e.g. a
// TIFF screenshot or a copied GIF) is re-encoded to PNG before storage.
func TestPasteNormalizesNonPNG(t *testing.T) {
	var gifBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := gif.Encode(&gifBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	withStubClipboard(t, func() ([]byte, error) { return gifBuf.Bytes(), nil })

	a := searchChatApp(t)
	a.input.SetValue("/paste")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if len(a.pending) != 1 {
		t.Fatalf("pending attachments = %d, want 1", len(a.pending))
	}
	data, err := os.ReadFile(a.pending[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Errorf("stored clipboard image is not PNG: first bytes %x", data[:8])
	}
}

// TestPasteRejectsGarbage verifies undecodable clipboard bytes fail
// cleanly without attaching anything.
func TestPasteRejectsGarbage(t *testing.T) {
	withStubClipboard(t, func() ([]byte, error) { return []byte("not an image at all"), nil })

	a := searchChatApp(t)
	a.input.SetValue("/paste")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if len(a.pending) != 0 {
		t.Errorf("nothing should attach, got %d", len(a.pending))
	}
	if msg := lastSystem(a); !strings.Contains(msg, "Paste failed") {
		t.Errorf("expected the decode-failure note, got %q", msg)
	}
}

// TestPasteRefusedWhileStreaming keeps the tray untouched mid-reply.
func TestPasteRefusedWhileStreaming(t *testing.T) {
	chatTestServer(t, []string{"x"}, nil)
	a := searchChatApp(t)
	a.input.SetValue("hi")
	a.sendMessage()

	a.input.SetValue("/paste")
	cmd := a.SlashCommand()
	if cmd != nil {
		runCmd(a, cmd)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "Wait for the current reply") {
		t.Errorf("expected the wait notice, got %q", msg)
	}

	drainStream(a)
}

// TestAltCtrlVPasteBinding verifies the key chord runs the same command.
// Terminals deliver ctrl+alt+v as alt+ctrl+v (bubbletea renders the alt
// modifier first).
func TestAltCtrlVPasteBinding(t *testing.T) {
	withStubClipboard(t, func() ([]byte, error) { return nil, errors.New("stop here") })

	a := searchChatApp(t)
	cmd := a.handleChatKeys(tea.KeyMsg{Type: tea.KeyCtrlV, Alt: true})
	if cmd == nil {
		t.Fatal("alt+ctrl+v should return a command")
	}
	runCmd(a, cmd)
	if msg := lastSystem(a); !strings.Contains(msg, "Paste failed") {
		t.Errorf("expected the paste error via key binding, got %q", msg)
	}
}
