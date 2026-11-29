package ui

import (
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

// theme is the styles built from a [palette].
type theme struct {
	key, str, literal, err, cursor         lipgloss.Style
	critical, errorLevel, warning, success lipgloss.Style
}

func newTheme(dark bool) theme {
	p := latte
	if dark {
		p = mocha
	}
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

var (
	badgeBase        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(badgeText))
	layerBadgeStyles = func() map[string]lipgloss.Style {
		out := make(map[string]lipgloss.Style, len(layerBadges))
		for k, bg := range layerBadges {
			out[k] = badgeBase.Background(lipgloss.Color(bg))
		}
		return out
	}()
)

// badgeStyle is the layer badge for layer with record color hex: the
// built-in layer's Mocha color by name, else [pastel] of the record color.
func badgeStyle(layer, hex string) lipgloss.Style {
	if s, ok := layerBadgeStyles[strings.ToLower(layer)]; ok {
		return s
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
