package content

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jfxdev/scout/internal/torrentid"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Game interprets publications about game releases.
type Game struct{}

func (Game) Kind() string  { return "game" }
func (Game) Label() string { return "Publicações de jogos" }

func (Game) Fields() []string {
	return []string{"platform", "genre", "version", "size", "developer", "year", "description", "title"}
}

const (
	maxHTML        = 512 << 10
	maxNodes       = 20000
	maxDescription = 4000
	maxImages      = 12
	maxMagnets     = 5
	maxField       = 200
)

var defaultAliases = map[string][]string{
	"title":       {"titulo", "nome", "nome do jogo", "title", "game"},
	"platform":    {"plataforma", "plataformas", "sistema", "platform", "system"},
	"genre":       {"genero", "generos", "genre", "genres", "genres/tags", "genre/tags", "generos/tags"},
	"version":     {"versao", "version", "build"},
	"size":        {"tamanho", "size", "tamanho do arquivo", "file size", "repack size", "tamanho do repack", "download size", "tamanho do download"},
	"developer":   {"desenvolvedor", "desenvolvedora", "estudio", "developer", "desenvolvedores", "desenvolvedoras", "estudios", "developers", "company", "companies", "empresa", "empresas"},
	"year":        {"ano", "lancamento", "data de lancamento", "year", "release date", "ano de lancamento"},
	"description": {"descricao", "sinopse", "sobre", "sobre o jogo", "description", "about"},
	// Only a fallback for "size", so it is not offered for profile aliases.
	originalSize: {"original size", "tamanho original"},
}

var platforms = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"Windows", regexp.MustCompile(`(?i)\b(windows|win ?(64|32)|pc)\b`)},
	{"Linux", regexp.MustCompile(`(?i)\b(linux|steam ?os)\b`)},
	{"macOS", regexp.MustCompile(`(?i)\b(mac ?os( x)?|mac)\b`)},
	{"Android", regexp.MustCompile(`(?i)\bandroid\b`)},
	{"Switch", regexp.MustCompile(`(?i)\b(nintendo )?switch\b`)},
	{"PlayStation 5", regexp.MustCompile(`(?i)\b(ps5|playstation 5)\b`)},
	{"PlayStation 4", regexp.MustCompile(`(?i)\b(ps4|playstation 4)\b`)},
	{"Xbox", regexp.MustCompile(`(?i)\bxbox( one| series [xs])?\b`)},
}

