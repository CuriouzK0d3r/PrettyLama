package mascot

import "strings"

// HeroArt is the large PrettyLama llama, drawn in loose sketchy braille, in
// profile facing right: ears up, long neck, woolly body, four sturdy legs.
// It stars on the welcome screen; the compact mood poses in llamas.go are
// its pocket-sized sibling.
const HeroArt = `⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⣴⣫⡏⡆
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⡠⠊⠣⢉⠙⠤⡀
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⢰⠁⠀⠀⠈⠀⠀⣺
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⢸⠀⠀⠀⠁⢲⠉⠁
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠈⡆⠀⠀⠀⠈⡇
⠀⠀⠀⣠⠤⠤⠤⠄⠒⠒⠒⠒⠒⠦⠤⠤⠔⠒⠒⠒⠒⠇⠀⠀⠀⠀⢸
⢀⣠⠞⠀⢀⢀⠄⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⡀⠀⠀⢸
⢲⡿⠀⠀⠀⡇⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠈⢢⠀⡞
⠙⠒⣇⡄⢀⡇⠀⠀⠀⠀⠀⠈⡀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⡹
⠀⠀⠀⠉⠉⡷⡀⠀⠀⠀⠀⢠⠇⠀⠀⠀⠀⠀⠀⢀⠀⠀⠀⠀⡰⠃
⠀⠀⠀⠀⠀⢸⠘⡄⠀⠀⢠⠿⢤⠀⠀⠀⠀⢀⡠⠃⠀⣀⡴⠋
⠀⠀⠀⠀⠀⣎⡀⢹⠢⣀⡌⠀⠈⠙⠒⠲⠚⢹⠀⠀⣠⠏
⠀⠀⠀⠀⠀⡇⠰⠏⠀⡘⠀⠀⠀⠀⠀⠀⠀⢸⠛⢦⠃
⠀⠀⠀⠀⠀⢱⠀⣧⠀⢇⠀⠀⠀⠀⠀⠀⠀⡜⢀⠹
⠀⠀⠀⠀⠀⠈⢆⡹⣇⠘⡄⠀⠀⠀⠀⠀⢀⡇⢸⡜⢦
⠀⠀⠀⠀⠀⠀⠀⠙⠛⠲⢎⣢⠀⠀⠀⠀⠀⠳⢎⣫⠁
⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠠⠄`

// The hero's eye is a single braille cell on line 4 (index 3), column 25.
// Blinking swaps it for a lowered lid one row down. The right ear tip sits
// on line 1 (index 0), column 26; twitching tilts it up and outward.
const (
	heroEyeLine  = 3
	heroEyeCol   = 25
	heroEyeShut  = '⠌'
	heroEarLine  = 0
	heroEarCol   = 26
	heroEarFlick = '⠇'
	heroEarRest  = '⡆'
)

// Animation timing, in mascot frames (one frame ≈ 80ms): the llama blinks
// every couple of seconds and flicks an ear a little less often. The windows
// are offset so the two never fire together.
const (
	blinkPeriod  = 26
	blinkFrames  = 4
	twitchPeriod = 47
	twitchFrames = 4
)

// HeroPose returns the big welcome-screen llama. Every so often it blinks,
// and now and then an ear flicks, so even the idle mascot feels alive.
func HeroPose(frame int) Pose {
	art := HeroArt
	if frame%blinkPeriod >= blinkPeriod-blinkFrames {
		art = patchCell(art, heroEyeLine, heroEyeCol, heroEyeShut)
	}
	if frame%twitchPeriod >= twitchPeriod-twitchFrames {
		art = patchCell(art, heroEarLine, heroEarCol, heroEarFlick)
	}
	return Pose{Art: art, Mood: MoodHappy, Caption: "PrettyLama"}
}

// patchCell replaces one character of a line in a multi-line string.
func patchCell(art string, line, col int, ch rune) string {
	lines := strings.Split(art, "\n")
	if line < 0 || line >= len(lines) {
		return art
	}
	r := []rune(lines[line])
	if col < 0 || col >= len(r) {
		return art
	}
	r[col] = ch
	lines[line] = string(r)
	return strings.Join(lines, "\n")
}
