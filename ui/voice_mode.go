package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/voice"

	tea "github.com/charmbracelet/bubbletea"
)

// voicePhase tracks where the hands-free loop currently is.
type voicePhase int

const (
	voiceIdle         voicePhase = iota // waiting for space
	voiceListening                      // mic capturing
	voiceTranscribing                   // whisper running
	voiceResponding                     // streaming and/or speaking
)

// voiceTranscriptMsg carries the result of a whisper transcription.
type voiceTranscriptMsg struct {
	text string
	err  error
}

// voiceTranscribeFn is the transcription entry point; a variable so tests can
// substitute a stub.
var voiceTranscribeFn = voice.Transcribe

// voiceModelReadyMsg reports the outcome of a /voice model download.
type voiceModelReadyMsg struct {
	name string
	path string
	err  error
}

// voiceEventMsg relays asynchronous speaker/download events into the update
// loop (delivered by waitForVoiceEvent).
type voiceEventMsg struct {
	event voice.Event
}

// initVoice sets up the voice pipeline from persisted preferences. Called
// once from NewApp.
func (a *App) initVoice() {
	a.voiceEvents = make(chan voice.Event, 16)
	a.voiceModelPath = a.cfg.VoiceModel
	if voice.SpeakerAvailable() {
		a.voiceSpeak = voice.NewSpeaker(a.cfg.Voice, a.cfg.VoiceRate, a.voiceEvents)
	}
}

// waitForVoiceEvent delivers the next speaker/download event, re-armed after
// every event so exactly one reader is always pending.
func (a *App) waitForVoiceEvent() tea.Cmd {
	ch := a.voiceEvents
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return voiceEventMsg{event: ev}
	}
}

// toggleVoiceMode switches push-to-talk voice mode on or off (ctrl+v, /voice).
func (a *App) toggleVoiceMode() tea.Cmd {
	if a.voiceMode {
		a.voiceMode = false
		a.stopVoiceActivity()
		a.refreshChatView()
		return nil
	}

	a.voiceMode = true
	a.voiceSpaceHeld = false
	if a.voicePhase == voiceTranscribing {
		// a transcription is still in flight; pick the story back up when it
		// lands
		a.voicePhase = voiceResponding
	} else {
		a.voicePhase = voiceIdle
		if a.streaming || a.summarizing {
			a.voicePhase = voiceResponding
		}
	}
	if a.voiceSpeak == nil {
		a.addSystemMessage("Voice mode on — spoken replies are unavailable here (needs " + voice.SpeakerRequirement() + "); dictation still works.")
	} else {
		a.addSystemMessage("Voice mode on — hold space and talk, release to send. Esc interrupts, ctrl+v leaves.")
	}
	a.refreshChatView()
	return nil
}

// handleVoiceKeys intercepts the keys that mean something different in voice
// mode. Unhandled keys (scrolling, global ctrl shortcuts) fall through to the
// normal chat bindings; returns handled=false for those.
func (a *App) handleVoiceKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case " ":
		return a.voiceSpaceDown(), true
	case "esc":
		return a.voiceEsc(), true
	case "enter":
		return nil, true // no typed input in voice mode
	case "tab", "backspace", "delete", "left", "right", "home", "end",
		"ctrl+a", "ctrl+e", "ctrl+k", "ctrl+w", "ctrl+u", "ctrl+x",
		"ctrl+up", "ctrl+down":
		return nil, true // editing keys for the hidden input
	}
	if msg.Type == tea.KeyRunes {
		return nil, true // printable runes are not typed in voice mode
	}
	return nil, false
}

// Terminals do not report key releases, so push-to-talk tracks the hold via
// auto-repeat: while space is down the terminal streams repeat presses
// (~30 Hz after an initial delay). Two thresholds cover the gap before the
// first repeat arrives versus a stall in an established repeat stream.
const (
	voiceRepeatGap = 350 * time.Millisecond // repeats seen: this silence = release
	voiceFirstGap  = 900 * time.Millisecond // no repeat yet: generous initial window
)

// voiceSpaceDown handles a space press. The first press starts the capture
// (barge-in included); presses arriving while a capture is running are
// auto-repeat events that just refresh the hold timestamp.
func (a *App) voiceSpaceDown() tea.Cmd {
	now := time.Now()

	// auto-repeat only counts while a capture is actually running
	if a.voiceSpaceHeld && a.voicePhase == voiceListening {
		a.voiceSawRepeat = true
		a.voiceLastSpace = now
		return nil
	}

	// any stale hold (e.g. the 2-minute cap stopped the capture mid-hold)
	// is void now
	a.voiceSpaceHeld = false

	var cmd tea.Cmd
	switch a.voicePhase {
	case voiceIdle:
		cmd = a.voiceStartRecording()
	case voiceResponding:
		a.voiceInterrupt()
		cmd = a.voiceStartRecording()
	}

	if a.voicePhase == voiceListening {
		a.voiceSpaceHeld = true
		a.voiceSawRepeat = false
		a.voiceLastSpace = now
	}
	return cmd
}

