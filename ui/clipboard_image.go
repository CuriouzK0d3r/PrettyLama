package ui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "golang.org/x/image/tiff"

	tea "github.com/charmbracelet/bubbletea"
)

// Clipboard image paste: /paste (or ctrl+alt+v) grabs whatever image sits on
// the system clipboard, normalizes it to PNG, stores it under
// ~/.prettylama/paste/ and drops it into the attachment tray so it sends
// with the next message. Capture is best-effort through each platform's
// tooling — no cgo, no extra Go dependencies.

// errNoClipboardImage reports an empty clipboard (no image on it).
var errNoClipboardImage = errors.New("no image on the clipboard — copy or screenshot one first")

// clipboardImage returns the clipboard image's raw bytes (PNG preferred,
// TIFF/JPEG accepted). Variable so tests can stub the platform capture,
// mirroring voice.SpeakCommand.
var clipboardImage = clipboardImageFromOS

func clipboardImageFromOS() ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		return clipboardImageDarwin()
	case "linux":
		return clipboardImageLinux()
	case "windows":
		return clipboardImageWindows()
	default:
		return nil, fmt.Errorf("clipboard images are not supported on %s yet", runtime.GOOS)
	}
}

// clipboardImageDarwin reads the pasteboard via osascript (JXA): the PNG
// type is preferred, screenshots land as TIFF and are re-encoded later.
// The image travels as base64 text because osascript cannot write binary
// cleanly to stdout.
func clipboardImageDarwin() ([]byte, error) {
	const script = `ObjC.import('AppKit');
var pb = $.NSPasteboard.generalPasteboard;
var d = pb.dataForType($.NSPasteboardTypePNG);
if (d.isNil()) { d = pb.dataForType($.NSPasteboardTypeTIFF); }
function out() {
	if (d.isNil()) { return 'NONE'; }
	return d.base64EncodedStringWithOptions(0).js;
}
out();`
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).Output()
	if err != nil {
		return nil, fmt.Errorf("osascript failed: %w", err)
	}
	b64 := strings.TrimSpace(string(out))
	if b64 == "" || b64 == "NONE" {
		return nil, errNoClipboardImage
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("clipboard data could not be decoded: %w", err)
	}
	return data, nil
}

// clipboardImageLinux tries wl-paste (Wayland) then xclip (X11), asking
// each for PNG bytes. A failing tool falls through; when neither is
// installed the user gets an actionable hint.
func clipboardImageLinux() ([]byte, error) {
	type tool struct {
		name string
		args []string
	}
	tools := []tool{
		{"wl-paste", []string{"-t", "image/png"}},
		{"xclip", []string{"-selection", "clipboard", "-t", "image/png", "-o"}},
	}
	installed := false
	for _, t := range tools {
		if _, err := exec.LookPath(t.name); err != nil {
			continue
		}
		installed = true
		out, err := exec.Command(t.name, t.args...).Output()
		if err != nil || len(out) == 0 {
			continue // clipboard holds no image (or the tool errored) — try the next
		}
		return out, nil
	}
	if !installed {
		return nil, errors.New("wl-paste or xclip is required to read clipboard images (e.g. apt install xclip)")
	}
	return nil, errNoClipboardImage
}

// clipboardImageWindows asks PowerShell to save the clipboard image to a
// temp file via GetImage/ImageFormat.Png, then reads it back.
func clipboardImageWindows() ([]byte, error) {
	const script = `Add-Type -AssemblyName System.Windows.Forms;
$img = [System.Windows.Forms.Clipboard]::GetImage();
if ($null -eq $img) { 'NONE' } else {
  $p = Join-Path $env:TEMP 'prettylama-clip.png';
  $img.Save($p, [System.Drawing.Imaging.ImageFormat]::Png);
  $p
}`
	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("powershell failed: %w", err)
	}
	path := strings.TrimSpace(string(out))
	if path == "" || path == "NONE" {
		return nil, errNoClipboardImage
	}
	return os.ReadFile(path)
}

// normalizeClipboardPNG returns PNG bytes: PNG passes through unchanged,
// other decodable formats (TIFF from macOS screenshots, JPEG) are
// re-encoded.
func normalizeClipboardPNG(raw []byte) ([]byte, error) {
	if bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
		return raw, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("clipboard image could not be decoded: %w", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// savePasteImage stores clipboard bytes under ~/.prettylama/paste/ so
// saved sessions can re-read the image later (the timestamp makes every
// paste unique; a -N suffix covers collisions within the same second).
func savePasteImage(pngData []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".prettylama", "paste")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	base := "paste-" + time.Now().Format("20060102-150405")
	path := filepath.Join(dir, base+".png")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.png", base, n))
	}
	if err := os.WriteFile(path, pngData, 0644); err != nil {
		return "", err
	}
	return path, nil
}

const pasteUsage = "Usage: /paste (or alt+ctrl+v) — attaches the image on your clipboard; it sends with your next message. ctrl+x removes it."

// cmdPaste captures the clipboard image in the background and turns it
// into a pending attachment.
func (a *App) cmdPaste(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) > 0 {
		a.addSystemMessage(pasteUsage)
		return tea.Batch()
	}
	if a.streaming || a.searching {
		a.addSystemMessage("⚠ Wait for the current reply to finish before pasting.")
		return tea.Batch()
	}
	return func() tea.Msg {
		raw, err := clipboardImage()
		if err != nil {
			return pasteDoneMsg{err: err}
		}
		pngData, err := normalizeClipboardPNG(raw)
		if err != nil {
			return pasteDoneMsg{err: err}
		}
		path, err := savePasteImage(pngData)
		if err != nil {
			return pasteDoneMsg{err: err}
		}
		info, err := os.Stat(path)
		if err != nil {
			return pasteDoneMsg{err: err}
		}
		att, err := readImageAttachment(path, info)
		if err != nil {
			return pasteDoneMsg{err: err}
		}
		return pasteDoneMsg{att: att}
	}
}
