package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// voiceWave renders a small animated waveform for the speaking phase.
func voiceWave(frame int) string {
	bars := []rune("▁▂▃▄▅▆▇")
	var sb strings.Builder
	for i := 0; i < 5; i++ {
		sb.WriteRune(bars[(i+frame/2)%len(bars)])
	}
	return sb.String()
}

// voiceClock formats a recording duration as m:ss.
func voiceClock(d time.Duration) string {
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// renderVoiceArea replaces the input line while voice mode is on: a single
// status line showing what the llama is doing, plus a stable hint line.
func (a *App) renderVoiceArea(t Theme) string {
	mic := lipgloss.NewStyle().Foreground(t.Accent).Render("🎙")

	var status string
	var action string
	switch a.voicePhase {
	case voiceListening:
		pulse := "●"
		if (a.mascotFrame/6)%2 == 1 {
			pulse = "◉"
		}
		elapsed := ""
		if a.voiceRec != nil {
			elapsed = " " + voiceClock(a.voiceRec.Elapsed())
		}
		status = mic + " " +
			lipgloss.NewStyle().Foreground(t.Error).Render(pulse) + " " +
			shimmerText(t, "Listening", a.mascotFrame) +
			lipgloss.NewStyle().Foreground(t.Subtle).Render(elapsed)
		action = "release to send · esc discard"

	case voiceTranscribing:
		if a.voiceProgress != "" {
			status = mic + " " + shimmerText(t, "Preparing voice model "+a.voiceProgress, a.mascotFrame)
		} else {
			status = mic + " " + shimmerText(t, "Transcribing", a.mascotFrame)
		}

	case voiceResponding:
		if a.streaming || a.summarizing {
			word := "Thinking"
			if a.streamingRaw.Len() > 0 {
				word = "Generating"
			}
			a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
			status = a.spinner.View() + " " + shimmerText(t, word, a.mascotFrame)
		} else {
			status = mic + " " +
				lipgloss.NewStyle().Foreground(t.Primary).Render(voiceWave(a.mascotFrame)) + " " +
				shimmerText(t, "Speaking", a.mascotFrame)
		}
		action = "hold space to talk over · esc stop"

	default:
		status = mic + " " + shimmerText(t, "Hold space and talk", a.mascotFrame)
	}

	gap := a.width - 4 - lipgloss.Width(status) - lipgloss.Width(action) - 2
	line := status
	if gap >= 1 && action != "" {
		line = status + strings.Repeat(" ", gap) +
			lipgloss.NewStyle().Foreground(t.Subtle).Render(action)
	}

	hintText := "voice mode · ctrl+v exit · ↑↓ scroll"
	if a.voiceSpeak == nil {
		hintText = "voice mode (dictation only) · ctrl+v exit"
	}
	hint := lipgloss.NewStyle().Foreground(t.Subtle).Render(hintText)

	body := line + "\n" + hint

	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), true, false, false, false).
		BorderForeground(t.BorderColor).
		Padding(0, 2).
		Width(a.width).
		Render(body)
}
