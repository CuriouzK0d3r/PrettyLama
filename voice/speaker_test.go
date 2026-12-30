package voice

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
)

// stubSpeak swaps the utterance command for a fast no-op and restores it,
// returning a counter of spoken sentences.
func stubSpeak(t *testing.T) *int32 {
	t.Helper()
	calls := int32(0)
	orig := SpeakCommand
	SpeakCommand = func(voiceName string, rate int, text string) *exec.Cmd {
		atomic.AddInt32(&calls, 1)
		return exec.Command("true")
	}
	t.Cleanup(func() { SpeakCommand = orig })
	return &calls
}

func TestSpeakerSpeaksAndDrains(t *testing.T) {
	calls := stubSpeak(t)
	events := make(chan Event, 8)
	s := NewSpeaker("Samantha", 200, events)

	s.Speak("first sentence")
	s.Speak("second sentence")

	select {
	case ev := <-events:
		if ev.Kind != EventDrained {
			t.Fatalf("event kind = %v, want drained", ev.Kind)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("drained event never arrived")
	}

	if got := atomic.LoadInt32(calls); got != 2 {
		t.Errorf("spoke %d sentences, want 2", got)
	}
}

func TestSpeakerStopDropsQueue(t *testing.T) {
	orig := SpeakCommand
	SpeakCommand = func(voiceName string, rate int, text string) *exec.Cmd {
		return exec.Command("sleep", "30")
	}
	t.Cleanup(func() { SpeakCommand = orig })

	events := make(chan Event, 8)
	s := NewSpeaker("", 0, events)

	s.Speak("this one is playing")
	deadline := time.Now().Add(2 * time.Second)
	for !s.Busy() {
		if time.Now().After(deadline) {
			t.Fatal("speaker never became busy")
		}
		time.Sleep(5 * time.Millisecond)
	}

	s.Speak("queued and dropped")
	start := time.Now()
	s.Stop()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Stop took %v, interrupt should be instant", elapsed)
	}
	if s.Busy() {
		t.Error("speaker still busy after Stop")
	}

	// the worker keeps running for the next turn
	calls := stubSpeak(t)
	s.Speak("back to work")
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("no drained event after post-Stop Speak")
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Errorf("spoke %d sentences after Stop, want 1", got)
	}
	s.Close()
}

func TestDownloadModelProgress(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "307200")
		w.Write(make([]byte, 300*1024))
	}))
	defer ts.Close()

	var reports []Progress
	dir := t.TempDir()
	dest := filepath.Join(dir, "model.bin")
	if err := downloadModel(ts.URL, dest, func(p Progress) { reports = append(reports, p) }); err != nil {
		t.Fatalf("downloadModel: %v", err)
	}

	st, err := os.Stat(dest)
	if err != nil || st.Size() != 300*1024 {
		t.Fatalf("downloaded file wrong: %v %v", st, err)
	}
	if len(reports) == 0 {
		t.Fatal("no progress reports")
	}
	last := reports[len(reports)-1]
	if last.Received != 300*1024 || last.Total != 300*1024 {
		t.Errorf("final report = %+v", last)
	}
}

func TestEnsureModelSkipsExisting(t *testing.T) {
	dir := t.TempDir()
	// ModelDir always resolves to ~/.prettylama/voice, so point HOME there.
	testhome.Set(t, dir)
	voiceDir := filepath.Join(dir, ".prettylama", "voice")
	if err := os.MkdirAll(voiceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(voiceDir, DefaultModelName), []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}

	called := false
	path, err := ensureModelFile(DefaultModelName, DefaultModelURL, func(Progress) { called = true })
	if err != nil {
		t.Fatalf("ensureModelFile: %v", err)
	}
	if path != filepath.Join(voiceDir, DefaultModelName) {
		t.Errorf("path = %q", path)
	}
	if called {
		t.Error("should not download when the model already exists")
	}
}