// voiceSpaceUp handles the key release: finish the capture and send it.
func (a *App) voiceSpaceUp() tea.Cmd {
	if !a.voiceSpaceHeld {
		return nil // already released (or never pressed)
	}
	a.voiceSpaceHeld = false
	if a.voicePhase != voiceListening {
		return nil
	}
	return a.voiceStopAndTranscribe()
}

// voiceReleaseCheck detects the space key being let go on terminals without
// key-release events: the repeat stream goes quiet. Driven by the 80ms tick.
func (a *App) voiceReleaseCheck() tea.Cmd {
	if !a.voiceMode || !a.voiceSpaceHeld || a.voicePhase != voiceListening {
		return nil
	}
	if a.voiceRec == nil || !a.voiceRec.Recording() {
		return nil
	}
	gap := voiceFirstGap
	if a.voiceSawRepeat {
		gap = voiceRepeatGap
	}
	if time.Since(a.voiceLastSpace) >= gap {
		return a.voiceSpaceUp()
	}
	return nil
}

// voiceEsc discards a recording or interrupts generation and speech.
func (a *App) voiceEsc() tea.Cmd {
	switch a.voicePhase {
	case voiceListening:
		if a.voiceRec != nil {
			a.voiceRec.Discard()
			a.voiceRec = nil
		}
		a.voiceSpaceHeld = false
		a.voicePhase = voiceIdle
	case voiceResponding:
		a.voiceInterrupt()
	}
	return nil
}

// voiceStartRecording begins a hands-free capture.
func (a *App) voiceStartRecording() tea.Cmd {
	if a.voiceRec == nil {
		a.voiceRec = &voice.Recorder{}
	}
	if err := a.voiceRec.Start(); err != nil {
		a.voiceRec = nil
		a.addSystemMessage("⚠ Voice: " + err.Error())
		return nil
	}
	a.voicePhase = voiceListening
	return nil
}

// voiceStopAndTranscribe finishes the capture and runs whisper in the
// background so the UI never blocks on ffmpeg or transcription.
func (a *App) voiceStopAndTranscribe() tea.Cmd {
	rec := a.voiceRec
	a.voiceRec = nil
	a.voiceSpaceHeld = false
	if rec == nil || !rec.Recording() {
		return nil
	}
	a.voicePhase = voiceTranscribing

	model := a.voiceModelPath
	prompt := a.voicePromptContext()
	events := a.voiceEvents
	return func() tea.Msg {
		path, err := rec.Stop()
		if err != nil {
			return voiceTranscriptMsg{err: err}
		}
		defer os.Remove(path)

		text, err := voiceTranscribeFn(context.Background(), path, model, prompt, func(p voice.Progress) {
			select {
			case events <- voice.Event{Kind: voice.EventProgress, Received: p.Received, Total: p.Total}:
			default:
			}
		})
		return voiceTranscriptMsg{text: text, err: err}
	}
}

// voicePromptContext returns a short hint of what the conversation is about —
// the user's most recent message — so whisper recognises domain vocabulary
// (project names, technical terms) instead of guessing phonetically.
func (a *App) voicePromptContext() string {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "user" {
			p := strings.TrimSpace(voice.StripMarkdown(a.messages[i].Content))
			if len(p) > 200 {
				p = p[:200]
			}
			return p
		}
	}
	return ""
}

