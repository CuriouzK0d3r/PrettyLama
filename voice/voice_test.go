package voice

import (
	"strings"
	"testing"
)

func TestDefaultAudioInput(t *testing.T) {
	if got := DefaultAudioInput("darwin"); got != ":0" {
		t.Errorf("darwin input = %q, want :0", got)
	}
	if got := DefaultAudioInput("linux"); got != "default" {
		t.Errorf("linux input = %q, want default", got)
	}
	if got := DefaultAudioInput("windows"); got != "" {
		t.Errorf("windows input = %q, want empty", got)
	}
}

func TestRecorderArgs(t *testing.T) {
	args := recorderArgs("darwin", ":0", "/tmp/a.wav")
	want := []string{"-y", "-hide_banner", "-loglevel", "error",
		"-f", "avfoundation", "-i", ":0",
		"-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "/tmp/a.wav"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Errorf("darwin args = %v, want %v", args, want)
	}

	if args := recorderArgs("windows", "", "x.wav"); args != nil {
		t.Errorf("windows args should be nil, got %v", args)
	}
}

func TestParseWhisperOutput(t *testing.T) {
	cases := map[string]string{
		"  Hello   world. \n":  "Hello world.",
		"\n\n":                 "",
		"line one\nline two\n": "line one line two",
		"multiple   spaces   ": "multiple spaces",
	}
	for in, want := range cases {
		if got := ParseWhisperOutput(in); got != want {
			t.Errorf("ParseWhisperOutput(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWhisperArgs(t *testing.T) {
	base := whisperArgs("/m/ggml-small.en-q5_1.bin", "/tmp/a.wav", "/m/vad.bin", "")
	want := []string{"-m", "/m/ggml-small.en-q5_1.bin", "-f", "/tmp/a.wav", "-nt", "-np",
		"-l", "en", "--vad", "-vm", "/m/vad.bin"}
	if strings.Join(base, " ") != strings.Join(want, " ") {
		t.Errorf("english model args = %v, want %v", base, want)
	}

	multi := whisperArgs("/m/ggml-large-v3-turbo-q5_0.bin", "/tmp/a.wav", "", "context words")
	wantM := []string{"-m", "/m/ggml-large-v3-turbo-q5_0.bin", "-f", "/tmp/a.wav", "-nt", "-np",
		"-l", "auto", "--prompt", "context words"}
	if strings.Join(multi, " ") != strings.Join(wantM, " ") {
		t.Errorf("multilingual model args = %v, want %v", multi, wantM)
	}

	prompted := whisperArgs("/m/ggml-small.en-q5_1.bin", "/tmp/a.wav", "/m/vad.bin", "context words")
	found := false
	for i, a := range prompted {
		if a == "--prompt" && prompted[i+1] == "context words" {
			found = true
		}
	}
	if !found {
		t.Errorf("prompt missing from args: %v", prompted)
	}
}

func TestResolveVoiceModel(t *testing.T) {
	if path, alias := ResolveVoiceModel("small.en"); !alias || path != "ggml-small.en-q5_1.bin" {
		t.Errorf("alias small.en = %q %v", path, alias)
	}
	if path, alias := ResolveVoiceModel("  TURBO "); !alias || path != "ggml-large-v3-turbo-q5_0.bin" {
		t.Errorf("alias turbo = %q %v", path, alias)
	}
	if path, alias := ResolveVoiceModel("/models/custom.bin"); alias || path != "/models/custom.bin" {
		t.Errorf("literal path should not resolve as alias: %q %v", path, alias)
	}
}

func TestIsLikelySilence(t *testing.T) {
	hallucinations := []string{
		"Thank you.", "thank you", "You.", "(keyboard clicking)", "(inaudible)",
		"Thanks for watching!", "♪",
	}
	for _, h := range hallucinations {
		if !IsLikelySilence(h) {
			t.Errorf("IsLikelySilence(%q) = false, want true", h)
		}
	}
	real := []string{
		"Thank you for the help with the goroutine",
		"you were right about the merge",
		"What is a channel?",
		"",
	}
	for _, r := range real {
		if IsLikelySilence(r) {
			t.Errorf("IsLikelySilence(%q) = true, want false", r)
		}
	}
}

func TestChunkerSplitsAtSentenceEnds(t *testing.T) {
	var c Chunker
	got := c.Feed("This is the first sentence. And here is another one already!")
	if len(got) != 2 {
		t.Fatalf("Feed = %v", got)
	}
	if got[0] != "This is the first sentence." {
		t.Errorf("chunk 0 = %q", got[0])
	}
	if got[1] != "And here is another one already!" {
		t.Errorf("chunk 1 = %q", got[1])
	}
	if tail := c.Flush(); tail != "" {
		t.Errorf("Flush = %q, want empty", tail)
	}
}

func TestChunkerShortLeadInMergesWithNextSentence(t *testing.T) {
	var c Chunker
	got := c.Feed("Sure! Here is a longer explanation of the whole idea.")
	if len(got) != 1 {
		t.Fatalf("expected merged sentence, got %v", got)
	}
	if got[0] != "Sure! Here is a longer explanation of the whole idea." {
		t.Errorf("merged chunk = %q", got[0])
	}
}

func TestChunkerFlushSpeaksRemainder(t *testing.T) {
	var c Chunker
	if got := c.Feed("Yes."); len(got) != 0 {
		t.Fatalf("short fragment should stay buffered, got %v", got)
	}
	if tail := c.Flush(); tail != "Yes." {
		t.Errorf("Flush = %q, want %q", tail, "Yes.")
	}
}

func TestChunkerFeedsAcrossChunks(t *testing.T) {
	var c Chunker
	if got := c.Feed("Here is a sentence that arr"); len(got) != 0 {
		t.Fatalf("mid-word feed should not emit, got %v", got)
	}
	got := c.Feed("ives over two chunks. Then another sentence arrives here.")
	if len(got) != 2 {
		t.Fatalf("Feed = %v", got)
	}
	if got[0] != "Here is a sentence that arrives over two chunks." {
		t.Errorf("chunk 0 = %q", got[0])
	}
	if got[1] != "Then another sentence arrives here." {
		t.Errorf("chunk 1 = %q", got[1])
	}
}

func TestChunkerForcesLongUnpunctuatedText(t *testing.T) {
	var c Chunker
	long := strings.Repeat("word ", 200) // 1000 chars, no terminators
	got := c.Feed(long)
	if len(got) != 1 {
		t.Fatalf("expected forced emit, got %d chunks", len(got))
	}
}

func TestChunkerSkipsPureWhitespace(t *testing.T) {
	var c Chunker
	got := c.Feed("\n\n   \nThis sentence is long enough to emit by itself.")
	if len(got) != 1 || got[0] != "This sentence is long enough to emit by itself." {
		t.Fatalf("Feed = %v", got)
	}
}

func TestStripMarkdown(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"**bold** and *italic* text here", "bold and italic text here"},
		{"`inline code` stays", "inline code stays"},
		{"# Heading\nbody line", "Heading body line"},
		{"- item one\n- item two", "item one item two"},
		{"[link text](https://x.example) end", "link text end"},
		{"see [1] and [12] citations", "see and citations"},
		{"> a quoted line", "a quoted line"},
		{"intro ```go\ncode()\n``` outro", "intro outro"},
		{"1. first\n2. second", "first second"},
		{"text with <b>html</b> tags", "text with html tags"},
	}
	for _, tc := range cases {
		if got := StripMarkdown(tc.in); got != tc.want {
			t.Errorf("StripMarkdown(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStripMarkdownUnterminatedCodeBlock(t *testing.T) {
	got := StripMarkdown("before ```\nsilent code")
	if got != "before" {
		t.Errorf("unterminated fence: got %q, want %q", got, "before")
	}
}
