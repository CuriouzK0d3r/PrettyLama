package voice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// WhisperBinNames lists the binary names whisper.cpp is installed under
// across versions and distributions, in preference order.
var WhisperBinNames = []string{"whisper-cli", "whisper-cpp", "whisper"}

// FindWhisper returns the path of an installed whisper.cpp CLI binary, or an
// error explaining how to install it.
func FindWhisper() (string, error) {
	for _, name := range WhisperBinNames {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("whisper.cpp not found — install it with `brew install whisper-cpp`")
}

// DefaultModelName is the whisper model auto-downloaded on first use: the
// quantized English "small" model. It roughly halves the word error rate of
// the base model while staying fast on Apple Silicon (~190 MB).
const DefaultModelName = "ggml-small.en-q5_1.bin"

// DefaultModelURL is where the default model is fetched from (the official
// ggerganov/whisper.cpp Hugging Face repo).
const DefaultModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + DefaultModelName

// VADModelName and VADModelURL point at the Silero voice-activity-detection
// model whisper.cpp uses to skip non-speech audio. Without it, whisper often
// hallucinates words for background noise ("(keyboard clicking)", "thank
// you." on near-silence); with it, those segments are dropped entirely.
const (
	VADModelName = "ggml-silero-v5.1.2.bin"
	VADModelURL  = "https://huggingface.co/ggml-org/whisper-vad/resolve/main/" + VADModelName
)

// VoiceModels maps the friendly names accepted by /voice model to ggml files
// in the ggerganov/whisper.cpp repo. The non-.en entries are multilingual and
// auto-detect the spoken language.
var VoiceModels = map[string]string{
	"tiny.en":   "ggml-tiny.en-q5_1.bin",
	"base.en":   "ggml-base.en-q5_1.bin",
	"small.en":  "ggml-small.en-q5_1.bin", // the default
	"medium.en": "ggml-medium.en-q5_0.bin",
	"turbo":     "ggml-large-v3-turbo-q5_0.bin", // multilingual, best accuracy
}

// ResolveVoiceModel maps a user-supplied /voice model argument to a local
// file path. Aliases from VoiceModels resolve to files in the voice model
// dir (downloaded on demand); anything else is treated as a literal path.
func ResolveVoiceModel(name string) (path string, alias bool) {
	if file, ok := VoiceModels[strings.ToLower(strings.TrimSpace(name))]; ok {
		return file, true
	}
	return name, false
}

// WhisperHTTPClient downloads voice models. Downloads can be large, so the
// timeout is generous but finite.
var WhisperHTTPClient = &http.Client{Timeout: 30 * time.Minute}

// ModelDir returns ~/.prettylama/voice, creating it if needed.
func ModelDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".prettylama", "voice")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// Progress reports model download progress; Received of -1 marks the end.
type Progress struct {
	Received int64
	Total    int64
}

// Transcribe converts a 16 kHz WAV file to text using the local whisper.cpp
// binary. When modelPath is empty the default model is used and downloaded on
// first use. The prompt (conversation context) biases whisper's vocabulary;
// onProgress (if any) reports model download progress.
func Transcribe(ctx context.Context, wavPath, modelPath, prompt string, onProgress func(Progress)) (string, error) {
	bin, err := FindWhisper()
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(modelPath) == "" {
		modelPath, err = ensureModelFile(DefaultModelName, DefaultModelURL, onProgress)
		if err != nil {
			return "", err
		}
	} else if _, err := os.Stat(modelPath); err != nil {
		return "", fmt.Errorf("voice model not found at %s", modelPath)
	}

	if st, err := os.Stat(wavPath); err != nil || st.Size() == 0 {
		return "", errors.New("no audio recorded")
	}

	vadModel, err := ensureModelFile(VADModelName, VADModelURL, onProgress)
	if err != nil {
		// VAD is a nice-to-have; transcribe without it rather than failing
		vadModel = ""
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, whisperArgs(modelPath, wavPath, vadModel, prompt)...)
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return "", errors.New("transcription timed out")
	}
	if err != nil {
		return "", fmt.Errorf("whisper failed: %w", err)
	}
	return ParseWhisperOutput(string(out)), nil
}

// whisperArgs builds the whisper-cli argument list. English-only models get
// the language pinned (it is also the CLI default); multilingual models get
// auto-detection so non-English speech works.
func whisperArgs(modelPath, wavPath, vadModel, prompt string) []string {
	args := []string{"-m", modelPath, "-f", wavPath, "-nt", "-np"}
	if strings.Contains(filepath.Base(modelPath), ".en") {
		args = append(args, "-l", "en")
	} else {
		args = append(args, "-l", "auto")
	}
	if vadModel != "" {
		args = append(args, "--vad", "-vm", vadModel)
	}
	if p := strings.TrimSpace(prompt); p != "" {
		args = append(args, "--prompt", p)
	}
	return args
}

// ParseWhisperOutput cleans raw whisper-cli stdout into a transcript.
func ParseWhisperOutput(out string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(strings.TrimSpace(out)), " "))
}

// silenceHallucinations lists transcripts whisper is known to produce for
// non-speech audio (background noise, silence). When the whole capture
// transcribes to one of these, treat it as silence.
var silenceHallucinations = map[string]bool{
	"thank you":                            true,
	"thanks for watching":                  true,
	"thank you for watching":               true,
	"you":                                  true,
	"(keyboard clicking)":                  true,
	"(inaudible)":                          true,
	"(no speech)":                          true,
	"♪":                                    true,
	"♪♪":                                   true,
	"amara.org":                            true,
	"subtitles by the amara.org community": true,
}

// IsLikelySilence reports whether a transcript is one of whisper's known
// hallucinations for non-speech audio, so push-to-talk taps on noise don't
// send garbage into the chat.
func IsLikelySilence(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	t = strings.Trim(t, " .,!。")
	return t != "" && silenceHallucinations[t]
}

// ensureModelFile resolves a model file in the voice dir, downloading it on
// first use with progress reporting and an atomic temp+rename.
func ensureModelFile(name, url string, onProgress func(Progress)) (string, error) {
	dir, err := ModelDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return path, nil
	}
	return DownloadModel(url, path, onProgress)
}

// DownloadModel fetches a ggml model to dest atomically (temp file + rename),
// reporting progress through the optional callback. It returns dest.
func DownloadModel(url, dest string, onProgress func(Progress)) (string, error) {
	tmp := dest + ".tmp"
	if err := downloadModel(url, tmp, onProgress); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if onProgress != nil {
		onProgress(Progress{Received: -1})
	}
	return dest, nil
}

// downloadModel fetches a ggml model to dest with an atomic temp+rename
// pattern, reporting progress through the optional callback.
func downloadModel(url, dest string, onProgress func(Progress)) error {
	resp, err := WhisperHTTPClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}

	var received int64
	buf := make([]byte, 64*1024)
	var lastReport int64
	report := func(force bool) {
		if onProgress != nil && (force || received-lastReport >= 512*1024) {
			onProgress(Progress{Received: received, Total: resp.ContentLength})
			lastReport = received
		}
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			received += int64(n)
			report(false)
		}
		if rerr == io.EOF {
			report(true)
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	return f.Close()
}
