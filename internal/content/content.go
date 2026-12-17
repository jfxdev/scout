// Package content turns feed publications into structured data. A profile is a
// reusable configuration of one Interpreter; adding a content type means adding
// an Interpreter to the registry.
package content

import (
	"net"
	"net/url"
	"slices"
	"strings"
)

// Config is the reusable part of a profile.
type Config struct {
	// DefaultPlatform is used when a publication does not name one.
	DefaultPlatform string `json:"default_platform,omitempty"`
	// TorrentCategory and TorrentTags are suggested when adding a torrent.
	TorrentCategory string   `json:"torrent_category,omitempty"`
	TorrentTags     []string `json:"torrent_tags,omitempty"`
	// LabelAliases adds field names used by a source, per field.
	LabelAliases map[string][]string `json:"label_aliases,omitempty"`
	// TorrentSources lists where a torrent may come from when adding one. A
	// configuration saved before the setting existed allows every source.
	TorrentSources []string `json:"torrent_sources,omitempty"`
}

// Sources of a torrent added by the operator.
const (
	// SourcePublication is a magnet found in the publications of the edition.
	SourcePublication = "publication"
	// SourceFile is a .torrent file uploaded by the operator.
	SourceFile = "file"
)

// TorrentSources lists every source, in the order they are shown.
func TorrentSources() []string { return []string{SourcePublication, SourceFile} }

// Sources returns the torrent sources the profile allows.
func (c Config) Sources() []string {
	if c.TorrentSources == nil {
		return TorrentSources()
	}
	return c.TorrentSources
}

// Allows tells whether a torrent may come from source.
func (c Config) Allows(source string) bool { return slices.Contains(c.Sources(), source) }

type Publication struct {
	Title string
	URL   string
	HTML  string
}

const (
	StatusComplete     = "complete"
	StatusPartial      = "partial"
	StatusUnrecognized = "unrecognized"
)

// Parsed is the structured view of a publication. It only holds plain text and
// validated URLs: external HTML is never stored for display.
type Parsed struct {
	Title       string   `json:"title"`
	Cover       string   `json:"cover"`
	Description string   `json:"description"`
	Platform    string   `json:"platform"`
	Genres      []string `json:"genres"`
	Version     string   `json:"version"`
	Size        string   `json:"size"`
	SizeBytes   int64    `json:"size_bytes"`
	Developer   string   `json:"developer"`
	Year        int      `json:"year"`
	Images      []string `json:"images"`
	Magnets     []string `json:"magnets"`
	TorrentURLs []string `json:"torrent_urls"`
	Missing     []string `json:"missing"`
	Status      string   `json:"status"`
}

type Interpreter interface {
	Kind() string
	Label() string
	// Fields lists the keys accepted in Config.LabelAliases.
	Fields() []string
	Parse(Config, Publication) Parsed
}

var registry = []Interpreter{Game{}}

func Interpreters() []Interpreter { return registry }

func Lookup(kind string) (Interpreter, bool) {
	for _, i := range registry {
		if i.Kind() == kind {
			return i, true
		}
	}
	return nil, false
}

// sharedRange is carrier-grade NAT, also used by overlay networks.
var sharedRange = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// SafeURL resolves raw against base and accepts only public http(s) addresses,
// so that feed content cannot point the operator's browser at local services.
func SafeURL(raw, base string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if !u.IsAbs() {
		b, err := url.Parse(base)
		if err != nil || !b.IsAbs() {
			return "", false
		}
		u = b.ResolveReference(u)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedRange.Contains(ip) {
			return "", false
		}
		return u.String(), true
	}
	if !strings.Contains(host, ".") || host == "localhost" || isNumericHost(host) ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".home.arpa") {
		return "", false
	}
	return u.String(), true
}

// isNumericHost rejects alternative IPv4 spellings such as 127.1 that
// browsers accept and net.ParseIP does not.
func isNumericHost(host string) bool {
	last := host[strings.LastIndexByte(host, '.')+1:]
	if strings.HasPrefix(last, "0x") {
		return true
	}
	return last != "" && strings.Trim(last, "0123456789") == ""
}
