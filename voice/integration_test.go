package voice

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRecorderIntegration and TestTranscribeIntegration exercise the real
// ffmpeg / whisper-cli pipeline. They are skipped unless opted in:
//
//	VOICE_INTEGRATION=1 go test ./voice -run Integration -v
//
//	TestRecorderIntegration records VOICE_SECONDS (default 2) from the default
//	microphone. TestTranscribeIntegration additionally transcribes the capture
//	with the default model (downloading it on first use).
func TestRecorderIntegration(t *testing.T) {
	if os.Getenv("VOICE_INTEGRATION") == "" {
		t.Skip("set VOICE_INTEGRATION=1 to run")
	}

	var r Recorder
	if err := r.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if !r.Recording() {
		t.Fatal("recorder should report recording")
	}

	// let it capture a moment of audio
	for r.Elapsed() < 1500*time.Millisecond {
		time.Sleep(50 * time.Millisecond)
	}

	path, err := r.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	defer os.Remove(path)

	st, err := os.Stat(path)
	if err != nil || st.Size() < 1000 {
		t.Fatalf("recorded file too small: %v %v", st, err)
	}

	// WAV magic: RIFF header
	head := make([]byte, 4)
	f, _ := os.Open(path)
	f.Read(head)
	f.Close()
	if string(head) != "RIFF" {
		t.Errorf("not a RIFF/WAV file: %q", string(head))
	}
}

func TestTranscribeIntegration(t *testing.T) {
	if os.Getenv("VOICE_INTEGRATION") == "" {
		t.Skip("set VOICE_INTEGRATION=1 to run")
	}

	var r Recorder
	if err := r.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	time.Sleep(2 * time.Second)
	path, err := r.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	defer os.Remove(path)

	text, err := Transcribe(context.Background(), path, "", "", nil)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	t.Logf("heard: %q", text)
	if strings.Contains(text, "\n") {
		t.Errorf("transcript should be single-line: %q", text)
	}
}