// handleVoiceTranscript receives a finished transcription: send it as a
// normal user turn and let the reply stream (and speak).
func (a *App) handleVoiceTranscript(msg voiceTranscriptMsg) tea.Cmd {
	if !a.voiceMode || a.voicePhase != voiceTranscribing && a.voicePhase != voiceResponding {
		return nil // stale result after leaving voice mode
	}

	if msg.err != nil {
		a.voicePhase = voiceIdle
		a.addSystemMessage("⚠ Voice: " + msg.err.Error())
		return nil
	}

	text := strings.TrimSpace(msg.text)
	if text == "" || voice.IsLikelySilence(text) {
		a.voicePhase = voiceIdle
		a.addSystemMessage("Didn't catch that — hold space and talk when you're ready.")
		return nil
	}

	if a.streaming || a.searching {
		// a reply is already in flight (e.g. regenerate raced the
		// transcription): keep the words in the input box instead of
		// clobbering the active stream
		a.voicePhase = voiceIdle
		a.input.SetValue(text)
		a.addSystemMessage("Heard you — still replying; your words are waiting in the input (ctrl+v to edit).")
		return nil
	}

	a.showWelcome = false
	a.messages = append(a.messages, ChatMessage{
		Role:    "user",
		Content: text,
		Time:    time.Now(),
	})
	a.pushHistory(text)
	a.input.SetValue("")
	a.voicePhase = voiceResponding
	a.refreshChatView()

	return a.startStream(a.buildAPIMessages())
}

// handleVoiceEvent processes speaker drain and download progress events.
func (a *App) handleVoiceEvent(msg voiceEventMsg) tea.Cmd {
	switch msg.event.Kind {
	case voice.EventProgress:
		if msg.event.Received < 0 {
			a.voiceProgress = ""
		} else if msg.event.Total > 0 {
			a.voiceProgress = fmt.Sprintf("%.0f%%", 100*float64(msg.event.Received)/float64(msg.event.Total))
		} else {
			a.voiceProgress = fmt.Sprintf("%d MB", msg.event.Received/(1024*1024))
		}

	case voice.EventDrained:
		a.voiceProgress = ""
		if a.voiceMode && a.voicePhase == voiceResponding && !a.streaming && !a.summarizing {
			// the llama finished speaking: back to push-to-talk standby
			a.voicePhase = voiceIdle
		}
	}
	return a.waitForVoiceEvent()
}

// voiceFeedStream pushes streamed reply text through the sentence chunker
// and speaks whatever became complete.
func (a *App) voiceFeedStream(content string) {
	if !a.voiceMode || a.voicePhase != voiceResponding {
		return
	}
	for _, s := range a.voiceChunk.Feed(content) {
		a.voiceSpeakSentence(s)
	}
}

// voiceSpeakSentence cleans one chunk and queues it for playback.
func (a *App) voiceSpeakSentence(s string) {
	if a.voiceSpeak == nil {
		return
	}
	clean := voice.StripMarkdown(s)
	if clean == "" {
		return
	}
	a.voiceSpeak.Speak(clean)
}

// voiceFinishStream flushes the chunker once the reply stream ends. Returns
// nil when speech is still draining (the drained event returns the app to
// standby) or schedules nothing — push-to-talk waits for the next hold.
func (a *App) voiceFinishStream() tea.Cmd {
	if !a.voiceMode {
		return nil
	}
	if a.voicePhase == voiceResponding {
		if tail := a.voiceChunk.Flush(); tail != "" {
			a.voiceSpeakSentence(tail)
		}
		if a.voiceSpeak == nil || !a.voiceSpeak.Busy() {
			a.voicePhase = voiceIdle
		}
	} else {
		a.voiceChunk.Flush()
	}
	return nil
}

// voiceInterrupt is the barge-in: stop generation, stop speech, forget any
// half-spoken sentence.
func (a *App) voiceInterrupt() {
	a.stopStream()
	if a.voiceSpeak != nil {
		a.voiceSpeak.Stop()
	}
	a.voiceChunk.Flush()
	a.voiceProgress = ""
	a.voicePhase = voiceIdle
}

// stopVoiceActivity halts everything the voice pipeline is doing (recorder,
// speaker, chunker) and returns to the idle phase. Used when leaving voice
// mode, switching models, starting a new chat, etc.
func (a *App) stopVoiceActivity() {
	if a.voiceRec != nil {
		a.voiceRec.Discard()
		a.voiceRec = nil
	}
	if a.voiceSpeak != nil {
		a.voiceSpeak.Stop()
	}
	a.voiceChunk.Flush()
	a.voiceProgress = ""
	a.voiceSpaceHeld = false
	a.voicePhase = voiceIdle
}

