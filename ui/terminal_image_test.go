package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// forceProfile pins the lipgloss color profile for a test and restores it
// afterwards.
func forceProfile(t *testing.T, p termenv.Profile) termenv.Profile {
	t.Helper()
	prev := lipgloss.DefaultRenderer().ColorProfile()
	lipgloss.SetColorProfile(p)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(prev)
	})
	return prev
}

// hSplitPNG writes a PNG whose top half is red and bottom half is blue —
// rendering it produces half blocks (red foreground over blue background).
func hSplitPNG(t *testing.T, w, h int) string {
	t.Helper()
	return splitPNG(t, w, h, true)
}

// vSplitPNG writes a PNG whose left half is red and right half is blue —
// rendering it produces solid full blocks per column.
func vSplitPNG(t *testing.T, w, h int) string {
	t.Helper()
	return splitPNG(t, w, h, false)
}

func splitPNG(t *testing.T, w, h int, horizontal bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "grad.png")
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			first := x < w/2
			if horizontal {
				first = y < h/2
			}
			if first {
				img.Set(x, y, color.RGBA{R: 255, A: 255})
			} else {
				img.Set(x, y, color.RGBA{B: 255, A: 255})
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRenderTerminalImageTrueColor(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	// 4 px wide, 6 px tall: 4 cells wide, 3 cell rows; the color split
	// falls inside the middle cell row, producing half blocks
	path := hSplitPNG(t, 4, 6)
	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	if out == "" {
		t.Fatal("expected a rendered image")
	}
	if got := strings.Count(out, "\n") + 1; got != 3 {
		t.Errorf("cell rows = %d, want 3 (half blocks):\n%q", got, out)
	}
	if !strings.Contains(out, "▀") {
		t.Error("half blocks missing")
	}
	if !strings.Contains(out, "38;2;255;0;0") {
		t.Error("truecolor foreground for red missing")
	}
	if !strings.Contains(out, "48;2;0;0;255") {
		t.Error("truecolor background for blue missing")
	}
	if !strings.HasSuffix(out, "\x1b[0m") {
		t.Error("render should end with a reset")
	}
}

func TestRenderTerminalImageSolidCellUsesFullBlock(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	path := vSplitPNG(t, 2, 2)
	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	// every cell is solid (one color per quadrant-pair) — full blocks only
	if !strings.Contains(out, "█") {
		t.Errorf("solid cells should use full blocks:\n%q", out)
	}
	if strings.Contains(out, "▀") {
		t.Errorf("no half blocks expected for solid cells:\n%q", out)
	}
}

func TestRenderTerminalImageScalesToFitWidth(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	path := hSplitPNG(t, 100, 20)
	out := renderTerminalImage(path, 20, lipgloss.Color("#1B2D40"))

	// 100x20 → scale 0.2 → 20x4 px → 20 cells wide, 2 cell rows
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		t.Fatalf("cell rows = %d, want 2", len(lines))
	}
	for i, ln := range lines {
		ln = stripANSI(ln)
		if got := len([]rune(ln)); got != 20 {
			t.Errorf("row %d width = %d, want 20", i, got)
		}
	}
}

func TestRenderTerminalImageCapsHeight(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	// tall image: 10 wide, 200 tall → height caps at 16 cell rows
	path := hSplitPNG(t, 10, 200)
	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	if got := strings.Count(out, "\n") + 1; got != imageMaxCellRows {
		t.Errorf("cell rows = %d, want capped at %d", got, imageMaxCellRows)
	}
}

func TestRenderTerminalImageSmallImageNotUpscaled(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	path := hSplitPNG(t, 6, 2)
	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	// 6x2 px → 6 cells wide, 1 row; never upscaled
	lines := strings.Split(out, "\n")
	if len(lines) != 1 {
		t.Fatalf("cell rows = %d, want 1", len(lines))
	}
	if got := len([]rune(stripANSI(lines[0]))); got != 6 {
		t.Errorf("width = %d, want 6", got)
	}
}

