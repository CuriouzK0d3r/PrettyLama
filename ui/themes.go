package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	Name          string
	Primary       lipgloss.Color
	Secondary     lipgloss.Color
	Accent        lipgloss.Color
	Background    lipgloss.Color
	Surface       lipgloss.Color
	SurfaceActive lipgloss.Color
	Foreground    lipgloss.Color
	Subtle        lipgloss.Color
	Success       lipgloss.Color
	Error         lipgloss.Color
	Warning       lipgloss.Color
	BorderColor   lipgloss.Color
	MascotColor   lipgloss.Color

	// IsLight marks paper-light themes so rendering code can pick
	// dark-on-light foregrounds and dim carefully (e.g. code blocks).
	IsLight bool

	// OverlayBackdrop fills the screen behind centered modals (help,
	// sessions, approval cards) so the live chat behind reads as dimmed.
	OverlayBackdrop lipgloss.Color
}

var Ocean = Theme{
	Name:            "Ocean",
	Primary:         lipgloss.Color("#7FC8E8"),
	Secondary:       lipgloss.Color("#4E7A94"),
	Accent:          lipgloss.Color("#E3B778"),
	Background:      lipgloss.Color("#0C1722"),
	Surface:         lipgloss.Color("#13202F"),
	SurfaceActive:   lipgloss.Color("#1B2D40"),
	Foreground:      lipgloss.Color("#D9E4EC"),
	Subtle:          lipgloss.Color("#5B7183"),
	Success:         lipgloss.Color("#7FBF8E"),
	Error:           lipgloss.Color("#D97A7A"),
	Warning:         lipgloss.Color("#E0A030"),
	BorderColor:     lipgloss.Color("#24384A"),
	MascotColor:     lipgloss.Color("#E3B778"),
	OverlayBackdrop: lipgloss.Color("#060B12"),
}

var Sunset = Theme{
	Name:            "Sunset",
	Primary:         lipgloss.Color("#E8917C"),
	Secondary:       lipgloss.Color("#A06B5E"),
	Accent:          lipgloss.Color("#D9A86C"),
	Background:      lipgloss.Color("#211713"),
	Surface:         lipgloss.Color("#2A1D18"),
	SurfaceActive:   lipgloss.Color("#35251E"),
	Foreground:      lipgloss.Color("#F0E2D8"),
	Subtle:          lipgloss.Color("#8A7066"),
	Success:         lipgloss.Color("#96BE8D"),
	Error:           lipgloss.Color("#D97A7A"),
	Warning:         lipgloss.Color("#E0B050"),
	BorderColor:     lipgloss.Color("#433028"),
	MascotColor:     lipgloss.Color("#D9A86C"),
	OverlayBackdrop: lipgloss.Color("#120B08"),
}

var Forest = Theme{
	Name:            "Forest",
	Primary:         lipgloss.Color("#9CC49A"),
	Secondary:       lipgloss.Color("#5F8266"),
	Accent:          lipgloss.Color("#CBBE8C"),
	Background:      lipgloss.Color("#131A12"),
	Surface:         lipgloss.Color("#1A2418"),
	SurfaceActive:   lipgloss.Color("#222E1F"),
	Foreground:      lipgloss.Color("#DEE7D8"),
	Subtle:          lipgloss.Color("#6D8069"),
	Success:         lipgloss.Color("#96BE8D"),
	Error:           lipgloss.Color("#D97A7A"),
	Warning:         lipgloss.Color("#D9C35A"),
	BorderColor:     lipgloss.Color("#2C3A29"),
	MascotColor:     lipgloss.Color("#CBBE8C"),
	OverlayBackdrop: lipgloss.Color("#0A0F09"),
}

var Cyberpunk = Theme{
	Name:            "Cyberpunk",
	Primary:         lipgloss.Color("#C77DBE"),
	Secondary:       lipgloss.Color("#6E5480"),
	Accent:          lipgloss.Color("#74B8B4"),
	Background:      lipgloss.Color("#131018"),
	Surface:         lipgloss.Color("#1A1620"),
	SurfaceActive:   lipgloss.Color("#241E2C"),
	Foreground:      lipgloss.Color("#E0DAE8"),
	Subtle:          lipgloss.Color("#776C85"),
	Success:         lipgloss.Color("#8FBE8F"),
	Error:           lipgloss.Color("#D97A8C"),
	Warning:         lipgloss.Color("#E8B04A"),
	BorderColor:     lipgloss.Color("#322A3E"),
	MascotColor:     lipgloss.Color("#C77DBE"),
	OverlayBackdrop: lipgloss.Color("#0A080E"),
}

