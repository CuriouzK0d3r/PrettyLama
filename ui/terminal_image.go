package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// imageMaxCellRows caps how tall an inline image may render, counted in
// terminal rows (each row shows two pixel rows via half blocks).
const imageMaxCellRows = 16

// imageCacheLimit bounds the number of rendered images kept in memory;
// renders are keyed by path, mtime, width, and color profile.
const imageCacheLimit = 32

// renderTerminalImage draws an image file inline using ANSI half blocks:
// each terminal cell shows two pixel rows (upper half foreground, lower
// half background), so photos render at usable fidelity in any terminal.
// The result fits within maxCells columns and imageMaxCellRows rows.
//
// Alpha is composited over backdrop (the bubble background). Returns ""
// when the image cannot or should not be rendered: missing file, decode
// failure, a terminal without color support, or a too-narrow target.
func renderTerminalImage(path string, maxCells int, backdrop lipgloss.Color) string {
	if maxCells < 8 {
		return ""
	}

	profile := lipgloss.DefaultRenderer().ColorProfile()
	if profile == termenv.Ascii {
		return ""
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}

	// Terminal cells are about twice as tall as they are wide, so one cell
	// covers one pixel of width and two of height.
	b := img.Bounds()
	maxW := maxCells
	maxH := imageMaxCellRows * 2
	scale := min(1.0, float64(maxW)/float64(b.Dx()), float64(maxH)/float64(b.Dy()))
	pw := max(1, int((float64(b.Dx())*scale)+0.5))
	ph := max(1, int((float64(b.Dy())*scale)+0.5))

	br, bg, bb := hexColorRGB(backdrop)

	_seqs := make(map[[3]uint8][2]string)
	seq := func(c [3]uint8) [2]string {
		if s, ok := _seqs[c]; ok {
			return s
		}
		var s [2]string
		if profile == termenv.TrueColor {
			// exact RGB — avoids termenv's lossy hex→float roundtrip
			s = [2]string{
				fmt.Sprintf("\x1b[38;2;%d;%d;%dm", c[0], c[1], c[2]),
				fmt.Sprintf("\x1b[48;2;%d;%d;%dm", c[0], c[1], c[2]),
			}
		} else {
			hex := fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
			col := profile.Convert(termenv.RGBColor(hex))
			s = [2]string{
				"\x1b[" + col.Sequence(false) + "m",
				"\x1b[" + col.Sequence(true) + "m",
			}
		}
		_seqs[c] = s
		return s
	}

	var sb strings.Builder
	lastTop, lastBot := [3]uint8{}, [3]uint8{}
	haveLast := false
	for cy := 0; cy < ph; cy += 2 {
		for cx := 0; cx < pw; cx++ {
			top := averageBox(img, b, cx, cy, pw, ph, br, bg, bb)
			bot := averageBox(img, b, cx, cy+1, pw, ph, br, bg, bb)
			if top == bot {
				// a solid cell renders as a full block with one sequence
				if !haveLast || lastTop != top {
					sb.WriteString(seq(top)[0])
				}
				sb.WriteString("█")
				lastTop, lastBot = top, top
			} else {
				s := seq(top)
				if !haveLast || lastTop != top {
					sb.WriteString(s[0])
				}
				if !haveLast || lastBot != bot {
					sb.WriteString(seq(bot)[1])
				}
				sb.WriteString("▀")
				lastTop, lastBot = top, bot
			}
			haveLast = true
		}
		sb.WriteString("\x1b[0m")
		if cy+2 < ph {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// averageBox returns the pixel color at cell (cx, cy) of a pw×ph downscale
// of img, box-averaging the covered source pixels and compositing alpha
// over the backdrop color.
func averageBox(img image.Image, b image.Rectangle, cx, cy, pw, ph int, br, bg, bb uint8) [3]uint8 {
	x0 := b.Min.X + cx*b.Dx()/pw
	x1 := b.Min.X + (cx+1)*b.Dx()/pw
	y0 := b.Min.Y + cy*b.Dy()/ph
	y1 := b.Min.Y + (cy+1)*b.Dy()/ph
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}

	var sumR, sumG, sumB, n uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			// src is alpha-premultiplied 16-bit; blend over the backdrop
			// in 8-bit space.
			r8 := uint64(r >> 8)
			g8 := uint64(g >> 8)
			b8 := uint64(bl >> 8)
			a8 := uint64(a >> 8)
			sumR += (r8*a8 + uint64(br)*(255-a8) + 127) / 255
			sumG += (g8*a8 + uint64(bg)*(255-a8) + 127) / 255
			sumB += (b8*a8 + uint64(bb)*(255-a8) + 127) / 255
			n++
		}
	}
	if n == 0 {
		return [3]uint8{br, bg, bb}
	}
	return [3]uint8{uint8(sumR / n), uint8(sumG / n), uint8(sumB / n)}
}

// hexColorRGB parses a lipgloss hex color into RGB components, falling
// back to (0,0,0) for non-hex colors.
func hexColorRGB(c lipgloss.Color) (uint8, uint8, uint8) {
	s := string(c)
	if len(s) == 7 && s[0] == '#' {
		if v, err := strconv.ParseUint(s[1:], 16, 32); err == nil {
			return uint8(v >> 16), uint8(v >> 8), uint8(v)
		}
	}
	return 0, 0, 0
}

// imageCacheKey identifies a render: the file's identity (path + mtime),
// the target width, and the active color profile.
func imageCacheKey(path string, modTime int64, width int) string {
	profile := lipgloss.DefaultRenderer().ColorProfile()
	return path + "|" + strconv.FormatInt(modTime, 10) + "|" + strconv.Itoa(width) + "|" + profile.Name()
}

// renderInlineImage returns the cached (or freshly rendered) terminal
// image for an attachment, or "" when it cannot be shown inline.
func (a *App) renderInlineImage(path string, width int) string {
	if path == "" || width < 8 {
		return ""
	}

	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := imageCacheKey(path, info.ModTime().UnixNano(), width)

	if a.imageRenders == nil {
		a.imageRenders = make(map[string]string)
	}
	if render, ok := a.imageRenders[key]; ok {
		return render
	}

	render := renderTerminalImage(path, width, CurrentTheme.SurfaceActive)
	if len(a.imageRenders) >= imageCacheLimit {
		a.imageRenders = make(map[string]string)
	}
	a.imageRenders[key] = render
	return render
}
