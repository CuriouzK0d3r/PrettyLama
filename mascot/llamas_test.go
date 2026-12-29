package mascot

import (
	"strings"
	"testing"
)

func TestEveryMoodHasPose(t *testing.T) {
	moods := []Mood{
		MoodThinking, MoodHappy, MoodExcited, MoodCurious, MoodWise,
		MoodSilly, MoodShocked, MoodSleepy, MoodWinking, MoodProud,
		MoodLove, MoodCool, MoodGrazing,
	}
	for _, m := range moods {
		p := GetPose(m)
		if p.Art == "" {
			t.Errorf("%s has empty art", m)
		}
		if p.Caption == "" {
			t.Errorf("%s has empty caption", m)
		}
		if p.Mood != m {
			t.Errorf("%s pose reports mood %s", m, p.Mood)
		}
	}
}

func TestGetPoseFallsBackToThinking(t *testing.T) {
	p := GetPose(Mood("nonexistent"))
	if p.Mood != MoodThinking {
		t.Errorf("fallback mood = %s, want thinking", p.Mood)
	}
}

func TestDetectMood(t *testing.T) {
	cases := map[string]Mood{
		"":                      MoodThinking,
		"plain statement":       MoodThinking,
		"wow!!":                 MoodHappy,
		"nice!":                 MoodHappy,
		"great job!!!":          MoodExcited,
		"😊😊😊":                   MoodExcited,
		"what? why? huh? when?": MoodShocked,
	}
	for text, want := range cases {
		if got := DetectMood(text); got != want {
			t.Errorf("DetectMood(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestDancingPoseCycles(t *testing.T) {
	first := DancingPose(0)
	again := DancingPose(len(moodSequence))
	if first.Mood != again.Mood {
		t.Errorf("dance sequence should wrap: %s != %s", first.Mood, again.Mood)
	}
}

func TestRandomPoseAndThinkingPoses(t *testing.T) {
	p := RandomPose()
	if p.Art == "" {
		t.Error("random pose has empty art")
	}
	tp := GetThinkingPoses()
	if len(tp) != 3 {
		t.Errorf("thinking poses = %d, want 3", len(tp))
	}
}

// All moods share one body silhouette; only a few braille cells (face) and
// the decoration lines may differ between frames. Grazing swaps the whole
// body but keeps the same line count so the bubble height never jumps.
func TestMoodsShareBodySilhouette(t *testing.T) {
	baseLines := len(baseLlama)
	for _, p := range poses {
		lines := strings.Split(p.Art, "\n")
		if len(lines) != baseLines && len(lines) != baseLines+1 {
			t.Errorf("%s: art has %d lines, want %d or %d (body + one decoration)",
				p.Mood, len(lines), baseLines, baseLines+1)
		}
		if lipglossWidth(p.Art) > 24 {
			t.Errorf("%s: art wider than expected: %d", p.Mood, lipglossWidth(p.Art))
		}
	}
}

// The grazing body's legs must sit on the same lines as the standing body,
// so cycling into the graze does not shift the mascot vertically.
func TestGrazingBodyAlignsWithBase(t *testing.T) {
	if len(grazeBody) != len(baseLlama) {
		t.Fatalf("graze body has %d lines, want %d", len(grazeBody), len(baseLlama))
	}
	for i := range baseLlama {
		wb := len([]rune(baseLlama[i]))
		wg := len([]rune(grazeBody[i]))
		if wg > wb+6 {
			t.Errorf("graze line %d much wider than base: %d vs %d", i, wg, wb)
		}
	}
}

// lipglossWidth returns the widest line, in runes (braille cells are width 1).
func lipglossWidth(s string) int {
	w := 0
	for _, l := range strings.Split(s, "\n") {
		if n := len([]rune(l)); n > w {
			w = n
		}
	}
	return w
}

func TestHeroPose(t *testing.T) {
	open := HeroPose(0)
	if open.Art == "" {
		t.Fatal("hero art is empty")
	}
	lines := strings.Split(open.Art, "\n")
	if len(lines) != 17 {
		t.Errorf("hero has %d lines, want 17", len(lines))
	}

	eyeChar := func(p Pose) rune {
		ls := strings.Split(p.Art, "\n")
		return []rune(ls[heroEyeLine])[heroEyeCol]
	}
	const eyeOpen = '⢲'

	// open by default
	if got := eyeChar(open); got != eyeOpen {
		t.Errorf("open hero eye = %q, want %q", got, eyeOpen)
	}

	// inside the blink window the lid is lowered
	blinking := HeroPose(blinkPeriod - 1)
	if got := eyeChar(blinking); got != heroEyeShut {
		t.Errorf("blinking hero eye = %q, want %q", got, heroEyeShut)
	}

	// and the blink ends
	again := HeroPose(blinkPeriod + blinkFrames)
	if got := eyeChar(again); got != eyeOpen {
		t.Errorf("hero eye after blink = %q, want %q", got, eyeOpen)
	}
}

func TestHeroEarTwitch(t *testing.T) {
	earChar := func(p Pose) rune {
		ls := strings.Split(p.Art, "\n")
		return []rune(ls[heroEarLine])[heroEarCol]
	}

	// ear at rest normally
	if got := earChar(HeroPose(0)); got != heroEarRest {
		t.Errorf("hero ear at rest = %q, want %q", got, heroEarRest)
	}

	// flicks inside the twitch window
	twitching := HeroPose(twitchPeriod - 1)
	if got := earChar(twitching); got != heroEarFlick {
		t.Errorf("twitching hero ear = %q, want %q", got, heroEarFlick)
	}

	// and settles back
	if got := earChar(HeroPose(twitchPeriod + twitchFrames)); got != heroEarRest {
		t.Errorf("hero ear after twitch = %q, want %q", got, heroEarRest)
	}

	// blink and twitch windows never coincide: inside the twitch window the
	// eye must still be open, and vice versa
	for f := 0; f < twitchPeriod*twitchFrames; f++ {
		blinking := f%blinkPeriod >= blinkPeriod-blinkFrames
		twitching := f%twitchPeriod >= twitchPeriod-twitchFrames
		if blinking && twitching {
			t.Fatalf("blink and twitch overlap at frame %d", f)
		}
	}
}
