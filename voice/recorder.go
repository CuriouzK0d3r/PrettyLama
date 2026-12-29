// Package voice adds a hands-free voice mode to PrettyLama: microphone
// capture via ffmpeg, transcription via a local whisper.cpp binary, and
// spoken replies via the platform's text-to-speech command.
package voice

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/env"
)

// FFmpegBin is the command used to capture microphone audio. It is a variable
// so tests can point it at a stub.
var FFmpegBin = "ffmpeg"

// AudioInputEnv lets users override the ffmpeg input specifier for machines
// with several microphones (e.g. PRETTYLAMA_VOICE_INPUT=":1" on macOS).
// The legacy PRETTYLLAMA_ spelling is still read (see internal/env).
const AudioInputEnv = "VOICE_INPUT"

// DefaultAudioInput returns the ffmpeg input specifier that selects the
// default recording device for the current platform.
func DefaultAudioInput(platform string) string {
	switch platform {
	case "darwin":
		return ":0" // avfoundation: no video, default audio device
	case "linux":
		return "default" // pulseaudio default source
	default:
		return ""
	}
}

// recorderArgs builds the ffmpeg argument list that captures the microphone
// into a 16 kHz mono WAV file (the format whisper.cpp expects).
func recorderArgs(platform, input, outPath string) []string {
	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	switch platform {
	case "darwin":
		args = append(args, "-f", "avfoundation", "-i", input)
	case "linux":
		args = append(args, "-f", "pulse", "-i", input)
	default:
		return nil
	}
	return append(args,
		"-ar", "16000",
		"-ac", "1",
		"-c:a", "pcm_s16le",
		outPath,
	)
}

// ErrRecorderUnsupported is returned on platforms without a known ffmpeg
// audio capture backend.
var ErrRecorderUnsupported = errors.New("voice recording is not supported on this platform (darwin and linux are supported)")

// Recorder captures microphone audio to a temp WAV file.
type Recorder struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	path    string
	started time.Time
}

// Start spawns ffmpeg and begins writing audio to a temp file.
func (r *Recorder) Start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return errors.New("recording already in progress")
	}

	platform := runtime.GOOS
	input := env.Get(AudioInputEnv)
	if input == "" {
		input = DefaultAudioInput(platform)
	}
	args := recorderArgs(platform, input, "")
	if args == nil {
		return ErrRecorderUnsupported
	}

	if _, err := exec.LookPath(FFmpegBin); err != nil {
		return fmt.Errorf("ffmpeg not found — install it with `brew install ffmpeg` (or your platform's equivalent)")
	}

	f, err := os.CreateTemp("", "prettylama-voice-*.wav")
	if err != nil {
		return fmt.Errorf("failed to create temp audio file: %w", err)
	}
	path := f.Name()
	f.Close()

	cmd := exec.Command(FFmpegBin, recorderArgs(platform, input, path)...)
	cmd.Stderr = nil
	cmd.Stdout = nil
	if err := cmd.Start(); err != nil {
		os.Remove(path)
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}

	r.cmd = cmd
	r.path = path
	r.started = time.Now()
	return nil
}

// Recording reports whether a capture is currently running.
func (r *Recorder) Recording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cmd != nil
}

// Elapsed returns how long the current recording has been running.
func (r *Recorder) Elapsed() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return 0
	}
	return time.Since(r.started)
}

// MaxRecording caps hands-free captures so a forgotten mic never fills the
// disk; the recorder auto-stops when the limit is reached.
const MaxRecording = 2 * time.Minute

// Stop finishes the capture, waits for ffmpeg to finalize the WAV header and
// returns the path to the recorded file.
func (r *Recorder) Stop() (string, error) {
	r.mu.Lock()
	cmd := r.cmd
	path := r.path
	r.cmd = nil
	r.mu.Unlock()

	if cmd == nil {
		return "", errors.New("no recording in progress")
	}
	return path, stopFFmpeg(cmd)
}

// Discard stops the capture and deletes the temp file (esc during recording).
func (r *Recorder) Discard() {
	path, err := r.Stop()
	if err != nil {
		return
	}
	os.Remove(path)
}

// stopFFmpeg interrupts ffmpeg, which flushes the WAV header, and waits for
// it to exit. A kill follows if it refuses to finish promptly.
func stopFFmpeg(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-done:
		return nil
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		return nil
	}
}
