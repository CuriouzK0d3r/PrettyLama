package mascot

import (
	"math/rand"
	"strings"
)

type Mood string

const (
	MoodThinking Mood = "thinking"
	MoodHappy    Mood = "happy"
	MoodExcited  Mood = "excited"
	MoodCurious  Mood = "curious"
	MoodWise     Mood = "wise"
	MoodSilly    Mood = "silly"
	MoodShocked  Mood = "shocked"
	MoodSleepy   Mood = "sleepy"
	MoodWinking  Mood = "winking"
	MoodProud    Mood = "proud"
	MoodLove     Mood = "love"
	MoodCool     Mood = "cool"
	MoodGrazing  Mood = "grazing"
)

type Pose struct {
	Art     string
	Mood    Mood
	Caption string
}

// baseLlama is the PrettyLama mascot: a sketchy braille llama in profile,
// facing right, with tall ears, a steep neck, long legs and a droopy tail.
// A few stray ticks along the back, mane and rump suggest the wool. Every
// mood reuses this exact body and re-draws a few braille cells (the eye and
// the muzzle) so the silhouette never jumps between frames.
var baseLlama = []string{
	`              ⡸⠮⠌⢞⡥`,
	`             ⣶⠁ ⠘⠆⢀`,
	`           ⡀⢼⠓ ⡨⠌⠌⠄`,
	`          ⠠⣺⠁ ⡈⠇`,
	`⠐⡚⡬⠞⠒⠒⢒⢒⠒⢓⢁⠁  ⢶`,
	`⠘⢃⣞          ⡘⠇`,
	`  ⢐⡎⡤⡠⡠ ⡀⡠⡠⡨⠬⢔⠧`,
	`    ⠧ ⢧⢁⢁   ⠧ ⠧`,
	`    ⠧ ⡋     ⠧ ⣘`,
	`    ⠧ ⣘     ⠧ ⣘`,
	`    ⠏⠌⢜⠌⠄   ⠏⠌⢜⠌⠄`,
}

// grazeBody is the grazing variant of the body: the neck sweeps down and
// forward, clear of the forelegs, and the muzzle reaches the grass tufts.
// The leading blank lines keep the legs aligned with baseLlama so poses can
// swap without the bubble jumping.
var grazeBody = []string{
	``,
	``,
	``,
	`          ⠠`,
	`⠐⡚⡬⠞⠒⠒⢒⢒⠒⢓⢁⢑⡎⠠⡠`,
	`⠘⢃⣞          ⣙⣏⠻⡤`,
	`  ⢐⡎⡤⡠⡠ ⡀⡠⡠⡨⠬⢔⠧⢁⢛⡵⡤`,
	`    ⠧ ⢧⢁⢁   ⠧ ⠧  ⢧⣽⢑`,
	`    ⠧ ⡋     ⠧ ⣘`,
	`    ⠧ ⣘     ⠧ ⣘`,
	`    ⠏⠌⢜⠌⠄   ⠏⠌⢜⠌⠄`,
}

// patch rewrites a single braille cell of the base art: the character at
// (line, col) is replaced with ch.
type patch struct {
	line, col int
	ch        string
}

// moodSpec describes one mood: its caption, an optional alternate body (for
// poses like grazing that redraw the whole silhouette), the face patches
// applied to that body, and optional decoration lines above or below.
type moodSpec struct {
	caption string
	body    []string
	patches []patch
	above   []string
	below   []string
}

