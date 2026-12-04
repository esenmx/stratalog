package ui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// palette is the TUI's foreground colors for one terminal background.
type palette struct {
	Key, String, Literal, Error, Cursor    string
	Critical, ErrorLevel, Warning, Success string
}

// Catppuccin (github.com/catppuccin/palette) Mocha accents for dark
// terminals; each clears WCAG 4.5 on the dark backgrounds in theme_test.go.
var mocha = palette{
	Key:        "#89b4fa", // blue
	String:     "#a6e3a1", // green
	Literal:    "#cba6f7", // mauve
	Error:      "#eba0ac", // maroon
	Cursor:     "#fab387", // peach
	Critical:   "#f5c2e7", // pink
	ErrorLevel: "#f38ba8", // red
	Warning:    "#fab387", // peach
	Success:    "#a6e3a1", // green
}

// Catppuccin Latte accents for light terminals. Those marked "darkened" lost
// OKLCH lightness, hue and chroma kept, until they cleared WCAG 4.5 on the
// light backgrounds in theme_test.go — Latte's own picks sit near 3.
var latte = palette{
	Key:        "#1961f0", // blue, darkened from #1e66f5
	String:     "#187f00", // green, darkened from #40a02b
	Literal:    "#8839ef", // mauve
	Error:      "#cf2c40", // maroon, darkened from #e64553
	Cursor:     "#cd3400", // peach, darkened from #fe640b
	Critical:   "#b04095", // pink, darkened from #ea76cb
	ErrorLevel: "#d20f39", // red
	Warning:    "#cd3400", // peach, darkened from #fe640b
	Success:    "#187f00", // green, darkened from #40a02b
}

// neutral is the start palette, used until the terminal reports its
// background (bubbletea has no timeout or COLORFGBG fallback, so a terminal
// that ignores OSC 11 keeps it). Latte accents moved in OKLCH lightness, hue
// kept, to maximise the worst WCAG contrast over the dark and light
// backgrounds in theme_test.go together; each clears 3.0 on all of them.
var neutral = palette{
	Key:        "#3075fe", // blue
	String:     "#2d8f13", // green
	Literal:    "#9856fd", // mauve
	Error:      "#e2414f", // maroon
	Cursor:     "#d65306", // peach
	Critical:   "#c352a6", // pink
	ErrorLevel: "#ea334c", // red
	Warning:    "#d65306", // peach
	Success:    "#2d8f13", // green
}

// theme is the styles built from a [palette].
type theme struct {
	key, str, literal, err, cursor         lipgloss.Style
	critical, errorLevel, warning, success lipgloss.Style
}

// neutralTheme is the model's theme until the terminal reports its background.
var neutralTheme = paletteTheme(neutral)

func newTheme(dark bool) theme {
	if dark {
		return paletteTheme(mocha)
	}
	return paletteTheme(latte)
}

func paletteTheme(p palette) theme {
	fg := func(hex string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)) }
	return theme{
		key:        fg(p.Key),
		str:        fg(p.String),
		literal:    fg(p.Literal),
		err:        fg(p.Error),
		cursor:     fg(p.Cursor).Bold(true),
		critical:   fg(p.Critical),
		errorLevel: fg(p.ErrorLevel),
		warning:    fg(p.Warning),
		success:    fg(p.Success),
	}
}

// level styles a record's level by severity, mirroring stratalog's
// LogPalette.levelColor; ok is false for levels in the default foreground.
func (t theme) level(severity int) (lipgloss.Style, bool) {
	switch {
	case severity > 500:
		return t.critical, true
	case severity >= 500:
		return t.errorLevel, true
	case severity >= 400:
		return t.warning, true
	case severity == 310:
		return t.success, true
	}
	return lipgloss.Style{}, false
}

// badgeText is Catppuccin Mocha crust, the text on every layer badge; badges
// are soft pastels, so it reads on light and dark terminals alike.
const badgeText = "#11111b"

// badgeFallback is Mocha subtext1, for a record with no parseable color.
const badgeFallback = "#bac2de"

// layerBadges are the built-in layers' Catppuccin Mocha badge colors, keyed
// by lowercased name; stratalog's console badges use their nearest ANSI-256
// pastels. Red, maroon, peach, pink, flamingo and rosewater stay with
// severity.
var layerBadges = map[string]string{
	"app":       "#89b4fa", // blue
	"state":     "#b4befe", // lavender
	"route":     "#94e2d5", // teal
	"ui":        "#cba6f7", // mauve
	"network":   "#74c7ec", // sapphire
	"storage":   "#f9e2af", // yellow
	"auth":      "#a6e3a1", // green
	"analytics": "#89dceb", // sky
	"platform":  "#bac2de", // subtext1
}

var badgeBase = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(badgeText))

// stockAccents are the built-in layers' stratalog default colors, current
// then pre-Catppuccin (4982ef3), so apps on either keep the Mocha badge.
var stockAccents = map[string][]string{
	"app":       {"#0087ff", "#0087af"},
	"state":     {"#5f87d7", "#0087ff"},
	"route":     {"#008787"},
	"ui":        {"#875fff", "#d700ff"},
	"network":   {"#0087af", "#875fff"},
	"storage":   {"#878700"},
	"auth":      {"#5f8700", "#d75faf"},
	"analytics": {"#0087d7", "#d700d7"},
	"platform":  {"#8a8a8a"},
}

// badgeStyle is the layer badge for layer with record color hex: the
// built-in layer's Mocha color while hex is empty or a stock accent, else
// [pastel] of the record color — stratalog's LogPalette.badgeFor rule.
func badgeStyle(layer, hex string) lipgloss.Style {
	key := strings.ToLower(layer)
	if bg, ok := layerBadges[key]; ok && (hex == "" || slices.Contains(stockAccents[key], strings.ToLower(hex))) {
		return badgeBase.Background(lipgloss.Color(bg))
	}
	return badgeBase.Background(lipgloss.Color(pastel(hex)))
}

// pastel lifts #rrggbb to a soft xterm-256 cube color of the same hue
// family: each channel snaps to its nearest cube level, then rises to the
// upper half of the cube (>= 175), so [badgeText] clears WCAG 7 on any
// result. Matches stratalog's LogPalette.badgeFor for custom layers.
func pastel(hex string) string {
	if len(hex) != 7 || hex[0] != '#' {
		return badgeFallback
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return badgeFallback
	}
	return "#" + liftHex(v>>16&0xff) + liftHex(v>>8&0xff) + liftHex(v&0xff)
}

func liftHex(ch uint64) string {
	switch {
	case ch < 115:
		return "af"
	case ch < 195:
		return "d7"
	default:
		return "ff"
	}
}
