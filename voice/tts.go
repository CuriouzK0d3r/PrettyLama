package voice

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// EventKind identifies what happened asynchronously in the voice pipeline.
type EventKind int

const (
	// EventDrained fires when the speaker finishes every queued sentence.
	EventDrained EventKind = iota
	// EventProgress reports model download progress.
	EventProgress
)

// Event is delivered to the UI through the app's voice event channel.
type Event struct {
	Kind     EventKind
	Received int64 // EventProgress: bytes received (-1 = done)
	Total    int64 // EventProgress: total bytes (unknown when 0)
}

// ttsCandidates lists the utterance binaries for a platform in priority
// order: macOS `say`, Windows PowerShell driving SAPI speech, and on other
// systems espeak-ng, espeak, then flite.
func ttsCandidates(goos string) []string {
	switch goos {
	case "darwin":
		return []string{"say"}
	case "windows":
		return []string{"powershell", "pwsh"}
	default:
		return []string{"espeak-ng", "espeak", "flite"}
	}
}

// ttsBinFor resolves the first utterance binary in PATH for a platform;
// "" when none is installed.
func ttsBinFor(goos string) string {
	for _, bin := range ttsCandidates(goos) {
		if _, err := exec.LookPath(bin); err == nil {
			return bin
		}
	}
	return ""
}

// SpeakerAvailable reports whether spoken replies are supported here.
func SpeakerAvailable() bool {
	return ttsBinFor(runtime.GOOS) != ""
}

// SpeakerRequirement names the missing dependency for UI messages when
// spoken replies are unavailable on this platform.
func SpeakerRequirement() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS `say`"
	case "windows":
		return "Windows PowerShell (SAPI speech)"
	default:
		return "`espeak-ng` (or espeak/flite)"
	}
}

// SpeakCommand builds the process that utters one sentence. Variable so tests
// can substitute a fast no-op binary.
var SpeakCommand = func(voiceName string, rate int, text string) *exec.Cmd {
	goos := runtime.GOOS
	return speakCmdFor(goos, ttsBinFor(goos), voiceName, rate, text)
}

// speakCmdFor builds the utterance process for a specific platform so tests
// can exercise every OS on any host. bin is the resolved ttsCandidate (may
// be "" only when nothing is installed — the UI gates on
// SpeakerAvailable and never starts a speaker in that case).
//
// The rate is words per minute everywhere: `say` and espeak(-ng) accept it
// directly; Windows SAPI spans -10..10 at ~25 wpm per step, so 175 wpm
// maps to its default of 0.
func speakCmdFor(goos, bin, voiceName string, rate int, text string) *exec.Cmd {
	switch goos {
	case "darwin":
		if bin == "" {
			bin = "say"
		}
		var args []string
		if voiceName != "" {
			args = append(args, "-v", voiceName)
		}
		if rate > 0 {
			args = append(args, "-r", strconv.Itoa(rate))
		}
		args = append(args, text)
		return exec.Command(bin, args...)

	case "windows":
		if bin == "" {
			bin = "powershell"
		}
		var sb strings.Builder
		sb.WriteString("Add-Type -AssemblyName System.Speech; ")
		sb.WriteString("$s = New-Object System.Speech.Synthesis.SpeechSynthesizer; ")
		if voiceName != "" {
			fmt.Fprintf(&sb, "$s.SelectVoice(%s); ", psQuote(voiceName))
		}
		if rate > 0 {
			fmt.Fprintf(&sb, "$s.Rate = %d; ", sapiRate(rate))
		}
		fmt.Fprintf(&sb, "$s.Speak(%s)", psQuote(text))
		return exec.Command(bin, "-NoProfile", "-Command", sb.String())

	default: // linux and other unixes
		switch bin {
		case "flite":
			// flite takes text via -t and has no voice/rate flags for
			// the bundled voices
			return exec.Command(bin, "-t", text)
		case "":
			// unreachable through the UI (SpeakerAvailable gates the
			// speaker); stay a harmless no-op rather than error loudly
			return exec.Command("true")
		default: // espeak-ng / espeak share flags
			var args []string
			if voiceName != "" {
				args = append(args, "-v", voiceName)
			}
			if rate > 0 {
				args = append(args, "-s", strconv.Itoa(rate))
			}
			args = append(args, text)
			return exec.Command(bin, args...)
		}
	}
}

