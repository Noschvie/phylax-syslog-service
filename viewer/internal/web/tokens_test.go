package web

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// tasmoFleetColours maps each colour token of the viewer to the TasmoFleet
// token it takes its value from, with TasmoFleet's light and dark values
// copied verbatim from docs/spec/design-system.md, table "Tokens", of the
// reference version in docs/design/tasmofleet-reference.md (0.66.0).
// "same" means TasmoFleet's dark theme does not redefine the token.
//
// Raising the reference version: update this table, the type tokens in
// typography_test.go and the version in tasmofleet-reference.md together.
var tasmoFleetColours = []struct {
	viewer, tasmoFleet, light, dark string
}{
	{"--canvas", "--color-bg", "#f4f5f7", "#0d1013"},
	{"--surface", "--color-surface", "#fff", "#14181c"},
	{"--surface-soft", "--color-surface-2", "#f0f2f4", "#1a1f24"},
	{"--surface-3", "--color-surface-3", "#e5e8ec", "#242a31"},
	{"--line", "--color-border", "#dfe3e7", "#262c33"},
	{"--line-strong", "--color-border-strong", "#c2c9d0", "#3a424b"},
	{"--control-border", "--color-control-border", "#808a94", "#68737f"},
	{"--ink", "--color-text", "#13171c", "#e4e7ea"},
	{"--muted", "--color-text-2", "#47525d", "#a9b2bb"},
	{"--subtle", "--color-text-3", "#47525d", "#a1abb5"},
	{"--accent", "--color-accent", "oklch(0.44 0.13 250)", "oklch(0.715 0.12 250)"},
	{"--accent-fg", "--color-accent-fg", "oklch(0.425 0.13 250)", "oklch(0.8 0.1 250)"},
	{"--accent-soft", "--color-accent-bg", "oklch(0.95 0.025 250)", "oklch(0.27 0.05 250)"},
	{"--on-accent", "--color-on-accent", "#fff", "#0b1015"},
	{"--good", "--color-ok-fg", "oklch(0.42 0.1 155)", "oklch(0.8 0.13 155)"},
	{"--good-soft", "--color-ok-bg", "oklch(0.95 0.035 155)", "oklch(0.27 0.05 155)"},
	{"--good-mark", "--color-ok", "oklch(0.63 0.14 155)", "oklch(0.72 0.15 155)"},
	{"--warn", "--color-warn-fg", "oklch(0.44 0.1 65)", "oklch(0.85 0.12 85)"},
	{"--warn-soft", "--color-warn-bg", "oklch(0.96 0.045 85)", "oklch(0.29 0.05 75)"},
	{"--warn-mark", "--color-warn", "oklch(0.76 0.14 75)", "oklch(0.8 0.14 80)"},
	{"--bad", "--color-danger-fg", "oklch(0.45 0.17 27)", "oklch(0.8 0.13 25)"},
	{"--bad-soft", "--color-danger-bg", "oklch(0.96 0.025 27)", "oklch(0.29 0.07 25)"},
	{"--bad-mark", "--color-danger", "oklch(0.58 0.19 27)", "oklch(0.68 0.18 25)"},
	{"--bad-solid", "--color-danger-solid", "oklch(0.485 0.19 27)", "oklch(0.485 0.17 25)"},
	{"--on-bad", "--color-on-danger", "#fff", "same"},
}

// viewerOnlyColours have no TasmoFleet counterpart. Each one is a row of
// "Intentional deviations" in docs/design/tasmofleet-reference.md.
var viewerOnlyColours = map[string]string{
	"--chart-other": "colour of the \"other\" part of the daily bars",
	"--accent-line": "edge of the notice badge (severity 5)",
	"--bad-line":    "edge of the error badges (severity 0-3) and error notices",
}

