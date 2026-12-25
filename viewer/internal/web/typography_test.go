// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Taken from the PMSS API Tester (github.com/Noschvie/pmss-api-tester,
// internal/web/typography_test.go, commit 9672ded). Keep the token table in sync.

package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The viewer is a module of the TasmoFleet product family (viewer design 3.4), so its type follows
// the TasmoFleet design system (docs/spec/design-system.md, sections "Tokens" and "Type"). The
// rules are written down in docs/design/gui-typography.md of the PMSS API Tester; this test holds
// app.css to them:
//
//  1. The type tokens in :root have the TasmoFleet values. A token that is not in
//     typeTokens is a new size and needs a row there and in gui-typography.md first.
//  2. Every font size outside :root is a var(--fs-*) token, never a literal.
//  3. Font weights are 400, 500 and 600 only.
//  4. Font families use the sans or mono token with its matching generic fallback.
//  5. The dark theme does not redefine type tokens.

// typeTokens are the type tokens and their values. Source: TasmoFleet design-system.md.
var typeTokens = map[string]string{
	"--font-sans": `"Geist", ui-sans-serif, system-ui, sans-serif`,
	"--font-mono": `"Geist Mono", ui-monospace, Menlo, monospace`,
	"--fs-base":   "14px",
	"--fs-h1":     "22px",
	"--fs-h2-lg":  "15px",
	"--fs-h2":     "14px",
	"--fs-h2-sm":  "13px",
	"--fs-body":   "13.5px",
	"--fs-ui":     "13px",
	"--fs-meta":   "12.5px",
	"--fs-small":  "12px",
	"--fs-badge":  "11.5px",
	"--lh-tight":  "1.3",
	"--lh-body":   "1.5",
	// Planned TasmoFleet tokens (design-system.md "Type", #1100), same values.
	"--fs-title-sm": "16px",
	"--fs-word":     "18px",
	// Tester only: glyph sizes (nav icons, the shield), not text.
	"--fs-icon":    "16px",
	"--fs-icon-lg": "20px",
}

var (
	commentRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	fontFaceRe  = regexp.MustCompile(`(?s)@font-face\s*\{.*?\}`)
	declRe      = regexp.MustCompile(`([\w-]+)\s*:\s*([^;{}]+);`)
	tokenRefRe  = regexp.MustCompile(`var\((--(?:fs|lh|font)-[\w-]+)\)`)
	fontSizeRe  = regexp.MustCompile(`^(var\(--fs-[\w-]+\)|inherit)$`)
	fontShortRe = regexp.MustCompile(`^(inherit|(400|500|600) var\(--fs-[\w-]+\)( / ([\d.]+|var\(--lh-[\w-]+\)))? (var\(--font-sans\), sans-serif|var\(--font-mono\), monospace))$`)
	fontFamRe   = regexp.MustCompile(`^(var\(--font-sans\), sans-serif|var\(--font-mono\), monospace|inherit)$`)
	weightRe    = regexp.MustCompile(`^(400|500|600|inherit)$`)
	typeTokenRe = regexp.MustCompile(`^--(fs|lh|font)-`)
)

// ruleBody returns the declarations of the first rule whose selector is sel, and the stylesheet
// with that rule removed.
func ruleBody(t *testing.T, css, sel string) (body, rest string) {
	t.Helper()
	i := strings.Index(css, sel+" {")
	if i < 0 {
		t.Fatalf("no rule %q in app.css", sel)
	}
	j := strings.Index(css[i:], "}")
	if j < 0 {
		t.Fatalf("rule %q is not closed", sel)
	}
	return css[i : i+j], css[:i] + css[i+j+1:]
}

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func loadCSS(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	return commentRe.ReplaceAllString(string(b), "")
}

