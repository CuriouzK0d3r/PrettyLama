package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/voice"

	tea "github.com/charmbracelet/bubbletea"
)

// voiceTestEnv swaps the external voice commands for fast stubs: ffmpeg
// becomes /usr/bin/true (recording instantly "finishes") and transcription
// returns canned text. Speech is disabled unless a test opts in.
func voiceTestEnv(t *testing.T, transcript string) *int32 {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("voice recording is not supported on Windows")
	}

	origFFmpeg := voice.FFmpegBin
	voice.FFmpegBin = "/usr/bin/true"
	origTranscribe := voiceTranscribeFn
	voiceTranscribeFn = func(ctx context.Context, wav, model, prompt string, onProgress func(voice.Progress)) (string, error) {
		return transcript, nil
	}
	t.Cleanup(func() {
		voice.FFmpegBin = origFFmpeg
		voiceTranscribeFn = origTranscribe
	})

	a := newTestApp(t)
	a.voiceSpeak = nil // never talk during tests
	return nil
}

func vkey(s string) tea.KeyMsg {
	switch s {
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "ctrl+v":
		return tea.KeyMsg{Type: tea.KeyCtrlV}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func TestVoiceModeToggle(t *testing.T) {
	voiceTestEnv(t, "")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.Update(vkey("ctrl+v"))
	if !a.voiceMode || a.voicePhase != voiceIdle {
		t.Fatalf("ctrl+v should enable voice mode idle, got mode=%v phase=%v", a.voiceMode, a.voicePhase)
	}

	a.Update(vkey("ctrl+v"))
	if a.voiceMode {
		t.Fatal("second ctrl+v should disable voice mode")
	}
}

func TestVoiceModeSwallowsTypedKeys(t *testing.T) {
	voiceTestEnv(t, "")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true

	a.Update(vkey("hello"))
	if a.input.Value() != "" {
		t.Errorf("typed runes leaked into input: %q", a.input.Value())
	}

	// scrolling still works while voice mode is on
	a.Update(tea.KeyMsg{Type: tea.KeyUp})
}

func TestVoiceSpaceRecordsAndSendsTranscript(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"the reply"}, &chatReq)
	voiceTestEnv(t, "hello llama")

	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	// holding space starts a capture
	_, cmd := a.Update(vkey("space"))
	if cmd != nil {
		t.Fatal("start recording should not return a command")
	}
	if a.voicePhase != voiceListening {
		t.Fatalf("phase = %v, want listening", a.voicePhase)
	}
	if a.voiceRec == nil || !a.voiceRec.Recording() {
		t.Fatal("recorder not running")
	}
	if !a.voiceSpaceHeld {
		t.Error("space press should mark the key as held")
	}

	// auto-repeat events while held just refresh the hold, not restart
	_, cmd = a.Update(vkey("space"))
	if cmd != nil {
		t.Error("repeat space should not return a command")
	}
	if a.voicePhase != voiceListening || !a.voiceRec.Recording() {
		t.Fatal("repeat space disturbed the recording")
	}
	if !a.voiceSawRepeat {
		t.Error("repeat space should set voiceSawRepeat")
	}

	// releasing stops and transcribes in the background
	cmd = a.voiceSpaceUp()
	if cmd == nil {
		t.Fatal("expected transcription command on release")
	}
	if a.voicePhase != voiceTranscribing {
		t.Fatalf("phase = %v, want transcribing", a.voicePhase)
	}
	if a.voiceSpaceHeld {
		t.Error("release should clear the held flag")
	}

	msg := cmd()
	tm, ok := msg.(voiceTranscriptMsg)
	if !ok || tm.text != "hello llama" {
		t.Fatalf("transcript cmd returned %#v", msg)
	}
	a.Update(tm)

	if a.voicePhase != voiceResponding || !a.streaming {
		t.Fatalf("transcript should start a reply: phase=%v streaming=%v", a.voicePhase, a.streaming)
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "user" || last.Content != "hello llama" {
		t.Errorf("transcript not appended as user message: %+v", last)
	}

	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.streaming {
		t.Fatal("stream did not finish")
	}

	// push-to-talk: after the reply the app returns to standby, not recording
	if a.voicePhase != voiceIdle {
		t.Fatalf("phase after reply = %v, want idle (push-to-talk standby)", a.voicePhase)
	}

	a.Update(vkey("ctrl+v"))
	if a.voiceRec != nil {
		t.Error("leaving voice mode should discard the recorder")
	}
}

func TestVoiceReleaseDetection(t *testing.T) {
	voiceTestEnv(t, "hello")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	// press and keep holding: repeats arrive faster than the release gap
	a.Update(vkey("space"))
	a.voiceSawRepeat = true
	a.voiceLastSpace = time.Now()
	if cmd := a.voiceReleaseCheck(); cmd != nil {
		t.Fatal("release check fired while the key is still held")
	}
	if a.voicePhase != voiceListening {
		t.Fatalf("phase = %v, want listening while held", a.voicePhase)
	}

	// the repeat stream goes quiet: the key was released
	a.voiceLastSpace = time.Now().Add(-voiceRepeatGap - 50*time.Millisecond)
	cmd := a.voiceReleaseCheck()
	if cmd == nil {
		t.Fatal("release check should fire after repeat silence")
	}
	if a.voicePhase != voiceTranscribing {
		t.Fatalf("phase = %v, want transcribing after detected release", a.voicePhase)
	}
}

func TestVoiceReleaseFirstGapWithoutRepeats(t *testing.T) {
	voiceTestEnv(t, "hi")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	// quick tap: press, no repeats yet (initial repeat delay not reached)
	a.Update(vkey("space"))
	if a.voiceSawRepeat {
		t.Fatal("a single press should not count as a repeat")
	}

	// not released yet: below the first-gap threshold
	a.voiceLastSpace = time.Now().Add(-voiceFirstGap + 100*time.Millisecond)
	if cmd := a.voiceReleaseCheck(); cmd != nil {
		t.Fatal("release check fired before the first gap elapsed")
	}

	// once the first gap passes with no repeats at all, treat as released
	a.voiceLastSpace = time.Now().Add(-voiceFirstGap - time.Millisecond)
	if cmd := a.voiceReleaseCheck(); cmd == nil {
		t.Fatal("release check should fire after the first gap with no repeats")
	}
	if a.voicePhase != voiceTranscribing {
		t.Fatalf("phase = %v, want transcribing", a.voicePhase)
	}
}

func TestVoiceSpaceDuringTranscribingIsIgnored(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)
	voiceTestEnv(t, "hi")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	if cmd == nil {
		t.Fatal("expected transcription command")
	}
	if a.voicePhase != voiceTranscribing {
		t.Fatalf("phase = %v, want transcribing", a.voicePhase)
	}

	// pressing (or auto-repeating) space while whisper runs must not create
	// phantom hold state
	a.Update(vkey("space"))
	if a.voiceSpaceHeld {
		t.Error("space during transcribing should not mark the key as held")
	}
	if a.voicePhase != voiceTranscribing {
		t.Fatalf("phase = %v, want still transcribing", a.voicePhase)
	}

	// the in-flight transcript still lands
	a.Update(cmd())
	if len(a.messages) == 0 || a.messages[len(a.messages)-1].Content != "hi" {
		t.Fatal("transcript was lost")
	}

	// drain the reply so the stream goroutine finishes before cleanup
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.streaming {
		t.Fatal("stream did not finish")
	}
}