var moodSpecs = map[Mood]moodSpec{
	MoodThinking: {
		caption: "Hmm, let me think...",
		patches: []patch{{1, 16, "⠖"}, {1, 17, "⡀"}, {2, 18, "⠕"}},
	},
	MoodHappy: {
		caption: "Happy llama!",
		patches: []patch{{1, 16, "⠔"}, {1, 17, "⠊"}, {2, 18, "⠌"}},
	},
	MoodExcited: {
		caption: "Oh oh oh!!",
		patches: []patch{{1, 16, "⣇"}, {1, 17, "⠥"}, {2, 18, "⠔"}},
		above:   []string{"            !  !"},
	},
	MoodCurious: {
		caption: "What's that?",
		patches: []patch{{1, 16, "⠐"}, {2, 18, "⠔"}},
		below:   []string{"            ?    ?"},
	},
	MoodWise: {
		caption: "Ancient llama wisdom...",
		patches: []patch{{1, 16, "⠚"}, {1, 17, "⠖"}, {2, 18, "⠔"}},
		below:   []string{"               ☯"},
	},
	MoodSilly: {
		caption: "Derp!",
		patches: []patch{{1, 16, "⠫"}, {1, 17, "⣢"}, {2, 18, "⠮"}},
		below:   []string{"               Ⱶ"},
	},
	MoodShocked: {
		caption: "WHAAAAAT?!",
		patches: []patch{{1, 16, "⣧"}, {1, 17, "⠧"}, {2, 17, "⠄"}, {2, 18, "⠞"}},
		above:   []string{"           !  !  !"},
	},
	MoodSleepy: {
		caption: "Zzz...",
		patches: []patch{{1, 16, "⠌"}, {1, 17, "⠤"}},
		below:   []string{"              z Z z"},
	},
	MoodWinking: {
		caption: "I got you!",
		patches: []patch{{1, 16, "⠌"}, {2, 18, "⠎"}},
		below:   []string{"                ✦"},
	},
	MoodProud: {
		caption: "Nailed it!",
		patches: []patch{{1, 16, "⢘"}, {1, 17, "⠇"}, {2, 18, "⠜"}},
		above:   []string{"               ♛"},
	},
	MoodLove: {
		caption: "I love this!",
		patches: []patch{{1, 16, "⡛"}, {1, 17, "⠗"}},
		above:   []string{"           ♥   ♥"},
	},
	MoodCool: {
		caption: "Too cool 😎",
		patches: []patch{{1, 16, "⠞"}, {1, 17, "⠞"}},
	},
	MoodGrazing: {
		caption: "Grazing for ideas...",
		body:    grazeBody,
	},
}

// buildArt renders the mood's art: decorations above, the patched body, and
// decorations below. Patches are applied to the body alone so their line
// indices stay valid regardless of decorations.
func buildArt(m Mood) string {
	spec, ok := moodSpecs[m]
	if !ok {
		m = MoodThinking
		spec = moodSpecs[m]
	}
	bodySrc := spec.body
	if bodySrc == nil {
		bodySrc = baseLlama
	}
	body := make([]string, len(bodySrc))
	copy(body, bodySrc)
	for _, p := range spec.patches {
		if p.line < 0 || p.line >= len(body) {
			continue
		}
		r := []rune(body[p.line])
		if p.col < 0 || p.col >= len(r) {
			continue
		}
		r[p.col] = []rune(p.ch)[0]
		body[p.line] = string(r)
	}
	lines := make([]string, 0, len(spec.above)+len(body)+len(spec.below))
	lines = append(lines, spec.above...)
	lines = append(lines, body...)
	lines = append(lines, spec.below...)
	return strings.Join(lines, "\n")
}

var poses = func() map[Mood]Pose {
	poses := make(map[Mood]Pose, len(moodSpecs))
	for m, spec := range moodSpecs {
		poses[m] = Pose{Art: buildArt(m), Mood: m, Caption: spec.caption}
	}
	return poses
}()

var moodSequence = []Mood{
	MoodThinking,
	MoodCurious,
	MoodWise,
	MoodExcited,
	MoodHappy,
	MoodThinking,
	MoodGrazing,
	MoodWinking,
	MoodWise,
	MoodHappy,
}

func GetPose(mood Mood) Pose {
	if p, ok := poses[mood]; ok {
		return p
	}
	return poses[MoodThinking]
}

func RandomPose() Pose {
	keys := make([]Mood, 0, len(poses))
	for k := range poses {
		keys = append(keys, k)
	}
	return poses[keys[rand.Intn(len(keys))]]
}

func GetThinkingPoses() []Pose {
	return []Pose{
		poses[MoodThinking],
		poses[MoodCurious],
		poses[MoodWise],
	}
}

func DetectMood(text string) Mood {
	if len(text) == 0 {
		return MoodThinking
	}

	excited := 0
	happy := 0
	shocked := 0

	for _, r := range text {
		switch r {
		case '!':
			excited++
		case '♥', '❤', '💕', '😊', '😄', '😂', '🤣':
			happy++
		case '?':
			shocked++
		}
	}

	if shocked > 3 {
		return MoodShocked
	}
	if excited > 2 || happy > 2 {
		return MoodExcited
	}
	if happy > 0 || excited > 0 {
		return MoodHappy
	}

	return poses[MoodThinking].Mood
}

func DancingPose(frame int) Pose {
	return GetPose(moodSequence[frame%len(moodSequence)])
}
