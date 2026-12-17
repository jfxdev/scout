package content

import (
	"encoding/xml"
	"os"
	"slices"
	"strings"
	"testing"
)

// fixtures loads the synthetic feed also used by the end-to-end test.
func fixtures(t *testing.T) map[string]Publication {
	t.Helper()
	data, err := os.ReadFile("../../e2e/feed/jogos.xml")
	if err != nil {
		t.Fatal(err)
	}
	var feed struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		t.Fatal(err)
	}
	out := map[string]Publication{}
	for _, i := range feed.Items {
		out[i.Link[strings.LastIndexByte(i.Link, '/')+1:]] = Publication{Title: i.Title, URL: i.Link, HTML: i.Description}
	}
	return out
}

func TestGameComplete(t *testing.T) {
	p := Game{}.Parse(Config{}, fixtures(t)["lanterna-win"])
	if p.Status != StatusComplete || len(p.Missing) != 0 {
		t.Fatalf("status %s missing %v", p.Status, p.Missing)
	}
	if p.Title != "Lanterna de Vidro" || p.Platform != "Windows" || p.Version != "1.2.0" ||
		p.Developer != "Estúdio Farol" || p.Year != 2025 || p.Size != "4,2 GB" || p.SizeBytes != 4509715660 {
		t.Fatalf("unexpected %+v", p)
	}
	if !slices.Equal(p.Genres, []string{"Aventura", "Quebra-cabeça"}) {
		t.Fatalf("genres %v", p.Genres)
	}
	if p.Cover != "https://images.example.invalid/lanterna/capa.png" || len(p.Images) != 2 || len(p.Magnets) != 1 {
		t.Fatalf("media %q %v %v", p.Cover, p.Images, p.Magnets)
	}
	if !strings.HasPrefix(p.Description, "Guie uma vidraceira") || strings.Contains(p.Description, "Magnet") {
		t.Fatalf("description %q", p.Description)
	}
}

func TestGameTableLayout(t *testing.T) {
	p := Game{}.Parse(Config{}, fixtures(t)["lanterna-linux"])
	if p.Platform != "Linux" || p.Version != "1.3.0" || p.Size != "3.9 GB" || p.Developer != "Estúdio Farol" || p.Year != 2025 {
		t.Fatalf("unexpected %+v", p)
	}
	if !strings.HasPrefix(p.Description, "Edição para Linux") {
		t.Fatalf("description %q", p.Description)
	}
}

func TestGameIncompleteAndUnexpected(t *testing.T) {
	all := fixtures(t)
	p := Game{}.Parse(Config{}, all["orbita"])
	if p.Status != StatusPartial || !slices.Contains(p.Missing, "cover") || !slices.Contains(p.Missing, "version") {
		t.Fatalf("%s %v", p.Status, p.Missing)
	}
	p = Game{}.Parse(Config{}, all["estranho"])
	if p.Status != StatusUnrecognized {
		t.Fatalf("status %s", p.Status)
	}
	if p.Cover != "" || len(p.Images) != 0 || len(p.Magnets) != 0 || strings.Contains(p.Description, "alert") {
		t.Fatalf("unsafe content kept: %+v", p)
	}
	for _, broken := range []string{"", "<", "<table><td><td></p></div>", strings.Repeat("<div>", 5000)} {
		if got := (Game{}).Parse(Config{}, Publication{HTML: broken}); got.Status != StatusUnrecognized {
			t.Fatalf("%q: %s", broken[:min(len(broken), 20)], got.Status)
		}
	}
}

func TestGameTitleTagsAndProfileConfig(t *testing.T) {
	p := Game{}.Parse(Config{DefaultPlatform: "Windows", LabelAliases: map[string][]string{"version": {"Revisão"}}},
		Publication{Title: "Jogo Inventado (v2.0.1) [x64]", HTML: "<p>Revisão: 7</p>"})
	if p.Title != "Jogo Inventado" || p.Version != "7" || p.Platform != "Windows" {
		t.Fatalf("%+v", p)
	}
}

func TestSafeURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://cdn.example.org/a.png": true,
		"/a.png":                        true,
		"javascript:alert(1)":           false,
		"data:image/png;base64,AA":      false,
		"http://127.0.0.1/a":            false,
		"http://127.1/a":                false,
		"http://10.0.0.5/a":             false,
		"http://100.100.1.2/a":          false,
		"http://[::ffff:127.0.0.1]/a":   false,
		"http://[::1]/a":                false,
		"http://freshrss/a":             false,
		"http://nas.local/a":            false,
		"https://u:p@example.org/a":     false,
	} {
		if _, got := SafeURL(raw, "https://feed.example.org/post"); got != want {
			t.Errorf("%s: got %v", raw, got)
		}
	}
}

func TestMatchKey(t *testing.T) {
	if MatchKey("  Órbita: Sete! ") != "orbita sete" {
		t.Fatal(MatchKey("  Órbita: Sete! "))
	}
}

func TestAwkwardMarkup(t *testing.T) {
	parse := func(html string) Parsed {
		return Game{}.Parse(Config{}, Publication{Title: "Jogo [Linux] v1.0", HTML: html})
	}
	cell := parse(`<table><tr><th>Descrição</th><td><h3>Sobre</h3><p>Curta.</p></td></tr><tr><th>Versão</th><td>2.0</td></tr></table>`)
	if cell.Description != "Sobre Curta." || cell.Version != "2.0" {
		t.Errorf("table cell: %q %q", cell.Description, cell.Version)
	}
	repeated := parse(`<p>Gênero: Ação</p><p>Descrição: Um jogo.</p><p>Gênero: Outro</p><p>Aviso solto.</p>`)
	if repeated.Description != "Um jogo." || len(repeated.Genres) != 1 || repeated.Genres[0] != "Ação" {
		t.Errorf("repeated label: %q %v", repeated.Description, repeated.Genres)
	}
	broken := Game{}.Parse(Config{}, Publication{Title: "Aviso", HTML: `<a href="magnet:?">x</a><a href="magnet:?dn=y">y</a>`})
	if len(broken.Magnets) != 0 || broken.Status != StatusUnrecognized {
		t.Errorf("magnet without info-hash: %v %s", broken.Magnets, broken.Status)
	}
}

func TestTorrentLinksExtracted(t *testing.T) {
	p := (Game{}).Parse(Config{}, Publication{Title: "Teste", URL: "https://example.org/post", HTML: `<a href="/files/game.torrent?x=1">arquivo</a><a href="http://127.0.0.1/private.torrent">local</a><a href="https://u:p@example.org/a.torrent">credencial</a>`})
	if len(p.TorrentURLs) != 1 || p.TorrentURLs[0] != "https://example.org/files/game.torrent?x=1" {
		t.Fatalf("urls: %v", p.TorrentURLs)
	}
}