var (
	bracketRe = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|\{[^}]*\}`)
	versionRe = regexp.MustCompile(`(?i)(?:^|\s)(?:v\.? ?(\d+(?:\.\d+)+[a-z]?|\d+)|vers[aã]o ?(\d+(?:\.\d+)*)|(build ?\d+))(?:\s|$)`)
	yearRe    = regexp.MustCompile(`\b(19[7-9]\d|20\d\d)\b`)
)

type document struct {
	lines  []line
	images []*html.Node
	links  []string
}

type line struct {
	text    string
	heading bool
}

func (g Game) Parse(cfg Config, pub Publication) Parsed {
	p := Parsed{Genres: []string{}, Images: []string{}, Magnets: []string{}, Missing: []string{}}
	doc := read(pub.HTML)
	fields, prose := extract(cfg, doc)

	titlePlatform, titleVersion, title := splitTitle(pub.Title)
	if v := fields["title"]; v != "" {
		title = v
	}
	p.Title = clip(title, maxField)
	p.Platform = clip(first(fields["platform"], titlePlatform, cfg.DefaultPlatform, inferPlatform(pub.Title, doc)), maxField)
	if canonical := platformNames(p.Platform); canonical != "" {
		p.Platform = canonical
	}
	p.Version = clip(strings.TrimPrefix(strings.TrimPrefix(first(fields["version"], titleVersion), "v"), "V"), 60)
	// The whole list is compared when grouping, so it is only cut when absurd.
	p.Developer = clip(companies(fields["developer"]), maxCompanies)
	if y := yearRe.FindString(fields["year"]); y != "" {
		p.Year, _ = strconv.Atoi(y)
	}
	for _, genre := range strings.FieldsFunc(fields["genre"], func(r rune) bool {
		return r == ',' || r == '/' || r == ';' || r == '|'
	}) {
		if genre = strings.TrimSpace(genre); genre != "" && len(p.Genres) < 10 {
			p.Genres = append(p.Genres, clip(genre, 60))
		}
	}
	// The original size counts only when the post gives no download size.
	p.Size, p.SizeBytes = parseSize(first(fields["size"], fields[originalSize]))
	p.Description = clip(first(fields["description"], strings.Join(prose, "\n\n")), maxDescription)

	cover := ""
	for _, img := range doc.images {
		src, ok := SafeURL(first(imageSources(img)...), pub.URL)
		if !ok || slices.Contains(p.Images, src) || len(p.Images) >= maxImages {
			continue
		}
		hint := fold(attr(img, "class") + " " + attr(img, "alt"))
		if cover == "" && (strings.Contains(hint, "cover") || strings.Contains(hint, "capa")) {
			cover = src
		}
		p.Images = append(p.Images, src)
	}
	if cover == "" && len(p.Images) > 0 {
		cover = p.Images[0]
	}
	if cover != "" {
		p.Cover = cover
		p.Images = slices.DeleteFunc(p.Images, func(s string) bool { return s == cover })
	}
	for _, link := range doc.links {
		if address, ok := SafeURL(link, pub.URL); ok && len(p.TorrentURLs) < maxMagnets {
			u, _ := url.Parse(address)
			if strings.EqualFold(path.Ext(u.Path), ".torrent") && !slices.Contains(p.TorrentURLs, address) {
				p.TorrentURLs = append(p.TorrentURLs, address)
			}
		}
		// Only magnets the add endpoint would accept are offered.
		if len(link) <= 4096 && !slices.Contains(p.Magnets, link) && len(p.Magnets) < maxMagnets {
			if _, err := torrentid.Magnet(link); err == nil {
				p.Magnets = append(p.Magnets, link)
			}
		}
	}

	for _, check := range []struct {
		name    string
		missing bool
	}{
		{"title", p.Title == ""},
		{"cover", p.Cover == ""},
		{"description", p.Description == ""},
		{"platform", p.Platform == ""},
		{"genre", len(p.Genres) == 0},
		{"version", p.Version == ""},
		{"size", p.Size == ""},
	} {
		if check.missing {
			p.Missing = append(p.Missing, check.name)
		}
	}
	structured := p.Version != "" || p.Size != "" || p.Developer != "" || len(p.Genres) > 0 ||
		fields["platform"] != "" || titlePlatform != "" || len(p.Magnets) > 0
	switch {
	case len(p.Missing) == 0:
		p.Status = StatusComplete
	case structured:
		p.Status = StatusPartial
	default:
		p.Status = StatusUnrecognized
	}
	return p
}

// extract separates "label: value" fields from running text.
func extract(cfg Config, doc document) (map[string]string, []string) {
	labels := map[string]string{}
	for field, names := range defaultAliases {
		for _, name := range names {
			labels[name] = field
		}
	}
	for field, names := range cfg.LabelAliases {
		for _, name := range names {
			labels[fold(name)] = field
		}
	}
	fields := map[string]string{}
	var prose, description []string
	pending, inDescription := "", false
	for _, l := range doc.lines {
		label, value, hasColon := strings.Cut(l.text, ":")
		field, known := labels[fold(label)]
		switch {
		case known && hasColon && strings.TrimSpace(value) != "":
			value = strings.TrimSpace(value)
			inDescription = field == "description"
			if inDescription {
				description = append(description, value)
			} else if fields[field] == "" {
				fields[field] = value
			}
			pending = ""
		case known: // label alone: the value is what follows
			pending, inDescription = field, field == "description"
		case l.heading:
			pending, inDescription = "", false
		case inDescription:
			description = append(description, l.text)
		case pending != "":
			if fields[pending] == "" {
				fields[pending] = l.text
			}
			pending = ""
		case utf8.RuneCountInString(l.text) >= 40:
			prose = append(prose, l.text)
		}
	}
	if len(description) > 0 {
		fields["description"] = strings.Join(description, "\n\n")
	}
	return fields, prose
}

// read flattens HTML into text lines, images and links, skipping active or
// embedded content.
func read(source string) document {
	var doc document
	if len(source) > maxHTML {
		source = source[:maxHTML]
	}
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(source), context)
	if err != nil {
		return doc
	}
	var buf strings.Builder
	heading := false
	flush := func() {
		if text := strings.Join(strings.Fields(buf.String()), " "); text != "" {
			doc.lines = append(doc.lines, line{text: text, heading: heading})
		}
		buf.Reset()
		heading = false
	}
	count := 0
	var walk func(n *html.Node, depth int)
	walk = func(n *html.Node, depth int) {
		if count++; count > maxNodes || depth > 200 {
			return
		}
		switch n.Type {
		case html.TextNode:
			buf.WriteString(n.Data)
			return
		case html.ElementNode:
		default:
			return
		}
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Iframe, atom.Object, atom.Embed, atom.Template, atom.Noscript, atom.Svg, atom.Form:
			return
		case atom.Br:
			flush()
			return
		case atom.Img:
			doc.images = append(doc.images, n)
			return
		case atom.A:
			href := strings.TrimSpace(attr(n, "href"))
			doc.links = append(doc.links, href)
			// The text of a download link is not part of the description.
			if strings.HasPrefix(href, "magnet:") || strings.HasSuffix(strings.ToLower(href), ".torrent") {
				return
			}
		}
		block := isBlock(n.DataAtom)
		if block {
			flush()
		}
		switch n.DataAtom {
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			heading = true
		case atom.Td:
			// A two column table is a list of label and value.
			if prev := previousElement(n); prev != nil && (prev.DataAtom == atom.Th || prev.DataAtom == atom.Td) && len(doc.lines) > 0 {
				start := len(doc.lines)
				if !strings.Contains(doc.lines[start-1].text, ":") {
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						walk(c, depth+1)
					}
					flush()
					// Everything the cell holds is the value of the label.
					var value []string
					for _, l := range doc.lines[start:] {
						value = append(value, l.text)
					}
					doc.lines = doc.lines[:start]
					doc.lines[start-1].text += ": " + strings.Join(value, " ")
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth+1)
		}
		if block {
			flush()
		}
	}
	for _, n := range nodes {
		walk(n, 0)
	}
	flush()
	return doc
}

func isBlock(a atom.Atom) bool {
	switch a {
	case atom.P, atom.Div, atom.Li, atom.Ul, atom.Ol, atom.Tr, atom.Td, atom.Th, atom.Table,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Section, atom.Article,
		atom.Blockquote, atom.Dt, atom.Dd, atom.Dl, atom.Pre, atom.Figure, atom.Figcaption, atom.Header, atom.Footer:
		return true
	}
	return false
}

func previousElement(n *html.Node) *html.Node {
	for p := n.PrevSibling; p != nil; p = p.PrevSibling {
		if p.Type == html.ElementNode {
			return p
		}
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// splitTitle pulls platform and version tags out of a publication title.
func splitTitle(title string) (platform, version, name string) {
	title = strings.Join(strings.Fields(title), " ")
	platform = platformNames(strings.Join(bracketRe.FindAllString(title, -1), " "))
	if m := versionRe.FindStringSubmatch(bracketRe.ReplaceAllStringFunc(title, func(s string) string {
		return " " + s[1:len(s)-1] + " "
	})); m != nil {
		version = first(m[1], m[2], m[3])
	}
	name = bracketRe.ReplaceAllString(title, " ")
	name = versionRe.ReplaceAllString(name, " ")
	name = strings.Trim(strings.Join(strings.Fields(name), " "), " -–|")
	if name == "" {
		name = title
	}
	return platform, version, name
}

func platformNames(text string) string {
	var out []string
	for _, p := range platforms {
		if p.pattern.MatchString(text) {
			out = append(out, p.name)
		}
	}
	return strings.Join(out, ", ")
}

// MatchKey is the comparable form of a title.
func MatchKey(title string) string {
	return strings.Join(strings.FieldsFunc(fold(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n",
)

// Fold lowercases and strips accents, for comparisons.
func fold(s string) string {
	return accents.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// Fold is the exported form of the comparison normalization.
func Fold(s string) string { return fold(s) }

func first(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}
