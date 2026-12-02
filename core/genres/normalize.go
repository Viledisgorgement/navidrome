package genres

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	parenRe     = regexp.MustCompile(`\([^)]*\)`)
	groupSepRe  = regexp.MustCompile(`\s*[;,|]\s*|\s+with\s+`)
	slashRe     = regexp.MustCompile(`\s*/\s*`)
	spaceRe     = regexp.MustCompile(`\s+`)
	influenceRe = regexp.MustCompile(`(?i)\s+influences?$`)
)

// Bare words Metal Archives shares a trailing "Metal" across, as in
// "Black/Death Metal" (= Black Metal + Death Metal)
var metalPrefixes = map[string]bool{
	"black": true, "death": true, "doom": true, "thrash": true, "heavy": true,
	"speed": true, "power": true, "folk": true, "sludge": true, "stoner": true,
	"gothic": true, "progressive": true, "symphonic": true, "pagan": true,
	"viking": true, "atmospheric": true, "melodic": true, "funeral": true,
	"industrial": true, "avant-garde": true, "groove": true, "epic": true,
}

// SplitGenres breaks a Metal Archives genre string into separate genres:
// "Black/Death Metal (early); Atmospheric Black Metal/Post-Rock (later)"
// becomes ["Black Metal", "Death Metal", "Atmospheric Black Metal", "Post-Rock"].
func SplitGenres(s string) []string {
	s = parenRe.ReplaceAllString(s, " ")
	var out []string
	for _, group := range groupSepRe.Split(s, -1) {
		parts := slashRe.Split(strings.TrimSpace(group), -1)
		last := ""
		if n := len(parts); n > 0 {
			last = strings.TrimSpace(parts[n-1])
		}
		sharedMetal := strings.HasSuffix(strings.ToLower(last), " metal")
		for _, part := range parts {
			part = influenceRe.ReplaceAllString(strings.TrimSpace(spaceRe.ReplaceAllString(part, " ")), "")
			if part == "" {
				continue
			}
			if sharedMetal && metalPrefixes[strings.ToLower(part)] {
				part += " Metal"
			}
			out = append(out, part)
		}
	}
	return out
}

// Normalize title-cases genres ("black metal" -> "Black Metal") and drops
// case-insensitive duplicates, keeping the first spelling.
func Normalize(genres []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range genres {
		g = titleCase(strings.TrimSpace(spaceRe.ReplaceAllString(g, " ")))
		key := strings.ToLower(g)
		if g == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, g)
	}
	return out
}

func titleCase(s string) string {
	runes := []rune(s)
	upperNext := true
	for i, r := range runes {
		if upperNext && unicode.IsLetter(r) {
			runes[i] = unicode.ToUpper(r)
		}
		upperNext = r == ' ' || r == '-' || r == '&'
	}
	return string(runes)
}

// simplify reduces a title or name to lowercase letters and digits, for
// lenient comparisons ("Tornet av Sorg..." vs "Tornet Av Sorg")
func simplify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