// cmdVoice implements the /voice command: bare form toggles voice mode,
// subcommands configure the speaker and transcription model.
func (a *App) cmdVoice(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) == 0 {
		return a.toggleVoiceMode()
	}

	switch strings.ToLower(args[0]) {
	case "voice":
		if len(args) < 2 {
			a.addSystemMessage("Usage: /voice voice <name> — e.g. /voice voice Samantha (macOS `say`), /voice voice en-us (espeak-ng); empty resets to the default)")
			return tea.Batch()
		}
		name := strings.Join(args[1:], " ")
		a.cfg.Voice = name
		if a.voiceSpeak != nil {
			a.voiceSpeak.SetVoice(name)
		}
		a.persistConfig()
		a.addSystemMessage("Voice mode will speak with " + name + ".")
		return tea.Batch()

	case "rate":
		if len(args) < 2 {
			a.addSystemMessage("Usage: /voice rate <wpm> — e.g. /voice rate 180 (default ~175)")
			return tea.Batch()
		}
		rate, err := strconv.Atoi(args[1])
		if err != nil || rate < 50 || rate > 500 {
			a.addSystemMessage("Voice rate must be a number between 50 and 500 words per minute.")
			return tea.Batch()
		}
		a.cfg.VoiceRate = rate
		if a.voiceSpeak != nil {
			a.voiceSpeak.SetRate(rate)
		}
		a.persistConfig()
		a.addSystemMessage(fmt.Sprintf("Voice rate set to %d words per minute.", rate))
		return tea.Batch()

	case "model":
		if len(args) < 2 {
			a.addSystemMessage("Usage: /voice model <name|path> — names: tiny.en, base.en, small.en (default), medium.en, turbo (multilingual); or a path to any whisper.cpp ggml .bin; `reset` returns to the default")
			return tea.Batch()
		}
		arg := strings.Join(args[1:], " ")
		if strings.EqualFold(arg, "reset") {
			a.voiceModelPath = ""
			if a.cfg != nil {
				a.cfg.VoiceModel = ""
			}
			a.persistConfig()
			a.addSystemMessage("Voice model reset to the default (" + voice.DefaultModelName + ").")
			return tea.Batch()
		}

		if file, alias := voice.ResolveVoiceModel(arg); alias {
			return a.downloadVoiceModel(file, strings.ToLower(strings.TrimSpace(arg)))
		}

		path := expandTilde(arg)
		if st, err := os.Stat(path); err != nil || st.IsDir() {
			a.addSystemMessage("⚠ No voice model at " + path + " — expected a whisper.cpp ggml .bin file or a name like small.en.")
			return tea.Batch()
		}
		a.voiceModelPath = path
		a.cfg.VoiceModel = path
		a.persistConfig()
		a.addSystemMessage("Voice model set to " + tildePath(path) + ".")
		return tea.Batch()

	default:
		a.addSystemMessage("Unknown /voice option: " + args[0] + ". Try /voice, /voice voice <name>, /voice rate <wpm> or /voice model <name|path>.")
		return tea.Batch()
	}
}

// voiceModelURL returns the Hugging Face URL a named whisper model is
// downloaded from.
func voiceModelURL(file string) string {
	return "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + file
}

// downloadVoiceModel fetches a named whisper model in the background and
// activates it once the file is ready.
func (a *App) downloadVoiceModel(file, alias string) tea.Cmd {
	dir, err := voice.ModelDir()
	if err != nil {
		a.addSystemMessage("⚠ Voice: " + err.Error())
		return tea.Batch()
	}
	path := filepath.Join(dir, file)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		a.applyVoiceModel(alias, path)
		return tea.Batch()
	}

	a.addSystemMessage("Downloading voice model " + alias + " (" + file + ") — large models can take a few minutes. Already-captured audio keeps working.")
	events := a.voiceEvents
	url := voiceModelURL(file)
	return func() tea.Msg {
		// reuse the download machinery from the voice package
		if _, err := voice.DownloadModel(url, path, func(p voice.Progress) {
			select {
			case events <- voice.Event{Kind: voice.EventProgress, Received: p.Received, Total: p.Total}:
			default:
			}
		}); err != nil {
			return voiceModelReadyMsg{name: alias, err: err}
		}
		return voiceModelReadyMsg{name: alias, path: path}
	}
}

// applyVoiceModel activates a transcription model path and persists it.
func (a *App) applyVoiceModel(alias, path string) {
	a.voiceModelPath = path
	a.cfg.VoiceModel = path
	a.persistConfig()
	a.addSystemMessage("Voice model set to " + alias + " (" + tildePath(path) + ").")
}

// handleVoiceModelReady activates a finished /voice model download.
func (a *App) handleVoiceModelReady(msg voiceModelReadyMsg) tea.Cmd {
	if msg.err != nil {
		a.addSystemMessage("⚠ Voice model download failed: " + msg.err.Error())
		return nil
	}
	a.applyVoiceModel(msg.name, msg.path)
	return nil
}

// expandTilde resolves a leading ~ in user-supplied paths.
func expandTilde(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