// sapiRate converts words per minute to SAPI's -10..10 Rate scale
// (25 wpm per step, 175 wpm = 0).
func sapiRate(wpm int) int {
	r := wpm/25 - 7
	if r < -10 {
		r = -10
	}
	if r > 10 {
		r = 10
	}
	return r
}

// psQuote renders a PowerShell single-quoted string literal (” escapes ').
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// Speaker speaks sentences one at a time through the platform TTS command.
// Sentences are queued from a streaming reply so speech starts before the
// full response arrives.
type Speaker struct {
	voice string // say voice name; empty = system default
	rate  int    // words per minute; 0 = system default

	jobs   chan string
	events chan<- Event
	kill   chan struct{}

	mu     sync.Mutex
	proc   *exec.Cmd
	closed bool
}

// NewSpeaker creates a speaker that reports drained/progress events on the
// given channel (which must be buffered).
func NewSpeaker(voiceName string, rate int, events chan<- Event) *Speaker {
	s := &Speaker{
		voice:  voiceName,
		rate:   rate,
		jobs:   make(chan string, 64),
		events: events,
		kill:   make(chan struct{}, 1),
	}
	go s.loop()
	return s
}

// SetVoice changes the say voice used for future sentences.
func (s *Speaker) SetVoice(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.voice = v
}

// SetRate changes the speech rate (words per minute) for future sentences.
func (s *Speaker) SetRate(r int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rate = r
}

// Speak enqueues one sentence for playback; it returns immediately.
func (s *Speaker) Speak(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	select {
	case s.jobs <- text:
	default:
		// queue full: drop rather than block the UI
	}
}

// Busy reports whether sentences are queued or currently playing.
func (s *Speaker) Busy() bool {
	if len(s.jobs) > 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc != nil
}

// drainJobs empties the pending queue without blocking.
func drainJobs(jobs <-chan string) {
	for {
		select {
		case <-jobs:
			continue
		default:
		}
		return
	}
}

// Stop interrupts the current utterance and drops everything queued, ending
// the current turn immediately.
func (s *Speaker) Stop() {
	s.mu.Lock()
	proc := s.proc
	s.mu.Unlock()
	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
	drainJobs(s.jobs)
}

// Close stops playback and terminates the worker goroutine.
func (s *Speaker) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	proc := s.proc
	s.mu.Unlock()
	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
	drainJobs(s.jobs)
	s.kill <- struct{}{}
}

func (s *Speaker) loop() {
	worked := false
	for {
		select {
		case text := <-s.jobs:
			s.utter(text)
			worked = true
		case <-s.kill:
			drainJobs(s.jobs)
			worked = false
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			continue
		}

		if len(s.jobs) == 0 && worked && !s.Busy() {
			worked = false
			if s.events != nil {
				s.events <- Event{Kind: EventDrained}
			}
		}
	}
}

// utter blocks while one sentence plays.
func (s *Speaker) utter(text string) {
	s.mu.Lock()
	cmd := SpeakCommand(s.voice, s.rate, text)
	s.proc = cmd
	s.mu.Unlock()

	_ = cmd.Run()

	s.mu.Lock()
	s.proc = nil
	s.mu.Unlock()
}

// Chunker splits a streamed reply into speakable sentences: text is fed as it
// arrives and complete sentences pop out as soon as they are long enough.
type Chunker struct {
	buf strings.Builder
}

// MinSentence is the shortest run of text worth speaking on its own; shorter
// fragments wait for more text (and are flushed at the end).
const MinSentence = 20

// MaxPending bounds how much text may accumulate without a sentence break
// before it is spoken anyway.
const MaxPending = 600

