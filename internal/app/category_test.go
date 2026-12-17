package app

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jfxdev/scout/internal/content"
)

func TestPickCategory(t *testing.T) {
	for name, tc := range map[string]struct {
		category   string
		used       map[string]int
		registered []string
		want       string
	}{
		"registry spelling in use":       {"GAMES", map[string]int{"games": 1, "Games": 1}, []string{"Games"}, "Games"},
		"most used on the worker":        {"GAMES", map[string]int{"games": 3, "Games": 1}, nil, "games"},
		"tie broken by name":             {"GAMES", map[string]int{"games": 1, "Games": 1}, nil, "Games"},
		"worker wins over registry":      {"Games", map[string]int{"games": 1}, []string{"Games"}, "games"},
		"registry when worker has none":  {"games", nil, []string{"Games"}, "Games"},
		"exact registry name kept":       {"games", nil, []string{"Games", "games"}, "games"},
		"first registry name otherwise":  {"GAMES", nil, []string{"games", "Games"}, "Games"},
		"unknown category kept as given": {"Jogos", nil, nil, "Jogos"},
	} {
		if got := pickCategory(tc.category, tc.used, tc.registered); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestSpoonGirlCategoryMigration(t *testing.T) {
	for stored, want := range map[string]string{
		`{}`:                           "Games",
		`{"torrent_category":""}`:      "Games",
		`{"torrent_category":"jogos"}`: "jogos",
		`{"default_platform":"PC"}`:    "Games",
	} {
		dir := t.TempDir()
		db, err := Open(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		// Back to the state before the migration, with the given configuration.
		if _, err := db.Exec("UPDATE profiles SET config = ? WHERE slug = 'spoongirl'; PRAGMA user_version = 1", stored); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if db, err = Open(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		profiles, err := (&Service{DB: db}).Profiles(context.Background())
		db.Close()
		if err != nil || len(profiles) != 1 {
			t.Fatal(profiles, err)
		}
		if got := profiles[0].Config; got.TorrentCategory != want {
			t.Errorf("%s: category %q, want %q", stored, got.TorrentCategory, want)
		} else if strings.Contains(stored, "PC") && got.DefaultPlatform != "PC" {
			t.Errorf("%s: other settings lost: %+v", stored, got)
		}
	}
}

func TestSpoonGirlSourcesMigration(t *testing.T) {
	for stored, want := range map[string][]string{
		`{"torrent_category":"Games"}`:                                    {"publication"},
		`{"torrent_category":"jogos","default_platform":"PC"}`:            {"publication"},
		`{"torrent_category":"Games","torrent_sources":["file"]}`:         {"file"},
		`{"torrent_sources":["publication","file"],"torrent_tags":["x"]}`: {"publication", "file"},
	} {
		dir := t.TempDir()
		db, err := Open(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		// Back to the state before the migration, with the given configuration.
		if _, err := db.Exec("UPDATE profiles SET config = ? WHERE slug = 'spoongirl'; PRAGMA user_version = 2", stored); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if db, err = Open(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		var raw string
		if err := db.QueryRow("SELECT config FROM profiles WHERE slug = 'spoongirl'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		db.Close()
		var before, after map[string]any
		json.Unmarshal([]byte(stored), &before)
		if err := json.Unmarshal([]byte(raw), &after); err != nil {
			t.Fatal(raw, err)
		}
		var got []string
		for _, v := range after["torrent_sources"].([]any) {
			got = append(got, v.(string))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: sources %v, want %v", stored, got, want)
		}
		// Everything else is kept as it was.
		delete(after, "torrent_sources")
		delete(before, "torrent_sources")
		if !reflect.DeepEqual(before, after) {
			t.Errorf("%s: configuration changed to %s", stored, raw)
		}
	}
}

func TestProfileSourcesWithoutSetting(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// A profile stored before the setting existed allows every source.
	if _, err := db.Exec(`INSERT INTO profiles(slug, name, kind, config) VALUES ('antigo', 'Antigo', 'game', '{"torrent_category":"x"}')`); err != nil {
		t.Fatal(err)
	}
	profiles, err := (&Service{DB: db}).Profiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range profiles {
		want := []string{content.SourcePublication, content.SourceFile}
		if p.Slug == "spoongirl" {
			want = []string{content.SourcePublication}
		}
		if !slices.Equal(p.Config.TorrentSources, want) {
			t.Errorf("%s: %v, want %v", p.Slug, p.Config.TorrentSources, want)
		}
	}
}
