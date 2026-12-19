// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Contrast of the token pairs of A-3 (docs/requirements/responsive-web-gui-v0.6.md,
// #148), as TasmoFleet's TestAAContrastOfStatePairs: the light and dark values
// are read from app.css, so a token change fails here before a browser runs.
// wcag-contrast.spec.js measures the pages as painted.

// themeTokens returns the colour tokens of the light theme (every :root
// block) and of the dark theme (the light ones, overridden by every
// [data-theme="dark"] block).
func themeTokens(t *testing.T) (light, dark map[string]string) {
	t.Helper()
	b, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	decl := regexp.MustCompile(`(?m)^\s*(--[a-z0-9-]+):\s*(#[0-9a-fA-F]{6})\s*;`)
	block := func(header string) map[string]string {
		out := map[string]string{}
		for rest := css; ; {
			i := strings.Index(rest, "\n"+header+" {")
			if i < 0 {
				return out
			}
			rest = rest[i+len(header)+3:]
			end := strings.Index(rest, "\n}")
			for _, m := range decl.FindAllStringSubmatch(rest[:end], -1) {
				out[m[1]] = m[2]
			}
		}
	}
	light = block(":root")
	dark = map[string]string{}
	for k, v := range light {
		dark[k] = v
	}
	for k, v := range block(`[data-theme="dark"]`) {
		dark[k] = v
	}
	if len(light) < 20 || len(block(`[data-theme="dark"]`)) < 20 {
		t.Fatalf("too few colour tokens read: light %d", len(light))
	}
	return light, dark
}

func luminance(hex string) float64 {
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		s := float64(v) / 255
		if s <= 0.03928 {
			c[i] = s / 12.92
		} else {
			c[i] = math.Pow((s+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrastRatio(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// contrastPairs are the pairs of A-3: what is drawn, on what, and the ratio
// it needs. Text 4.5:1 (WCAG 1.4.3), boundaries, state fills and the focus
// ring 3:1 (WCAG 1.4.11). Card edges, badge outlines and status dots next
// to a word are not listed (D-16).
var contrastPairs = []struct {
	what     string
	fg       string
	grounds  []string
	required float64
}{
	{"text", "--ink", []string{"--canvas", "--surface", "--surface-soft", "--surface-3"}, 4.5},
	{"secondary text", "--muted", []string{"--canvas", "--surface", "--surface-soft", "--surface-3"}, 4.5},
	{"subtle text, debug badge, crumb separator", "--subtle", []string{"--canvas", "--surface", "--surface-soft"}, 4.5},
	{"links, accent text, notice badge", "--accent-fg", []string{"--canvas", "--surface", "--accent-soft"}, 4.5},
	{"primary button label", "--on-accent", []string{"--accent"}, 4.5},
	{"delete button label", "--on-bad", []string{"--bad-solid"}, 4.5},
	{"error badges (levels 0-3), errors", "--bad", []string{"--bad-soft", "--surface"}, 4.5},
	{"warning badge, Resume, held count", "--warn", []string{"--warn-soft", "--surface"}, 4.5},
	{"ok text", "--good", []string{"--surface"}, 4.5},
	{"control boundary", "--control-border", []string{"--surface", "--canvas", "--surface-soft"}, 3},
	{"focus ring", "--accent", []string{"--canvas", "--surface", "--surface-soft"}, 3},
	{"emphasised Resume button edge", "--warn", []string{"--surface"}, 3},
}

func TestContrastOfTokenPairs(t *testing.T) {
	light, dark := themeTokens(t)
	for _, theme := range []struct {
		name   string
		tokens map[string]string
	}{{"light", light}, {"dark", dark}} {
		for _, p := range contrastPairs {
			fg, ok := theme.tokens[p.fg]
			if !ok {
				t.Fatalf("%s: no token %s", theme.name, p.fg)
			}
			for _, g := range p.grounds {
				bg, ok := theme.tokens[g]
				if !ok {
					t.Fatalf("%s: no token %s", theme.name, g)
				}
				if got := contrastRatio(fg, bg); got < p.required {
					t.Errorf("%s theme, %s: %s on %s is %.2f:1, needs %.1f:1", theme.name, p.what, p.fg, g, got, p.required)
				}
			}
		}
	}
}

func TestCountsOnlyBarContrast(t *testing.T) {
	light, dark := themeTokens(t)
	for name, tokens := range map[string]map[string]string{"light": light, "dark": dark} {
		for _, color := range []string{"--chart-other", "--warn", "--bad"} {
			fg, bg := tokens[color], tokens["--surface"]
			blended := "#"
			for i := 1; i < 7; i += 2 {
				f, _ := strconv.ParseUint(fg[i:i+2], 16, 8)
				b, _ := strconv.ParseUint(bg[i:i+2], 16, 8)
				blended += fmt.Sprintf("%02x", int(math.Round(.8*float64(f)+.2*float64(b))))
			}
			if got := contrastRatio(blended, bg); got < 3 {
				t.Errorf("%s %s counts-only bar contrast %.2f:1, needs 3:1", name, color, got)
			}
		}
	}
}

// TestContrastTable prints the measured pairs for the test report (go test
// -run TestContrastTable -v); it checks nothing beyond TestContrastOfTokenPairs.
func TestContrastTable(t *testing.T) {
	light, dark := themeTokens(t)
	for _, p := range contrastPairs {
		var l, d []string
		for _, g := range p.grounds {
			l = append(l, fmt.Sprintf("%.2f", contrastRatio(light[p.fg], light[g])))
			d = append(d, fmt.Sprintf("%.2f", contrastRatio(dark[p.fg], dark[g])))
		}
		t.Logf("| %s | `%s` on %s | L %s; D %s | %.1f:1 |", p.what, p.fg, "`"+strings.Join(p.grounds, "`, `")+"`", strings.Join(l, ", "), strings.Join(d, ", "), p.required)
	}
}
