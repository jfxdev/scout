package content

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// originalSize is the field key of the size before compression, as repack
// sites publish it next to the download size.
const originalSize = "original_size"

// maxCompanies bounds the stored list of companies.
const maxCompanies = 1000

// sizeRe reads a size such as "4,2 GB" or "from 6.6 GB" (a selective
// download: the smallest choice), also with variants: "11.2/11.7 GB",
// "7.3~7.7 GB", "43.7 or 53.7 GB" or "1.2/1.3 GB or 2/2.2 GB". The first number
// is the value in bytes.
var sizeRe = func() *regexp.Regexp {
	num := `\d+(?:[.,]\d+)?`
	variants := num + `(?:\s*[/~–-]\s*` + num + `)*`
	return regexp.MustCompile(`(?i)^\s*(?:(?:from|a partir de|desde)\s+)?(` + num + `)(?:\s*[/~–-]\s*` + num + `)*` +
		`(?:\s+(?:or|ou)\s+` + variants + `)*\s*([kmgt])i?b\b(?:\s+(?:or|ou)\s+` + variants + `\s*[kmgt]i?b\b)*`)
}()

// parseSize returns the size as published, without notes such as
// "[Selective Download]", and its value in bytes.
func parseSize(text string) (string, int64) {
	m := sizeRe.FindStringSubmatch(text)
	if m == nil {
		return "", 0
	}
	n, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
	power := strings.Index("kmgt", strings.ToLower(m[2])) + 1
	bytes := n * math.Pow(1024, float64(power))
	if err != nil || bytes >= 1<<50 {
		return "", 0
	}
	return clip(strings.Join(strings.Fields(m[0]), " "), 60), int64(bytes)
}

// companies normalizes a list of studios. Sources such as repack sites list
// developers and publishers together, in no fixed order, so the whole list is
// kept in the published order, without repeated names.
func companies(text string) string {
	var out, seen []string
	for _, name := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' }) {
		name = strings.Join(strings.Fields(name), " ")
		if name != "" && !slices.Contains(seen, fold(name)) {
			seen = append(seen, fold(name))
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

var (
	// emulatorRe names console emulators.
	emulatorRe = regexp.MustCompile(`(?i)\b(yuzu|ryujinx|suyu|sudachi|citron|rpcs3|pcsx2|ppsspp|cemu|citra|xenia|vita3k|duckstation|retroarch|shadps4)\b`)
	// emulationRe is a generic mention, also used for Steam or DRM emulators on
	// PC releases; it only counts next to a console.
	emulationRe = regexp.MustCompile(`(?i)\b(emulat(or|ors|ed|ion)|emulad[oa]s?|emulador(es)?|emus?)\b`)
	// consoleRe names consoles and handhelds.
	consoleRe = regexp.MustCompile(`(?i)\b(android|ios|switch|ps[1-5vp]|ps ?vita|playstation|xbox|wii( ?u)?|gamecube|n64|n?3ds|nds|game ?boy|gba|snes|mega ?drive|dreamcast)\b`)
)

// inferPlatform assumes a Windows PC release when the publication names no
// platform and shows no sign of a console or a console emulator: a console in
// the title, an emulator by name anywhere, or a word like "emulator" in the
// same line as a console. Other mentions of consoles are ignored, because
// descriptions often tell where a game first came out.
func inferPlatform(title string, doc document) string {
	if consoleRe.MatchString(title) || emulatorRe.MatchString(title) {
		return ""
	}
	for _, l := range doc.lines {
		if emulatorRe.MatchString(l.text) || (emulationRe.MatchString(l.text) && consoleRe.MatchString(l.text)) {
			return ""
		}
	}
	return "Windows"
}
