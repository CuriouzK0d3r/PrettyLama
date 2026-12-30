package voice

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTtsCandidates pins the per-platform binary priority order.
func TestTtsCandidates(t *testing.T) {
	cases := map[string][]string{
		"darwin":  {"say"},
		"windows": {"powershell", "pwsh"},
		"linux":   {"espeak-ng", "espeak", "flite"},
		"freebsd": {"espeak-ng", "espeak", "flite"},
	}
	for goos, want := range cases {
		if got := ttsCandidates(goos); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("ttsCandidates(%s) = %v, want %v", goos, got, want)
		}
	}
}

func TestSpeakCmdDarwin(t *testing.T) {
	cmd := speakCmdFor("darwin", "say", "Samantha", 180, "hello")
	if cmd.Path == "" || !strings.HasSuffix(cmd.Path, "say") {
		t.Errorf("darwin binary = %q", cmd.Path)
	}
	args := strings.Join(cmd.Args, " ")
	for _, want := range []string{"-v Samantha", "-r 180", "hello"} {
		if !strings.Contains(args, want) {
			t.Errorf("darwin args %q missing %q", args, want)
		}
	}

	// empty voice/rate stay omitted
	cmd = speakCmdFor("darwin", "say", "", 0, "hi")
	if got := strings.Join(cmd.Args, " "); strings.Contains(got, "-v") || strings.Contains(got, "-r") {
		t.Errorf("darwin args %q should omit -v/-r", got)
	}
}

func TestSpeakCmdWindows(t *testing.T) {
	cmd := speakCmdFor("windows", "powershell", "Microsoft Zira", 200, "it's ready")
	// on Windows exec resolves the name to ...\powershell.exe
	if bin := strings.TrimSuffix(strings.ToLower(filepath.Base(cmd.Path)), ".exe"); bin != "powershell" {
		t.Errorf("windows binary = %q", cmd.Path)
	}
	if !strings.Contains(strings.Join(cmd.Args, " "), "-NoProfile -Command") {
		t.Errorf("windows args = %v", cmd.Args)
	}
	script := cmd.Args[len(cmd.Args)-1]
	for _, want := range []string{
		"System.Speech.Synthesis.SpeechSynthesizer",
		"$s.SelectVoice('Microsoft Zira')",
		"$s.Rate = 1",             // 200 wpm → 200/25-7 = 1
		"$s.Speak('it''s ready')", // ' doubled inside the literal
	} {
		if !strings.Contains(script, want) {
			t.Errorf("windows script missing %q:\n%s", want, script)
		}
	}

	// no voice/rate → minimal script
	cmd = speakCmdFor("windows", "powershell", "", 0, "hi")
	script = cmd.Args[len(cmd.Args)-1]
	if strings.Contains(script, "SelectVoice") || strings.Contains(script, "$s.Rate") {
		t.Errorf("windows script should omit voice/rate:\n%s", script)
	}
}

func TestSpeakCmdLinuxEspeak(t *testing.T) {
	for _, bin := range []string{"espeak-ng", "espeak"} {
		cmd := speakCmdFor("linux", bin, "en-us", 150, "hello")
		if !strings.HasSuffix(cmd.Path, bin) {
			t.Errorf("binary = %q, want %s", cmd.Path, bin)
		}
		args := strings.Join(cmd.Args, " ")
		for _, want := range []string{"-v en-us", "-s 150", "hello"} {
			if !strings.Contains(args, want) {
				t.Errorf("%s args %q missing %q", bin, args, want)
			}
		}
	}
}

func TestSpeakCmdLinuxFlite(t *testing.T) {
	cmd := speakCmdFor("linux", "flite", "kal", 150, "hello")
	if !strings.HasSuffix(cmd.Path, "flite") {
		t.Errorf("binary = %q", cmd.Path)
	}
	// flite has no voice/rate flags for bundled voices
	got := strings.Join(cmd.Args, " ")
	if strings.Contains(got, "-v") || strings.Contains(got, "-s") {
		t.Errorf("flite args %q should not carry voice/rate flags", got)
	}
	if !strings.Contains(got, "-t hello") {
		t.Errorf("flite args %q missing text", got)
	}
}

func TestSapiRate(t *testing.T) {
	cases := []struct{ wpm, want int }{
		{175, 0},  // SAPI default
		{50, -5},  // slow end
		{500, 10}, // fast end
		{25, -6},  // below the UI's 50 floor still maps cleanly
		{600, 10}, // clamps at the ceiling
	}
	for _, c := range cases {
		if got := sapiRate(c.wpm); got != c.want {
			t.Errorf("sapiRate(%d) = %d, want %d", c.wpm, got, c.want)
		}
	}
}

func TestPsQuote(t *testing.T) {
	if got := psQuote("hello"); got != "'hello'" {
		t.Errorf("psQuote(hello) = %s", got)
	}
	if got := psQuote("it's"); got != "'it''s'" {
		t.Errorf("psQuote(it's) = %s", got)
	}
}
