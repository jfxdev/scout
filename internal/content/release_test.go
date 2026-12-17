package content

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// repackPost builds a synthetic publication laid out like the posts of repack
// sites: a header block of "label: value" lines followed by features and a
// description. Names, studios and addresses are invented.
func repackPost(title string, header ...string) Publication {
	var b strings.Builder
	b.WriteString(`<h3><span style="color: #339966;">#9001</span> <strong>` + title + `</strong></h3>`)
	b.WriteString(`<p style="height: 200px; display: block;"><a href="https://ficha.example.invalid/jogo"><img class="alignleft" width="150" src="https://images.example.invalid/jogo/capa.jpg" /></a><br />`)
	b.WriteString(strings.Join(header, "<br />\n"))
	b.WriteString(`</p><h3>Repack Features</h3><ul>`)
	b.WriteString(`<li>Based on Jogo.Inventado-EXEMPLO ISO release: jogo.iso (3,008,587,776 bytes)</li>`)
	b.WriteString(`<li>Goldberg Steam emulator applied over the original files, so it starts offline</li>`)
	b.WriteString(`</ul><div class="su-spoiler"><div class="su-spoiler-title">Game Description</div><div class="su-spoiler-content">`)
	b.WriteString(`<p>Mergulhe em um farol esquecido no fundo do mar e descubra o que apagou a sua luz.</p>`)
	b.WriteString(`<p>First released on PlayStation 4, now with a new chapter and remade lighting.</p></div></div>`)
	return Publication{Title: title, URL: "https://repacks.example.invalid/jogo/", HTML: b.String()}
}

func TestRepackHeader(t *testing.T) {
	p := Game{}.Parse(Config{}, repackPost("Farol Submerso: Edição Legado – v1.0.29840",
		`Genres/Tags: <a href="https://repacks.example.invalid/tag/action/">Action</a>, <a href="https://repacks.example.invalid/tag/shooter/">Shooter</a>, <a href="https://repacks.example.invalid/tag/first-person/">First-person</a>, <a href="https://repacks.example.invalid/tag/3d/">3D</a>`,
		`Companies: <strong>Estúdio Farol, Coletivo  Duna, Oficina Coral, estúdio farol, Editora Maré</strong>`,
		`Languages: <strong>ENG/MULTI6</strong>`,
		`Original Size: <strong>21.1 GB</strong>`,
		`Repack Size: <strong>from 6.6 GB</strong> [Selective Download]`))
	if p.Status != StatusComplete || len(p.Missing) != 0 {
		t.Fatalf("status %s missing %v", p.Status, p.Missing)
	}
	if p.Title != "Farol Submerso: Edição Legado" || p.Version != "1.0.29840" || p.Platform != "Windows" || p.Year != 0 {
		t.Fatalf("unexpected %+v", p)
	}
	if !slices.Equal(p.Genres, []string{"Action", "Shooter", "First-person", "3D"}) {
		t.Fatalf("genres %v", p.Genres)
	}
	// Every company, in the published order, once.
	if p.Developer != "Estúdio Farol, Coletivo Duna, Oficina Coral, Editora Maré" {
		t.Fatalf("developer %q", p.Developer)
	}
	// The download size, not the installed one; "from" is the smallest choice.
	if p.Size != "from 6.6 GB" || p.SizeBytes != 7086696038 {
		t.Fatalf("size %q %d", p.Size, p.SizeBytes)
	}
	for _, raw := range []string{"Genres/Tags", "Companies", "Repack Size", "Original Size", "Selective"} {
		if strings.Contains(p.Description, raw) {
			t.Errorf("description keeps %q: %q", raw, p.Description)
		}
	}
	if !strings.Contains(p.Description, "Mergulhe em um farol") {
		t.Errorf("description %q", p.Description)
	}
}

