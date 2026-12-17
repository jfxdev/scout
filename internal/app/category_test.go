package app

import (
	"context"
	"strings"
	"testing"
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