func TestColourTokensMatchTasmoFleet(t *testing.T) {
	light, dark := themeTokens(t)
	mapped := map[string]bool{}
	for _, c := range tasmoFleetColours {
		mapped[c.viewer] = true
		for _, theme := range []struct {
			name, want string
			tokens     map[string]string
		}{{"light", c.light, light}, {"dark", c.dark, dark}} {
			want := theme.want
			if want == "same" {
				want = c.light
			}
			wantHex, err := cssColourToHex(want)
			if err != nil {
				t.Fatalf("%s %s: %v", c.tasmoFleet, theme.name, err)
			}
			got, ok := theme.tokens[c.viewer]
			if !ok {
				t.Errorf("%s theme: %s is missing (TasmoFleet %s %s)", theme.name, c.viewer, c.tasmoFleet, want)
				continue
			}
			// Hex values are copied, so they must match exactly; converted
			// oklch values may differ by the rounding of one step.
			if match := got == wantHex || (strings.HasPrefix(want, "oklch(") && closeHex(got, wantHex)); !match {
				t.Errorf("%s theme: %s is %s, TasmoFleet %s is %s (%s)", theme.name, c.viewer, got, c.tasmoFleet, want, wantHex)
			}
		}
	}
	var unknown []string
	for _, tokens := range []map[string]string{light, dark} {
		for name := range tokens {
			if !mapped[name] && viewerOnlyColours[name] == "" {
				unknown = append(unknown, name)
			}
		}
	}
	sort.Strings(unknown)
	for i, name := range unknown {
		if i > 0 && unknown[i-1] == name {
			continue
		}
		t.Errorf("%s has no TasmoFleet counterpart: map it in tasmoFleetColours, or add it to viewerOnlyColours and to the deviations in docs/design/tasmofleet-reference.md", name)
	}
	for name := range viewerOnlyColours {
		if mapped[name] {
			t.Errorf("%s is both mapped and viewer-only", name)
		}
		if _, ok := light[name]; !ok {
			t.Errorf("viewer-only %s is not defined any more: remove it here and from the deviations", name)
		}
	}
}

// closeHex reports whether two sRGB colours differ by at most one step per
// channel, the rounding of the oklch conversion.
func closeHex(a, b string) bool {
	for i := 1; i < 7; i += 2 {
		x, _ := strconv.ParseUint(a[i:i+2], 16, 8)
		y, _ := strconv.ParseUint(b[i:i+2], 16, 8)
		if d := int(x) - int(y); d > 1 || d < -1 {
			return false
		}
	}
	return true
}

// cssColourToHex converts "#rgb", "#rrggbb" and "oklch(L C H)" to
// "#rrggbb". Out-of-gamut oklch values are clipped per channel, as browsers
// do today.
func cssColourToHex(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case len(v) == 4 && v[0] == '#':
		return "#" + string([]byte{v[1], v[1], v[2], v[2], v[3], v[3]}), nil
	case len(v) == 7 && v[0] == '#':
		return v, nil
	case strings.HasPrefix(v, "oklch(") && strings.HasSuffix(v, ")"):
		f := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(v, "oklch("), ")"))
		if len(f) != 3 {
			return "", fmt.Errorf("cannot parse %q", v)
		}
		var n [3]float64
		for i, s := range f {
			x, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return "", fmt.Errorf("cannot parse %q: %v", v, err)
			}
			n[i] = x
		}
		return oklchToHex(n[0], n[1], n[2]), nil
	}
	return "", fmt.Errorf("unsupported colour %q", v)
}

// oklchToHex follows CSS Color 4: OKLCh to OKLab to linear sRGB to sRGB.
func oklchToHex(l, c, h float64) string {
	a := c * math.Cos(h*math.Pi/180)
	b := c * math.Sin(h*math.Pi/180)
	l1 := l + 0.3963377774*a + 0.2158037573*b
	m1 := l - 0.1055613458*a - 0.0638541728*b
	s1 := l - 0.0894841775*a - 1.2914855480*b
	l3, m3, s3 := l1*l1*l1, m1*m1*m1, s1*s1*s1
	lin := [3]float64{
		4.0767416621*l3 - 3.3077115913*m3 + 0.2309699292*s3,
		-1.2684380046*l3 + 2.6097574011*m3 - 0.3413193965*s3,
		-0.0041960863*l3 - 0.7034186147*m3 + 1.7076147010*s3,
	}
	out := "#"
	for _, x := range lin {
		x = math.Max(0, math.Min(1, x))
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		out += fmt.Sprintf("%02x", int(math.Round(x*255)))
	}
	return out
}

func TestOklchToHex(t *testing.T) {
	for in, want := range map[string]string{
		"oklch(1 0 0)":          "#ffffff",
		"oklch(0 0 0)":          "#000000",
		"oklch(0.44 0.13 250)":  "#005496",
		"oklch(0.715 0.12 250)": "#65a8eb",
		"#fff":                  "#ffffff",
	} {
		got, err := cssColourToHex(in)
		if err != nil || got != want {
			t.Errorf("%s = %s (%v), want %s", in, got, err, want)
		}
	}
}