func TestRenderTerminalImageTransparentOverBackdrop(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	// fully transparent image → every pixel composites to the backdrop
	path := filepath.Join(t.TempDir(), "blank.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	f.Close()

	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	// backdrop #1B2D40 = 27,45,64
	if !strings.Contains(out, "38;2;27;45;64") {
		t.Errorf("transparent pixels should show the backdrop color:\n%q", out)
	}
}

func TestRenderTerminalImageDegradesTo256(t *testing.T) {
	forceProfile(t, termenv.ANSI256)

	path := hSplitPNG(t, 4, 6)
	out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40"))

	if strings.Contains(out, "38;2;") {
		t.Errorf("truecolor sequences leaked into 256-color profile:\n%q", out)
	}
	if !strings.Contains(out, "38;5;") || !strings.Contains(out, "48;5;") {
		t.Errorf("expected 256-color sequences:\n%q", out)
	}
}

func TestRenderTerminalImageAsciiProfileSkipped(t *testing.T) {
	forceProfile(t, termenv.Ascii)

	path := hSplitPNG(t, 4, 4)
	if out := renderTerminalImage(path, 40, lipgloss.Color("#1B2D40")); out != "" {
		t.Errorf("ascii profile should not render images, got %q", out)
	}
}

func TestRenderTerminalImageFailures(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	if out := renderTerminalImage("/nonexistent/x.png", 40, lipgloss.Color("#000000")); out != "" {
		t.Errorf("missing file should render nothing, got %q", out)
	}

	// corrupt image data
	path := filepath.Join(t.TempDir(), "bad.png")
	os.WriteFile(path, []byte("definitely not a png"), 0o644)
	if out := renderTerminalImage(path, 40, lipgloss.Color("#000000")); out != "" {
		t.Errorf("undecodable file should render nothing, got %q", out)
	}

	// too narrow target
	good := hSplitPNG(t, 4, 4)
	if out := renderTerminalImage(good, 4, lipgloss.Color("#000000")); out != "" {
		t.Errorf("narrow target should render nothing, got %q", out)
	}
}

func TestRenderInlineImageCache(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	a := searchChatApp(t)
	path := hSplitPNG(t, 8, 8)

	first := a.renderInlineImage(path, 40)
	if first == "" {
		t.Fatal("expected a render")
	}
	if len(a.imageRenders) != 1 {
		t.Fatalf("cache entries = %d, want 1", len(a.imageRenders))
	}

	second := a.renderInlineImage(path, 40)
	if second != first {
		t.Error("cached render should be identical")
	}
	if len(a.imageRenders) != 1 {
		t.Errorf("cache entries = %d, want 1 (cache hit)", len(a.imageRenders))
	}

	// different width → different cache entry
	a.renderInlineImage(path, 30)
	if len(a.imageRenders) != 2 {
		t.Errorf("cache entries = %d, want 2", len(a.imageRenders))
	}

	// missing path renders nothing and is not cached as a hit
	if out := a.renderInlineImage("/nonexistent/x.png", 40); out != "" {
		t.Errorf("missing file, got %q", out)
	}
}

func TestImageRendersInlineInTranscript(t *testing.T) {
	forceProfile(t, termenv.TrueColor)

	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := searchChatApp(t)
	att, err := readAttachment(writeTestPNG(t, "pic.png", 10, 6))
	if err != nil {
		t.Fatal(err)
	}
	a.pending = []ollama.Attachment{att}

	a.input.SetValue("look")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	view := stripANSI(a.View())
	if !strings.Contains(view, "pic.png") {
		t.Fatal("attachment meta missing from transcript")
	}
	// the half/full blocks themselves are uncolored runes; their presence
	// means the image body rendered inline
	if !strings.Contains(a.View(), "▀") && !strings.Contains(a.View(), "█") {
		t.Error("image blocks missing from transcript — image did not render inline")
	}
}