// Feed appends streamed text and returns any sentences that became
// speakable.
func (c *Chunker) Feed(text string) []string {
	c.buf.WriteString(text)
	return c.take(false)
}

// Flush returns whatever remains once the stream has ended.
func (c *Chunker) Flush() string {
	tail := strings.TrimSpace(c.buf.String())
	c.buf.Reset()
	if tail == "" {
		return ""
	}
	return tail
}

// take drains the buffer into sentences. With all=true the remainder is
// returned regardless of length or punctuation.
func (c *Chunker) take(all bool) []string {
	var out []string
	for {
		text := c.buf.String()
		if text == "" {
			return out
		}

		// Emit at the first sentence terminator that arrives once enough
		// text has accumulated; short lead-ins ("Sure!") stay buffered and
		// merge into the next sentence.
		runes := []rune(text)
		cut, count := -1, 0
		for i, r := range runes {
			count++
			if isSentenceEnd(r) && (all || count >= MinSentence) {
				cut = i + len(string(r))
				break
			}
		}

		if cut < 0 {
			if all || count >= MaxPending {
				c.buf.Reset()
				if s := strings.TrimSpace(text); s != "" {
					out = append(out, s)
				}
			}
			return out
		}

		chunk := strings.TrimSpace(text[:cut])
		rest := text[cut:]
		c.buf.Reset()
		c.buf.WriteString(rest)

		if chunk != "" {
			out = append(out, chunk)
		}

		if !all && strings.TrimSpace(c.buf.String()) == "" {
			return out
		}
	}
}

func isSentenceEnd(r rune) bool {
	switch r {
	case '.', '!', '?', '…', '\n', ';', ':':
		return true
	}
	return false
}

var (
	fenceRe     = regexp.MustCompile("(?s)```.*?```")
	openFenceRe = regexp.MustCompile("(?s)```.*$")
	imageRe     = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	linkRe      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	citeRe      = regexp.MustCompile(`\[\d+\]`)
	boldRe      = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	italicRe    = regexp.MustCompile(`\*([^*]+)\*`)
	underRe     = regexp.MustCompile(`__([^_]+)__`)
	codeRe      = regexp.MustCompile("`([^`]+)`")
	headingRe   = regexp.MustCompile(`^#{1,6}\s+`)
	listRe      = regexp.MustCompile(`^[-*+•]\s+`)
	numListRe   = regexp.MustCompile(`^\d+[.)]\s+`)
	quoteRe     = regexp.MustCompile(`^>\s?`)
	hrRe        = regexp.MustCompile(`^(-{3,}|\*{3,}|_{3,})$`)
	htmlRe      = regexp.MustCompile(`<[^>]+>`)
)

// StripMarkdown removes markdown syntax from a chunk so it reads naturally
// when spoken aloud. Fenced code blocks are dropped entirely; everything else
// keeps its visible text.
func StripMarkdown(text string) string {
	s := fenceRe.ReplaceAllString(text, " ")
	s = openFenceRe.ReplaceAllString(s, " ")

	var sb strings.Builder
	for _, line := range strings.Split(s, "\n") {
		sb.WriteString(stripInline(strings.TrimSpace(line)))
		sb.WriteString("\n")
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

// stripInline removes inline markdown markers from a single line.
func stripInline(line string) string {
	if line == "" {
		return ""
	}
	s := imageRe.ReplaceAllString(line, "")
	s = linkRe.ReplaceAllString(s, "$1")
	s = citeRe.ReplaceAllString(s, "")
	s = boldRe.ReplaceAllString(s, "$1")
	s = italicRe.ReplaceAllString(s, "$1")
	s = underRe.ReplaceAllString(s, "$1")
	s = codeRe.ReplaceAllString(s, "$1")
	s = htmlRe.ReplaceAllString(s, "")
	s = headingRe.ReplaceAllString(s, "")
	s = listRe.ReplaceAllString(s, "")
	s = numListRe.ReplaceAllString(s, "")
	s = quoteRe.ReplaceAllString(s, "")
	s = hrRe.ReplaceAllString(s, "")
	return s
}