func TestRepackHeaderVariations(t *testing.T) {
	for name, tc := range map[string]struct {
		title     string
		header    []string
		developer string
		size      string
		genres    int
		missing   []string
	}{
		"one company, two variants": {
			"Maré Alta – v2.1", []string{"Genres/Tags: Logic, Puzzle", "Company: <strong>Oficina Coral</strong>", "Original Size: 21.9 GB", "Repack Size: 11.2/11.7 GB"},
			"Oficina Coral", "11.2/11.7 GB", 2, nil,
		},
		"only the original size": {
			"Maré Alta – v2.2", []string{"Genres/Tags: Logic", "Original Size: <strong>731 MB</strong>"},
			"", "731 MB", 1, nil,
		},
		"nothing in the header": {
			"Maré Alta – v2.3", []string{"Languages: ENG"},
			"", "", 0, []string{"genre", "size"},
		},
		"unreadable download size": {
			"Maré Alta – v2.5", []string{"Genres/Tags: Logic", "Original Size: 21.1 GB", "Repack Size: from 2 to 3 GB"},
			"", "", 1, []string{"size"},
		},
		"alternatives": {
			"Maré Alta – v2.4", []string{"Genres/Tags: Logic", "Companies: Oficina Coral, Coletivo Duna", "Repack Size: <strong>26.9/27.3 GB or 34.7/35.1 GB</strong>"},
			"Oficina Coral, Coletivo Duna", "26.9/27.3 GB or 34.7/35.1 GB", 1, nil,
		},
	} {
		p := Game{}.Parse(Config{}, repackPost(tc.title, tc.header...))
		if p.Developer != tc.developer || p.Size != tc.size || len(p.Genres) != tc.genres || p.Platform != "Windows" ||
			!slices.Equal(p.Missing, append([]string{}, tc.missing...)) {
			t.Errorf("%s: %+v", name, p)
		}
		if p.Status == StatusUnrecognized {
			t.Errorf("%s: unrecognized", name)
		}
	}
}

func TestInferredPlatform(t *testing.T) {
	header := []string{"Genres/Tags: Action", "Repack Size: 4 GB"}
	for name, tc := range map[string]struct {
		pub  Publication
		cfg  Config
		want string
	}{
		"plain PC repack":      {repackPost("Farol Submerso – v1.0", header...), Config{}, "Windows"},
		"emulator in title":    {repackPost("Farol Submerso – v1.0 + Ryujinx Emu for PC", header...), Config{}, ""},
		"console in title":     {repackPost("Farol Submerso (Switch) v1.0", header...), Config{}, "Switch"},
		"console without tag":  {repackPost("Farol Submerso for Xbox One v1.0", header...), Config{}, ""},
		"emulator in features": {repackPost("Farol Submerso – v1.0", append(header, "Runs through RPCS3, settings included")...), Config{}, ""},
		"emulated console":     {repackPost("Farol Submerso – v1.0", append(header, "The original PS3 game, emulated")...), Config{}, ""},
		"profile default":      {repackPost("Farol Submerso – v1.0", header...), Config{DefaultPlatform: "Linux"}, "Linux"},
		"labeled platform":     {repackPost("Farol Submerso – v1.0", append(header, "Platform: macOS")...), Config{}, "macOS"},
	} {
		if got := (Game{}).Parse(tc.cfg, tc.pub).Platform; got != tc.want {
			t.Errorf("%s: platform %q, want %q", name, got, tc.want)
		}
	}
}

func TestLongCompanyLists(t *testing.T) {
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("Estúdio Inventado Número %d", i))
	}
	a := Game{}.Parse(Config{}, repackPost("Farol – v1", "Companies: "+strings.Join(names, ", ")+", Editora A"))
	b := Game{}.Parse(Config{}, repackPost("Farol – v1", "Companies: "+strings.Join(names, ", ")+", Editora B"))
	if a.Developer == b.Developer || !strings.HasSuffix(a.Developer, "Editora A") {
		t.Fatalf("lists cut: %q", a.Developer)
	}
}

func TestParseSize(t *testing.T) {
	for text, want := range map[string]string{
		"4,2 GB":                           "4,2 GB 4509715660",
		"from 6.6 GB [Selective Download]": "from 6.6 GB 7086696038",
		"7.3~7.7 GB":                       "7.3~7.7 GB 7838315315",
		"43.7 or 53.7 GB":                  "43.7 or 53.7 GB 46922517708",
		"449/947 MB":                       "449/947 MB 470810624",
		"2 GiB":                            "2 GiB 2147483648",
		"from 2 to 3 GB":                   " 0",
		"unknown":                          " 0",
		"9999999 TB":                       " 0",
	} {
		size, bytes := parseSize(text)
		if got := fmt.Sprintf("%s %d", size, bytes); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