func TestVoiceEmptyTranscriptGoesIdle(t *testing.T) {
	voiceTestEnv(t, "   ")

	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	a.Update(cmd())

	// push-to-talk: an empty capture returns to standby with a hint
	if a.voicePhase != voiceIdle {
		t.Fatalf("phase = %v, want idle after empty transcript", a.voicePhase)
	}
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "Didn't catch that") {
			found = true
		}
	}
	if !found {
		t.Error("missing 'didn't catch that' notice")
	}
}

func TestVoiceTranscribeErrorShowsNotice(t *testing.T) {
	// stub the recorder like the other voice tests: without it this test
	// opened the real microphone locally and crashed on CI (no ffmpeg)
	voiceTestEnv(t, "ignored")
	voiceTranscribeFn = func(ctx context.Context, wav, model, prompt string, onProgress func(voice.Progress)) (string, error) {
		return "", context.DeadlineExceeded
	}

	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	if cmd == nil {
		t.Fatalf("releasing space should stop recording and transcribe (phase %v)", a.voicePhase)
	}
	a.Update(cmd())

	if a.voicePhase != voiceIdle {
		t.Fatalf("phase = %v, want idle after error", a.voicePhase)
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "Voice") {
		t.Errorf("expected error notice, got %+v", last)
	}
}