func TestTypographyTokensMatchTasmoFleet(t *testing.T) {
	css := loadCSS(t)
	root, _ := ruleBody(t, css, ":root")
	got := map[string]string{}
	for _, d := range declRe.FindAllStringSubmatch(root, -1) {
		if typeTokenRe.MatchString(d[1]) {
			got[d[1]] = normSpace(d[2])
		}
	}
	for name, want := range typeTokens {
		if got[name] != want {
			t.Errorf("%s = %q, want %q (TasmoFleet design-system.md)", name, got[name], want)
		}
	}
	for name := range got {
		if _, ok := typeTokens[name]; !ok {
			t.Errorf("%s is not a known type token: add it to typeTokens and docs/design/gui-typography.md first", name)
		}
	}

	dark, _ := ruleBody(t, css, `[data-theme="dark"]`)
	for _, d := range declRe.FindAllStringSubmatch(dark, -1) {
		if typeTokenRe.MatchString(d[1]) {
			t.Errorf("dark theme redefines %s: type is the same in both themes", d[1])
		}
	}
}

// phoneTypeTokens are the type tokens below 45rem. Source: TasmoFleet
// design-system.md "Type" (#1271); tokens not listed keep their size.
var phoneTypeTokens = map[string]string{
	"--fs-base":     "17px",
	"--fs-body":     "17px",
	"--fs-ui":       "17px",
	"--fs-h2":       "17px",
	"--fs-h2-lg":    "20px",
	"--fs-h2-sm":    "15px",
	"--fs-title-sm": "20px",
	"--fs-word":     "20px",
	"--fs-meta":     "15px",
	"--fs-small":    "13px",
	"--fs-badge":    "12px",
}

func TestPhoneTypeScaleMatchesTasmoFleet(t *testing.T) {
	css := loadCSS(t)
	const head = "@media (max-width: 44.99rem) {"
	got := map[string]string{}
	for rest := css; ; {
		i := strings.Index(rest, head)
		if i < 0 {
			break
		}
		rest = rest[i+len(head):]
		block := strings.TrimSpace(rest)
		if !strings.HasPrefix(block, ":root {") {
			continue
		}
		body := block[:strings.Index(block, "}")]
		for _, d := range declRe.FindAllStringSubmatch(body, -1) {
			if typeTokenRe.MatchString(d[1]) {
				got[d[1]] = normSpace(d[2])
			}
		}
	}
	for name, want := range phoneTypeTokens {
		if got[name] != want {
			t.Errorf("phone %s = %q, want %q (TasmoFleet design-system.md)", name, got[name], want)
		}
	}
	for name := range got {
		if _, ok := phoneTypeTokens[name]; !ok {
			t.Errorf("phone :root sets %s, which TasmoFleet keeps at its desktop size", name)
		}
	}
}

func TestTypographyUsesOnlyTokens(t *testing.T) {
	css := fontFaceRe.ReplaceAllString(loadCSS(t), "")
	_, css = ruleBody(t, css, ":root")

	for _, d := range declRe.FindAllStringSubmatch(css, -1) {
		prop, val := d[1], normSpace(d[2])
		var re *regexp.Regexp
		switch prop {
		case "font-size":
			re = fontSizeRe
		case "font":
			re = fontShortRe
		case "font-family":
			re = fontFamRe
		case "font-weight":
			re = weightRe
		default:
			continue
		}
		if !re.MatchString(val) {
			t.Errorf("%s: %s: use the type tokens (docs/design/gui-typography.md)", prop, val)
		}
		for _, ref := range tokenRefRe.FindAllStringSubmatch(val, -1) {
			if _, ok := typeTokens[ref[1]]; !ok {
				t.Errorf("%s: %s refers to unknown token %s", prop, val, ref[1])
			}
		}
	}
}

