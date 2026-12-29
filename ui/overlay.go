package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Overlay infrastructure: centered modal cards painted over a full-screen
// dimmed backdrop. The chat behind a modal is replaced by the backdrop
// color, so content outside the card reads as "dimmed" on any terminal
// regardless of the terminal's default background.
//
// Cards taller than the terminal scroll: renderModal records how far the
// content can scroll in a.modalScrollMax and honors a.modalScroll (set by
// handleModalKeys). Openers reset a.modalScroll so each modal starts at the
// top.

// modalSize returns the usable content size (width/height in cells) for a
// centered modal card given the current terminal size. Callers render their
// rows against modalW so nothing overflows the card.
func (a *App) modalSize() (w, h int) {
	w = a.width - 12
	if w < 36 {
		w = 36
	}
	if w > a.width {
		w = a.width
	}
	h = a.height - 6
	if h < 6 {
		h = 6
	}
	if h > a.height {
		h = a.height
	}
	return w, h
}

// renderModal paints a full-screen backdrop and centers a titled card with
// the (already styled) body on top. The body should be rendered at the width
// returned by modalSize; taller bodies scroll with the modal's scroll state.
func (a *App) renderModal(t Theme, title, body string) string {
	w, h := a.modalSize()

	cardW := w + 4 // border(2) + padding(2)
	if cardW > a.width {
		cardW = a.width
	}
	innerW := w

	head := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(title)
	fill := innerW - lipgloss.Width(head) - 1
	if fill < 1 {
		fill = 1
	}
	head = lipgloss.JoinHorizontal(lipgloss.Bottom,
		head,
		" ",
		lipgloss.NewStyle().Foreground(t.BorderColor).Render(strings.Repeat("─", fill)),
	)

	fitted := a.fitModalBody(body, innerW, h-3)
	card := lipgloss.NewStyle().
		Background(t.Background).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderColor).
		Padding(0, 1).
		Width(cardW).
		Render(lipgloss.JoinVertical(lipgloss.Left, head, "", fitted))

	return overlayCard(a.width, a.height, t.OverlayBackdrop, card)
}

// fitModalBody reflows the body to the content width, clips it to the
// available height, and applies the current modal scroll offset. The max
// scroll position is recorded on the App so key handling can clamp.
func (a *App) fitModalBody(body string, w, h int) string {
	rendered := lipgloss.NewStyle().Width(w).MaxWidth(w).Render(body)
	lines := strings.Split(rendered, "\n")

	if len(lines) > h {
		a.modalScrollMax = len(lines) - h
	} else {
		a.modalScrollMax = 0
	}
	if a.modalScroll > a.modalScrollMax {
		a.modalScroll = a.modalScrollMax
	}
	if a.modalScroll < 0 {
		a.modalScroll = 0
	}
	// cut the content window and mark a truncated tail
	out := lines[a.modalScroll:]
	if len(out) > h {
		out = out[:h]
		marker := "…"
		last := len(out) - 1
		if lipgloss.Width(out[last]) == 0 {
			out[last] = marker
		} else {
			out[last] = out[last] + " " + marker
		}
	}
	return strings.Join(out, "\n")
}

// handleModalKeys drives modal scrolling (used by help, sessions and
// approval overlays while they own the keyboard). Returns true when the key
// was consumed by the scroll logic.
func (a *App) handleModalKeys(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up", "ctrl+p":
		a.modalScroll--
	case "down", "ctrl+n":
		a.modalScroll++
	case "pgup":
		a.modalScroll -= 8
	case "pgdn":
		a.modalScroll += 8
	case "home":
		a.modalScroll = 0
	case "end":
		a.modalScroll = a.modalScrollMax
	default:
		return false
	}
	if a.modalScroll > a.modalScrollMax {
		a.modalScroll = a.modalScrollMax
	}
	if a.modalScroll < 0 {
		a.modalScroll = 0
	}
	return true
}

// overlayCard splices the card into a full-screen backdrop grid, centering
// it. The card is expected to be a styled block whose lines are already
// padded to a uniform width by its own Width style.
func overlayCard(w, h int, bg lipgloss.Color, card string) string {
	cardLines := strings.Split(card, "\n")
	cardH := len(cardLines)
	cardW := 0
	for _, l := range cardLines {
		if lw := lipgloss.Width(l); lw > cardW {
			cardW = lw
		}
	}

	x := (w - cardW) / 2
	if x < 0 {
		x = 0
	}
	y := (h - cardH) / 2
	if y < 0 {
		y = 0
	}

	blankLine := lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", w))
	sidePad := func(n int) string {
		if n <= 0 {
			return ""
		}
		return lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", n))
	}

	var sb strings.Builder
	for i := 0; i < h; i++ {
		if i >= y && i < y+cardH {
			line := cardLines[i-y]
			padL := x
			padR := w - x - lipgloss.Width(line)
			if padL > 0 {
				line = sidePad(padL) + line
			}
			if padR > 0 {
				line += sidePad(padR)
			}
			sb.WriteString(line)
		} else {
			sb.WriteString(blankLine)
		}
		if i < h-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