func TestVoiceEscDiscardsRecording(t *testing.T) {
	voiceTestEnv(t, "ignored")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	if a.voicePhase != voiceListening {
		t.Fatal("expected listening phase")
	}
	a.Update(vkey("esc"))
	if a.voicePhase != voiceIdle || a.voiceRec != nil {
		t.Fatalf("esc should discard recording: phase=%v rec=%v", a.voicePhase, a.voiceRec)
	}
	if a.voiceSpaceHeld {
		t.Error("esc should clear the held flag")
	}
	if len(a.messages) != 0 {
		t.Errorf("discarded recording should send nothing, got %d messages", len(a.messages))
	}
}

func TestVoiceInterruptStopsStreamAndSpeech(t *testing.T) {
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceResponding
	a.streaming = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.streamCancel = cancel

	a.Update(vkey("esc"))
	select {
	case <-ctx.Done():
	default:
		t.Fatal("esc in voice mode should cancel the stream")
	}
	if a.voicePhase != voiceIdle {
		t.Fatalf("phase = %v, want idle after interrupt", a.voicePhase)
	}
}

func TestVoiceSpeakInterruptWithSpace(t *testing.T) {
	voiceTestEnv(t, "ignored") // barging in starts the (stubbed) recorder
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceResponding

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.streamCancel = cancel
	a.streaming = true

	// space during a reply barges in and starts listening again
	a.Update(vkey("space"))
	select {
	case <-ctx.Done():
	default:
		t.Fatal("space barge-in should cancel the stream")
	}
	if a.voicePhase != voiceListening {
		t.Fatalf("phase = %v, want listening after barge-in", a.voicePhase)
	}
	a.Update(vkey("ctrl+v"))
}

func TestVoiceStreamsSpeechThroughSpeaker(t *testing.T) {
	voiceTestEnv(t, "hello llama")

	calls := int32(0)
	origSpeak := voice.SpeakCommand
	voice.SpeakCommand = func(voiceName string, rate int, text string) *exec.Cmd {
		atomic.AddInt32(&calls, 1)
		return exec.Command("true")
	}
	t.Cleanup(func() { voice.SpeakCommand = origSpeak })

	var chatReq map[string]any
	chatTestServer(t, []string{"This is a fully spoken sentence. And a second spoken sentence."}, &chatReq)

	a := newTestApp(t)
	a.voiceSpeak = voice.NewSpeaker("", 0, a.voiceEvents)
	t.Cleanup(func() { a.voiceSpeak.Close() })

	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	a.Update(cmd())
	if !a.streaming {
		t.Fatal("expected streaming to start")
	}

	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	// wait for the speaker to drain; push-to-talk then returns to standby
	deadline := time.Now().Add(5 * time.Second)
	for a.voicePhase != voiceIdle && time.Now().Before(deadline) {
		a.Update(a.waitForVoiceEvent()())
	}
	if a.voicePhase != voiceIdle {
		t.Fatalf("phase = %v, want idle after speech drained", a.voicePhase)
	}
	if atomic.LoadInt32(&calls) == 0 {
		t.Error("speaker never received a sentence")
	}

	a.Update(vkey("ctrl+v"))
}

