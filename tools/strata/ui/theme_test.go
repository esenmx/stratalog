package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"pgregory.net/rapid"
)

// WCAG 2.x thresholds: AA body text, AAA for badge text. The start palette
// must read on either background, where 4.5 is out of reach (the best single
// colour over black and white is 4.58); it gets the AA large-text floor.
const (
	minTextContrast    = 4.5
	minNeutralContrast = 3.0
	minBadgeContrast   = 7.0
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
		min float64
	}{
		"mocha on dark":    {mocha, darkBackgrounds, minTextContrast},
		"latte on light":   {latte, lightBackgrounds, minTextContrast},
		"neutral on dark":  {neutral, darkBackgrounds, minNeutralContrast},
		"neutral on light": {neutral, lightBackgrounds, minNeutralContrast},
	} {
		t.Run(name, func(t *testing.T) {
			v := reflect.ValueOf(tc.p)
			for i := range v.NumField() {
				role, fg := v.Type().Field(i).Name, v.Field(i).String()
				for bgName, bg := range tc.bgs {
					if r := contrastRatio(fg, bg); r < tc.min {
						t.Errorf("%s %s on %s %s: %.2f, want >= %.1f", role, fg, bgName, bg, r, tc.min)
					}
				}
			}
		})
	}
}

func TestBuiltInBadgesMeetWCAGAAA(t *testing.T) {
	for layer, l := range builtInLayers {
		if r := contrastRatio(badgeText, l.badge); r < minBadgeContrast {
			t.Errorf("%s badge %s: %.2f, want >= %.1f", layer, l.badge, r, minBadgeContrast)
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

// testdata/badge_lift.json is shared with stratalog's
// palette_contrast_test.dart: both lift the same colors to the same pastels.
func TestPastelMatchesStratalogBadgeFor(t *testing.T) {
	b, err := os.ReadFile("../testdata/badge_lift.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	cases["bogus"] = badgeFallback
	cases[""] = badgeFallback
	for in, want := range cases {
		if got := pastel(in); got != want {
			t.Errorf("pastel(%q) = %s, want %s", in, got, want)
		}
	}
}

// Mirrors stratalog's LogPalette.badgeFor: a built-in layer keeps its Mocha
// badge only while painted a stock accent (palette_contrast_test.dart).
func TestBadgeStyleHonoursRecolouredBuiltInLayer(t *testing.T) {
	for name, tc := range map[string]struct{ layer, hex, want string }{
		"recoloured built-in lifts":   {"Network", "#008700", "#afd7af"},
		"current default keeps Mocha": {"Network", "#0087af", builtInLayers["network"].badge},
		"pre-ad49d95 default":         {"Network", "#875fff", builtInLayers["network"].badge},
		"hex and name case-blind":     {"network", "#875FFF", builtInLayers["network"].badge},
		"no colour keeps Mocha":       {"Network", "", builtInLayers["network"].badge},
		"old App default":             {"App", "#0087af", builtInLayers["app"].badge},
		"another layer's default":     {"App", "#875fff", "#d7afff"},
		"custom layer lifts":          {"Payments", "#008700", "#afd7af"},
	} {
		t.Run(name, func(t *testing.T) {
			got := badgeStyle(tc.layer, tc.hex).GetBackground()
			if !reflect.DeepEqual(got, lipgloss.Color(tc.want)) {
				t.Errorf("badgeStyle(%q, %q) background = %v, want %s", tc.layer, tc.hex, got, tc.want)
			}
		})
	}
	for layer, l := range builtInLayers {
		if len(l.accents) == 0 {
			t.Errorf("built-in layer %q has no stock accents", layer)
		}
	}
}

// testdata/wire_v1.json is what stratalog sends, asserted by its
// vm_stream_writer_test.dart.
func TestThemeMatchesWireFixture(t *testing.T) {
	b, err := os.ReadFile("../testdata/wire_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Layers map[string]string
		Levels map[string]int
	}
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}

	if len(sent.Layers) != len(builtInLayers) {
		t.Errorf("stratalog sends %d built-in layers, theme has %d", len(sent.Layers), len(builtInLayers))
	}
	for layer, hex := range sent.Layers {
		if want := builtInLayers[strings.ToLower(layer)].badge; badgeStyle(layer, hex).GetBackground() != lipgloss.Color(want) {
			t.Errorf("%s default %s does not keep its badge %q", layer, hex, want)
		}
	}
	if style, _ := newTheme(true).level(sent.Levels["success"]); style.GetForeground() != lipgloss.Color(mocha.Success) {
		t.Errorf("chirp's success severity %d is not styled as success", sent.Levels["success"])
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
	for _, hex := range []string{mocha.Key, latte.Key, mocha.Warning, latte.Warning} {
		if hex == neutral.Key || hex == neutral.Warning {
			t.Fatalf("neutral shares %s with a background palette; assertions below would be vacuous", hex)
		}
	}
	for name, tc := range map[string]struct {
		reply      tea.Msg
		want, gone palette
	}{
		"before any reply": {nil, neutral, mocha},
		"dark":             {tea.BackgroundColorMsg{Color: ansi.XParseColor("#1e1e2e")}, mocha, neutral},
		"light":            {tea.BackgroundColorMsg{Color: ansi.XParseColor("#eff1f5")}, latte, neutral},
	} {
		t.Run(name, func(t *testing.T) {
			rec := network()
			rec.Severity, rec.Level = 400, "warning"
			m := newModel(t, rec)
			send(m, key("enter"))
			_ = m.View() // first paint under the start theme, as the app does before the reply arrives
			if tc.reply != nil {
				send(m, tc.reply)
			}
			view := m.View().Content
			if !strings.Contains(view, sgrFG(tc.want.Key)) {
				t.Errorf("view lacks key %s", tc.want.Key)
			}
			// Adjacent to the token: Warning shares its hex with the always-visible Cursor.
			if !strings.Contains(view, sgrFG(tc.want.Warning)+"[warning]") {
				t.Errorf("[warning] not in warning %s:\n%q", tc.want.Warning, view)
			}
			if strings.Contains(view, sgrFG(tc.gone.Key)) {
				t.Errorf("view still renders key %s", tc.gone.Key)
			}
		})
	}
}

func TestLevelStyleFollowsSeverityThresholds(t *testing.T) {
	for name, tc := range map[string]struct {
		dark bool
		p    palette
	}{"mocha": {true, mocha}, "latte": {false, latte}} {
		th := newTheme(tc.dark)
		for _, c := range []struct {
			severity int
			want     string // "" means default foreground
		}{
			{200, ""}, {300, ""}, {309, ""}, {310, tc.p.Success}, {311, ""}, {399, ""},
			{400, tc.p.Warning}, {499, tc.p.Warning},
			{500, tc.p.ErrorLevel},
			{501, tc.p.Critical}, {600, tc.p.Critical}, {1000, tc.p.Critical},
		} {
			style, ok := th.level(c.severity)
			if ok != (c.want != "") {
				t.Errorf("%s level(%d) ok = %v, want %v", name, c.severity, ok, c.want != "")
				continue
			}
			if !ok {
				continue
			}
			if got, want := style.GetForeground(), lipgloss.Color(c.want); got != want {
				t.Errorf("%s level(%d) fg = %v, want %s", name, c.severity, got, c.want)
			}
		}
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
