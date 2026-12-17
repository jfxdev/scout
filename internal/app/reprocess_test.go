package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jfxdev/scout/internal/content"
	"github.com/jfxdev/scout/internal/freshrss"
)

// repackItem is a synthetic post laid out like a repack site's: the release
// data are "label: value" lines that older versions did not read.
func repackItem(id, title, version, size string) freshrss.Item {
	return freshrss.Item{
		ID: id, Title: title + " – v" + version, URL: "https://repacks.example.invalid/" + id + "/",
		Published: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		HTML: `<p><img class="alignleft" src="https://images.example.invalid/` + id + `.jpg" /><br />
Genres/Tags: Action, Shooter, First-person, 3D<br />
Companies: <strong>Estúdio Farol, Coletivo Duna, Editora Maré</strong><br />
Original Size: <strong>21.1 GB</strong><br />
Repack Size: <strong>from ` + size + `</strong> [Selective Download]</p>
<p>Mergulhe em um farol esquecido no fundo do mar e descubra o que apagou a sua luz.</p>`,
	}
}

// TestReprocessFillsOldRecords starts from what older versions stored for such
// posts: pages, editions and a torrent link, with the release data missing.
func TestReprocessFillsOldRecords(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Service{DB: db}
	profile, err := s.Profile(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	game, _ := content.Lookup(profile.Kind)
	feed := freshrss.Feed{ID: 7, Title: "Repacks"}
	process := func(item freshrss.Item) {
		t.Helper()
		var res SyncResult
		if err := s.process(ctx, profile, game, feed, item, &res); err != nil {
			t.Fatal(err)
		}
	}
	count := func(table string) (n int) {
		t.Helper()
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Two posts of the same game, recorded before the fix: each on its own page,
	// since neither developer nor cover could join them.
	versions := map[string]string{"a": "1.0.29840", "b": "1.0.30000"}
	old := []freshrss.Item{repackItem("a", "Farol Submerso", versions["a"], "6.6 GB"), repackItem("b", "Farol Submerso", versions["b"], "6.8 GB")}
	editions := map[string]int64{}
	for _, item := range old {
		parsed := content.Parsed{Title: "Farol Submerso", Version: versions[item.ID], Cover: "https://images.example.invalid/" + item.ID + ".jpg",
			Description: "Genres/Tags: Action, Shooter, First-person, 3D\n\nCompanies: Estúdio Farol, Coletivo Duna, Editora Maré",
			Genres:      []string{}, Images: []string{}, Magnets: []string{}, Missing: []string{"platform", "genre", "size"}, Status: content.StatusPartial}
		raw, _ := json.Marshal(parsed)
		res, err := db.Exec("INSERT INTO games(profile_id, title, match_key) VALUES (1, 'Farol Submerso', ?)", content.MatchKey(parsed.Title))
		if err != nil {
			t.Fatal(err)
		}
		gameID, _ := res.LastInsertId()
		res, _ = db.Exec("INSERT INTO editions(game_id) VALUES (?)", gameID)
		editions[item.ID], _ = res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO publications(profile_id, edition_id, feed_id, feed_title, item_id, url, title, match_key, published_at, processed_at, parsed)
			VALUES (1, ?, 7, 'Repacks', ?, ?, ?, ?, 1, 1, ?)`, editions[item.ID], item.ID, item.URL, item.Title, content.MatchKey(parsed.Title), string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO torrent_links(edition_id, worker_id, hash) VALUES (?, 'w1', ?)", editions["a"], "aa"); err != nil {
		t.Fatal(err)
	}

	for _, item := range old {
		process(item)
	}
	if count("games") != 2 || count("editions") != 2 || count("publications") != 2 || count("torrent_links") != 1 {
		t.Fatal("reprocessing created or removed records")
	}
	for _, item := range old {
		var edition int64
		if err := db.QueryRow("SELECT edition_id FROM publications WHERE item_id = ?", item.ID).Scan(&edition); err != nil || edition != editions[item.ID] {
			t.Fatalf("%s moved to edition %d", item.ID, edition)
		}
	}
	var gameID int64
	if err := db.QueryRow("SELECT game_id FROM editions WHERE id = ?", editions["a"]).Scan(&gameID); err != nil {
		t.Fatal(err)
	}
	page, err := s.Game(ctx, gameID)
	if err != nil {
		t.Fatal(err)
	}
	e := page.Editions[0]
	if page.Incomplete || page.Developer != "Estúdio Farol, Coletivo Duna, Editora Maré" || len(page.Genres) != 4 ||
		e.Platform != "Windows" || e.Size != "from 6.6 GB" || e.Version != "1.0.29840" || len(e.Links) != 1 {
		t.Fatalf("page %+v", page)
	}

	// A new post that fits both old pages stays apart: in doubt, pages are not
	// joined, and old pages are never merged by reprocessing.
	process(repackItem("c", "Farol Submerso", "1.0.31000", "7 GB"))
	if count("games") != 3 {
		t.Fatalf("%d pages", count("games"))
	}
	// Once the operator joins the old pages, the same release from another post
	// shares its edition (same version, platform and size), and a new version
	// becomes another edition of the page.
	if _, err := s.MoveEdition(ctx, editions["b"], gameID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveEdition(ctx, mustEdition(t, s, "c"), gameID); err != nil {
		t.Fatal(err)
	}
	process(repackItem("d", "Farol Submerso", "1.0.29840", "6.6 GB"))
	process(repackItem("e", "Farol Submerso", "1.0.32000", "7.1 GB"))
	if got := mustEdition(t, s, "d"); got != editions["a"] {
		t.Fatalf("same release in edition %d, want %d", got, editions["a"])
	}
	if page, _ = s.Game(ctx, gameID); len(page.Editions) != 4 {
		t.Fatalf("%d editions", len(page.Editions))
	}
}

func mustEdition(t *testing.T, s *Service, item string) int64 {
	t.Helper()
	var id int64
	if err := s.DB.QueryRow("SELECT edition_id FROM publications WHERE item_id = ?", item).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