var Retro = Theme{
	Name:            "Retro",
	Primary:         lipgloss.Color("#D9A24A"),
	Secondary:       lipgloss.Color("#9C7A44"),
	Accent:          lipgloss.Color("#E8CE9A"),
	Background:      lipgloss.Color("#1A1916"),
	Surface:         lipgloss.Color("#232119"),
	SurfaceActive:   lipgloss.Color("#2D2921"),
	Foreground:      lipgloss.Color("#E6E0D2"),
	Subtle:          lipgloss.Color("#82796B"),
	Success:         lipgloss.Color("#96BE8D"),
	Error:           lipgloss.Color("#D97A6A"),
	Warning:         lipgloss.Color("#E5B84A"),
	BorderColor:     lipgloss.Color("#3A362C"),
	MascotColor:     lipgloss.Color("#D9A24A"),
	OverlayBackdrop: lipgloss.Color("#100F0C"),
}

// Dawn is a warm paper-light theme (solarized-light family).
var Dawn = Theme{
	Name:            "Dawn",
	Primary:         lipgloss.Color("#9A5B2E"),
	Secondary:       lipgloss.Color("#8C6B50"),
	Accent:          lipgloss.Color("#8C6D1F"),
	Background:      lipgloss.Color("#FAF6F0"),
	Surface:         lipgloss.Color("#F2EBDF"),
	SurfaceActive:   lipgloss.Color("#E9DFCC"),
	Foreground:      lipgloss.Color("#3B3228"),
	Subtle:          lipgloss.Color("#84796B"),
	Success:         lipgloss.Color("#4E7A4E"),
	Error:           lipgloss.Color("#C0503D"),
	Warning:         lipgloss.Color("#A87A1E"),
	BorderColor:     lipgloss.Color("#DCD0BC"),
	MascotColor:     lipgloss.Color("#9A5B2E"),
	IsLight:         true,
	OverlayBackdrop: lipgloss.Color("#EBE3D4"),
}

// Frost is a cool slate light theme (VS Code light family).
var Frost = Theme{
	Name:            "Frost",
	Primary:         lipgloss.Color("#2E6FA3"),
	Secondary:       lipgloss.Color("#5C7A94"),
	Accent:          lipgloss.Color("#8A6D1F"),
	Background:      lipgloss.Color("#F5F7F9"),
	Surface:         lipgloss.Color("#ECEFF2"),
	SurfaceActive:   lipgloss.Color("#E0E6EB"),
	Foreground:      lipgloss.Color("#2C353D"),
	Subtle:          lipgloss.Color("#6E7A85"),
	Success:         lipgloss.Color("#4E7A5E"),
	Error:           lipgloss.Color("#C04A4A"),
	Warning:         lipgloss.Color("#A87A1E"),
	BorderColor:     lipgloss.Color("#D3DADF"),
	MascotColor:     lipgloss.Color("#2E6FA3"),
	IsLight:         true,
	OverlayBackdrop: lipgloss.Color("#E3E8EC"),
}

var Themes = []Theme{Ocean, Sunset, Forest, Cyberpunk, Retro, Dawn, Frost}

var CurrentTheme = Ocean

func SetTheme(idx int) {
	if idx >= 0 && idx < len(Themes) {
		CurrentTheme = Themes[idx]
	}
}

func SetThemeByName(name string) bool {
	for i, t := range Themes {
		if strings.EqualFold(t.Name, name) {
			SetTheme(i)
			return true
		}
	}
	return false
}

func GetThemeIndex() int {
	for i, t := range Themes {
		if t.Name == CurrentTheme.Name {
			return i
		}
	}
	return 0
}

func CycleTheme() {
	idx := GetThemeIndex()
	SetTheme((idx + 1) % len(Themes))
}

// themeNames returns the display list of theme names for /theme errors.
func themeNames() string {
	names := make([]string, len(Themes))
	for i, t := range Themes {
		names[i] = strings.ToLower(t.Name)
	}
	return strings.Join(names, ", ")
}
