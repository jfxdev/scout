package app

import (
	"context"
	"errors"
	"testing"

	"github.com/jfxdev/scout/internal/content"
)

func TestOpenRelativeDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := Open(context.Background(), "./data")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA user_version = -1"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), "data"); err == nil {
		t.Fatal("negative schema version accepted")
	}
}

func TestSameSource(t *testing.T) {
	const stored = "http://example.org/jogos.xml"
	for current, want := range map[string]bool{
		stored:                                true,
		"https://www.example.org/jogos.xml/":  true,
		"https://example.org/noticias.xml":    false,
		"https://example.org/jogos.xml?c=2":   false,
		"https://example.org:8080/jogos.xml":  false,
		"https://outro.example.org/jogos.xml": false,
	} {
		if sameSource(stored, current) != want {
			t.Errorf("%s: want %v", current, want)
		}
	}
}

func TestGroupingInDoubtStaysSeparate(t *testing.T) {
	page := func(id int64, year int) member {
		return member{game: id, parsed: content.Parsed{Developer: "Farol", Year: year}}
	}
	two := []member{page(1, 2024), page(2, 2025)}
	for name, tc := range map[string]struct {
		members []member
		year    int
		want    int64
	}{
		"one candidate":           {two[:1], 0, 1},
		"year picks the page":     {two, 2025, 2},
		"no year, two pages":      {two, 0, 0},
		"page without year again": {append(two, page(3, 0)), 0, 3},
	} {
		if got := matchGame(tc.members, content.Parsed{Developer: "Farol", Year: tc.year}); got != tc.want {
			t.Errorf("%s: page %d, want %d", name, got, tc.want)
		}
	}
	full := content.Parsed{Version: "1.0", Platform: "Linux", SizeBytes: 10}
	if !sameEdition(full, full) {
		t.Fatal("identical releases must share an edition")
	}
	for name, p := range map[string]content.Parsed{"no platform": {Version: "1.0", SizeBytes: 10}, "no size": {Version: "1.0", Platform: "Linux"}} {
		if sameEdition(p, p) {
			t.Errorf("%s: releases merged without evidence", name)
		}
	}
}

func TestProfileRules(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Service{DB: db}
	first, err := s.SaveProfile(ctx, 0, "Antigo", "game", content.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProfile(ctx, first.ID, "Novo", "", content.Config{}); err != nil {
		t.Fatal(err)
	}
	// The former name is free again; the current one is not.
	second, err := s.SaveProfile(ctx, 0, "Antigo", "game", content.Config{})
	if err != nil || second.Slug == first.Slug {
		t.Fatalf("%+v %v", second, err)
	}
	for _, name := range []string{"novo", "NOVO"} {
		if _, err := s.SaveProfile(ctx, second.ID, name, "", content.Config{}); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SaveProfile(ctx, 0, "éééééééééééééééééééééééééééééééééééééééééé", "game", content.Config{}); err != nil {
		t.Errorf("42 accented characters: %v", err)
	}
	clash := content.Config{LabelAliases: map[string][]string{"version": {"Revisão"}, "size": {"revisao"}}}
	if _, err := s.SaveProfile(ctx, 0, "Outro", "game", clash); err == nil {
		t.Error("one label for two fields accepted")
	}
}

func TestIgnoredEdit(t *testing.T) {
	for name, tc := range map[string]struct {
		want, before, after string
		ignored             bool
	}{
		"applied":            {"Novo", "Antigo", "Novo", false},
		"unchanged":          {"Antigo", "Antigo", "Antigo", false},
		"rewritten":          {"A & B", "Antigo", "A ＆ B", false},
		"rewritten again":    {"A & B", "A ＆ B", "A ＆ B", false},
		"escaped":            {"a 'b'", "a &#039;b&#039;", "a &#039;b&#039;", false},
		"category not made":  {"Jogos", "", "", true},
		"rename not applied": {"Novo", "Antigo", "Antigo", true},
	} {
		if ignored(tc.want, tc.before, tc.after) != tc.ignored {
			t.Errorf("%s: want %v", name, tc.ignored)
		}
	}
}