func TestDatesAndCountsUsePageFontAndTabularNumerals(t *testing.T) {
	css := loadCSS(t)
	selectors := []string{
		".chart-axis",
		".chart-max",
		".day-table tbody th",
		".day-table .num",
		".host-count",
		".host-list a.count-summary",
		".col-time",
		".field-list .date-value",
		".host-table .num",
		".host-table .col-first-seen",
		".tag-phone-meta",
		".live-count",
		".live-pending",
		".status-db .status-detail",
		".tag-toggle",
		`.delete-host-facts [data-field="messageCount"], .delete-host-facts [data-field="firstSeen"], .delete-host-facts [data-field="lastSeen"]`,
	}
	for _, selector := range selectors {
		body, _ := ruleBody(t, css, selector)
		if !strings.Contains(normSpace(body), "var(--font-sans), sans-serif") {
			t.Errorf("%s does not use the page font", selector)
		}
		if !strings.Contains(body, "font-variant-numeric: tabular-nums") {
			t.Errorf("%s does not use tabular numerals", selector)
		}
		// TasmoFleet design-system.md: a date and a count are the page font
		// at weight 500. The status bar detail stays 400 like the rest of the
		// bar; the pending counter of the live view is 600 (warning tone).
		want := "500"
		switch selector {
		case ".status-db .status-detail":
			continue
		case ".live-pending":
			want = "600"
		}
		if got := ruleWeight(body); got != want {
			t.Errorf("%s has weight %q, want %s", selector, got, want)
		}
	}
}

// ruleWeight returns the font weight a rule body sets, from font-weight or
// the font shorthand, or "" if it sets none.
func ruleWeight(body string) string {
	if m := regexp.MustCompile(`font-weight\s*:\s*(\d+)`).FindStringSubmatch(body); m != nil {
		return m[1]
	}
	if m := regexp.MustCompile(`(?:^|[;\s])font\s*:\s*(\d{3})\s`).FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

func TestTechnicalContentKeepsMonospace(t *testing.T) {
	css := loadCSS(t)
	for _, selector := range []string{".col-message", ".tag-label", ".col-sender", ".structured-data"} {
		body, _ := ruleBody(t, css, selector)
		if !strings.Contains(normSpace(body), "var(--font-mono), monospace") {
			t.Errorf("%s does not use Geist Mono", selector)
		}
	}
}

func TestTemplatesHaveNoInlineStyles(t *testing.T) {
	files, err := filepath.Glob("*.templ")
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates found: %v", err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`\sstyle\s*=`).Match(b) {
			t.Errorf("%s has a style attribute: type and colour come from app.css tokens only (and the CSP forbids inline styles)", file)
		}
	}
}

// layoutTokens are the button spacing and focus tokens. Source: TasmoFleet
// design-system.md, "Tokens" (row Focus) and "Spacing, shape and layout" (#232).
var layoutTokens = map[string]string{
	"--gap-btn":             "12px",
	"--focus-ring":          "2px solid var(--accent)",
	"--focus-offset":        "2px",
	"--focus-inside-width":  "3px",
	"--focus-inside-offset": "calc(-1 * var(--focus-inside-width))",
}

func TestSpacingAndFocusTokensMatchTasmoFleet(t *testing.T) {
	css := loadCSS(t)
	root, rest := ruleBody(t, css, ":root")
	got := map[string]string{}
	for _, d := range declRe.FindAllStringSubmatch(root, -1) {
		got[d[1]] = normSpace(d[2])
	}
	for name, want := range layoutTokens {
		if got[name] != want {
			t.Errorf("%s = %q, want %q (TasmoFleet design-system.md)", name, got[name], want)
		}
	}
	// Focus rings use the tokens, and a ring inside a control is always 3 px wide.
	for rule := range strings.SplitSeq(rest, "}") {
		values := map[string]string{}
		for _, d := range declRe.FindAllStringSubmatch(rule, -1) {
			values[d[1]] = normSpace(d[2])
		}
		if v, ok := values["outline"]; ok && v != "none" && v != "var(--focus-ring)" {
			t.Errorf("outline %q is not var(--focus-ring) in %s", v, normSpace(rule))
		}
		switch v, ok := values["outline-offset"]; {
		case !ok:
		case v == "var(--focus-offset)":
		case v == "var(--focus-inside-offset)":
			if values["outline-width"] != "var(--focus-inside-width)" {
				t.Errorf("ring inside a control without var(--focus-inside-width) in %s", normSpace(rule))
			}
		default:
			t.Errorf("outline-offset %q is not a focus token in %s", v, normSpace(rule))
		}
	}
}