func TestVoiceCommandSubcommands(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.input.SetValue("/voice voice Samantha")
	a.SlashCommand()
	if a.cfg.Voice != "Samantha" {
		t.Errorf("cfg.Voice = %q", a.cfg.Voice)
	}

	a.input.SetValue("/voice rate 210")
	a.SlashCommand()
	if a.cfg.VoiceRate != 210 {
		t.Errorf("cfg.VoiceRate = %d", a.cfg.VoiceRate)
	}

	a.input.SetValue("/voice rate nope")
	a.SlashCommand()
	if a.cfg.VoiceRate != 210 {
		t.Errorf("invalid rate should not stick, got %d", a.cfg.VoiceRate)
	}

	modelPath := t.TempDir() + "/ggml-tiny.bin"
	if err := os.WriteFile(modelPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.input.SetValue("/voice model " + modelPath)
	a.SlashCommand()
	if a.voiceModelPath != modelPath || a.cfg.VoiceModel != modelPath {
		t.Errorf("voice model not applied: %q / %q", a.voiceModelPath, a.cfg.VoiceModel)
	}

	a.input.SetValue("/voice model reset")
	a.SlashCommand()
	if a.voiceModelPath != "" || a.cfg.VoiceModel != "" {
		t.Errorf("voice model not reset: %q / %q", a.voiceModelPath, a.cfg.VoiceModel)
	}

	// named alias with the file already present activates immediately
	dir, err := voice.ModelDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ggml-small.en-q5_1.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.input.SetValue("/voice model small.en")
	a.SlashCommand()
	if a.voiceModelPath != filepath.Join(dir, "ggml-small.en-q5_1.bin") {
		t.Errorf("alias model not applied: %q", a.voiceModelPath)
	}

	a.input.SetValue("/voice model reset")
	a.SlashCommand()

	// bare /voice toggles the mode
	a.input.SetValue("/voice")
	a.SlashCommand()
	if !a.voiceMode {
		t.Error("/voice should toggle voice mode on")
	}
	a.input.SetValue("/voice")
	a.SlashCommand()
	if a.voiceMode {
		t.Error("/voice should toggle voice mode off")
	}
}

func TestVoicePromptContext(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "tell me about the **prettylama** project"},
		{Role: "assistant", Content: "PrettyLama is a terminal chat client."},
	}
	if got := a.voicePromptContext(); got != "tell me about the prettylama project" {
		t.Errorf("prompt context = %q", got)
	}

	a.messages = nil
	if got := a.voicePromptContext(); got != "" {
		t.Errorf("empty chat should give empty prompt, got %q", got)
	}
}

func TestVoicePromptPassedToTranscriber(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	voiceTestEnv(t, "")

	gotPrompt := ""
	orig := voiceTranscribeFn
	voiceTranscribeFn = func(ctx context.Context, wav, model, prompt string, onProgress func(voice.Progress)) (string, error) {
		gotPrompt = prompt
		return "hello again", nil
	}
	t.Cleanup(func() { voiceTranscribeFn = orig })

	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle
	a.messages = []ChatMessage{
		{Role: "user", Content: "we were discussing goroutines"},
		{Role: "assistant", Content: "yes, goroutines"},
	}

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	a.Update(cmd())

	if gotPrompt != "we were discussing goroutines" {
		t.Errorf("whisper prompt = %q, want the last user message", gotPrompt)
	}

	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
}

func TestVoiceHallucinationTreatedAsSilence(t *testing.T) {
	voiceTestEnv(t, "Thank you.")
	a := newTestApp(t)
	a.voiceSpeak = nil
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.voiceMode = true
	a.voicePhase = voiceIdle

	a.Update(vkey("space"))
	cmd := a.voiceSpaceUp()
	a.Update(cmd())

	// "Thank you." on its own is a silence hallucination, not a message
	if len(a.messages) != 1 {
		t.Fatalf("expected only the notice message, got %d", len(a.messages))
	}
	if a.messages[0].Role != "system" || !strings.Contains(a.messages[0].Content, "Didn't catch that") {
		t.Errorf("expected didn't-catch notice, got %+v", a.messages[0])
	}
	if a.voicePhase != voiceIdle {
		t.Errorf("phase = %v, want idle", a.voicePhase)
	}
}
