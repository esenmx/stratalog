package ui

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pgregory.net/rapid"
)

// WCAG 2.x thresholds: AA body text, AAA for badge text.
const (
	minTextContrast  = 4.5
	minBadgeContrast = 7.0
)

var (
	darkBackgrounds = map[string]string{
		"catppuccin mocha base": "#1e1e2e",
		"soft gray dark":        "#1e1e1e",
		"solarized dark":        "#002b36",
		"black":                 "#000000",
	}
	lightBackgrounds = map[string]string{
		"catppuccin latte base": "#eff1f5",
		"solarized light":       "#fdf6e3",
		"soft gray light":       "#f2f0eb",
		"white":                 "#ffffff",
	}
)

func TestPaletteTextMeetsWCAGAAOnItsBackgrounds(t *testing.T) {
	for name, tc := range map[string]struct {
		p   palette
		bgs map[string]string
	}{
		"mocha on dark":  {mocha, darkBackgrounds},
		"latte on light": {latte, lightBackgrounds},
	} {
		t.Run(name, func(t *testing.T) {
			v := reflect.ValueOf(tc.p)
			for i := range v.NumField() {
				role, fg := v.Type().Field(i).Name, v.Field(i).String()
				for bgName, bg := range tc.bgs {
					if r := contrastRatio(fg, bg); r < minTextContrast {
						t.Errorf("%s %s on %s %s: %.2f, want >= %.1f", role, fg, bgName, bg, r, minTextContrast)
					}
				}
			}
		})
	}
}

func TestBuiltInBadgesMeetWCAGAAA(t *testing.T) {
	for layer, bg := range layerBadges {
		if r := contrastRatio(badgeText, bg); r < minBadgeContrast {
			t.Errorf("%s badge %s: %.2f, want >= %.1f", layer, bg, r, minBadgeContrast)
		}
	}
	if r := contrastRatio(badgeText, badgeFallback); r < minBadgeContrast {
		t.Errorf("fallback badge %s: %.2f", badgeFallback, r)
	}
}

func TestPastelBadgeMeetsWCAGAAAForAnyColor(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		hex := fmt.Sprintf("#%06x", rapid.IntRange(0, 0xffffff).Draw(t, "rgb"))
		bg := pastel(hex)
		if r := contrastRatio(badgeText, bg); r < minBadgeContrast {
			t.Fatalf("pastel(%s) = %s: %.2f, want >= %.1f", hex, bg, r, minBadgeContrast)
		}
	})
}

// Shared with stratalog's palette_contrast_test.dart: both lift the same
// colors to the same pastels.
func TestPastelMatchesStratalogBadgeFor(t *testing.T) {
	for in, want := range map[string]string{
		"#0087ff": "#afd7ff",
		"#000000": "#afafaf",
		"#808080": "#d7d7d7",
		"#d700ff": "#ffafff",
		"#008700": "#afd7af",
		"#878700": "#d7d7af",
		"#ffffff": "#ffffff",
		"bogus":   badgeFallback,
		"":        badgeFallback,
	} {
		if got := pastel(in); got != want {
			t.Errorf("pastel(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestBadgeAlwaysSetsTextAndBackground(t *testing.T) {
	rec := appBoot()
	rec.Color, rec.OnColor = "#0087af", ""
	custom := appBoot()
	custom.Layer, custom.Color, custom.OnColor, custom.Seq = "Payments", "#008700", "", 2
	m := newModel(t, rec, custom)

	view := m.View().Content
	for _, want := range []string{
		"\x1b[1;38;2;17;17;27;48;2;137;180;250m App ",      // Mocha blue by name
		"\x1b[1;38;2;17;17;27;48;2;175;215;175m Payments ", // pastel of #008700
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks badge %q:\n%q", want, view)
		}
	}
}

func TestBackgroundReplySwitchesTheme(t *testing.T) {
	rec := network()
	rec.Severity, rec.Level = 400, "warning"
	m := newModel(t, rec)
	send(m, key("enter"))
	if !strings.Contains(m.View().Content, sgrFG(mocha.Key)) {
		t.Fatalf("dark default lacks Mocha key color")
	}

	send(m, tea.BackgroundColorMsg{Color: ansi.XParseColor("#eff1f5")})
	view := m.View().Content
	for role, hex := range map[string]string{"key": latte.Key, "warning": latte.Warning} {
		if !strings.Contains(view, sgrFG(hex)) {
			t.Errorf("light background: view lacks Latte %s %s", role, hex)
		}
	}
	if strings.Contains(view, sgrFG(mocha.Key)) {
		t.Errorf("light background still renders Mocha key")
	}
}

func TestInitRequestsBackgroundColor(t *testing.T) {
	m := NewWithOptions(Options{})
	if got, want := fmt.Sprintf("%T", m.Init()()), fmt.Sprintf("%T", tea.RequestBackgroundColor()); got != want {
		t.Errorf("Init cmd yields %s, want %s", got, want)
	}
}

func sgrFG(hex string) string {
	r, _ := strconv.ParseUint(hex[1:3], 16, 8)
	g, _ := strconv.ParseUint(hex[3:5], 16, 8)
	b, _ := strconv.ParseUint(hex[5:7], 16, 8)
	return fmt.Sprintf("38;2;%d;%d;%dm", r, g, b)
}

func contrastRatio(hexA, hexB string) float64 {
	la, lb := relLum(hexA), relLum(hexB)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relLum(hex string) float64 {
	hex = strings.TrimPrefix(hex, "#")
	r, _ := strconv.ParseUint(hex[0:2], 16, 8)
	g, _ := strconv.ParseUint(hex[2:4], 16, 8)
	b, _ := strconv.ParseUint(hex[4:6], 16, 8)
	ch := func(v uint64) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
}
