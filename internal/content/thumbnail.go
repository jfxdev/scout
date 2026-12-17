package content

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var (
	coverHint       = regexp.MustCompile(`(?:^|[^\pL\pN])(cover|capa|poster|featured|wp-post-image|post-thumbnail)(?:$|[^\pL\pN])`)
	decorationHint  = regexp.MustCompile(`(?:^|[\s_-])(smiley|smilies|emoji|emoticon|icon|avatar|badge|logo|pixel|spacer|tracker|tracking|counter)(?:$|[\s_-])`)
	placeholderFile = regexp.MustCompile(`^(?:(?:tracking[-_])?pixel|spacer|transparent|blank|1x1)\.`)
)

// Thumbnail selects an image from the bounded publication HTML for a feed card.
// Prefer a cover label, then the principal left-aligned image, then document order.
func Thumbnail(source, base string) string {
	var aligned, ordinary string
	for _, img := range read(source).images {
		// FreshRSS retains the original class and id under these attributes.
		class := fold(attr(img, "class") + " " + attr(img, "data-sanitized-class"))
		id := fold(attr(img, "id") + " " + attr(img, "data-sanitized-id"))
		if decorationHint.MatchString(class+" "+id) || smallImage(img) {
			continue
		}
		for _, raw := range imageSources(img) {
			src, ok := SafeURL(raw, base)
			if !ok {
				continue
			}
			u, _ := url.Parse(src) // SafeURL has already parsed and validated this address.
			if placeholderFile.MatchString(strings.ToLower(path.Base(u.Path))) {
				continue
			}
			if coverHint.MatchString(class + " " + fold(attr(img, "alt"))) {
				return src
			}
			if aligned == "" && slices.Contains(strings.Fields(class), "alignleft") {
				aligned = src
			}
			if ordinary == "" {
				ordinary = src
			}
			break
		}
	}
	return first(aligned, ordinary)
}

func imageSources(img *html.Node) []string {
	// Lazy loaders keep the real address in data-original or data-src.
	return []string{attr(img, "data-original"), attr(img, "data-src"), attr(img, "src")}
}

func smallImage(img *html.Node) bool {
	for _, a := range img.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "width", "height":
			size, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(a.Val), "px"))
			if err == nil && size >= 0 && size <= 32 {
				return true
			}
		}
	}
	return false
}
