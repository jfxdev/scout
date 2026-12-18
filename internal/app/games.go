package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jfxdev/scout/internal/content"
)

// Source is the publication a page or edition takes its data from.
type Source struct {
	ID          int64          `json:"id"`
	FeedID      int64          `json:"feed_id"`
	FeedTitle   string         `json:"feed_title"`
	Title       string         `json:"title"`
	URL         string         `json:"url"`
	PublishedAt *time.Time     `json:"published_at"`
	ProcessedAt *time.Time     `json:"processed_at"`
	Parsed      content.Parsed `json:"parsed"`
}

type Edition struct {
	ID          int64    `json:"id"`
	Platform    string   `json:"platform"`
	Version     string   `json:"version"`
	Size        string   `json:"size"`
	Magnets     []string `json:"magnets"`
	TorrentURLs []string `json:"torrent_urls"`
	Missing     []string `json:"missing"`
	Sources     []Source `json:"sources"`
	Links       []Link   `json:"links"`
}

type Game struct {
	ID          int64      `json:"id"`
	ProfileID   int64      `json:"profile_id"`
	Title       string     `json:"title"`
	Cover       string     `json:"cover"`
	Description string     `json:"description"`
	Genres      []string   `json:"genres"`
	Developer   string     `json:"developer"`
	Year        int        `json:"year"`
	Images      []string   `json:"images"`
	Platforms   []string   `json:"platforms"`
	Incomplete  bool       `json:"incomplete"`
	Editions    []Edition  `json:"editions"`
	UpdatedAt   *time.Time `json:"updated_at"`
}

// GameSummary is one card of a profile page.
type GameSummary struct {
	ID        int64    `json:"id"`
	Title     string   `json:"title"`
	Cover     string   `json:"cover"`
	Genres    []string `json:"genres"`
	Platforms []string `json:"platforms"`
	Editions  int      `json:"editions"`
	// MagnetEditions counts editions with a publication magnet or torrent URL.
	MagnetEditions int `json:"magnet_editions"`
	Torrents       int `json:"torrents"`
	// CompletedTorrents counts links confirmed complete at their last observation.
	CompletedTorrents int        `json:"completed_torrents"`
	Incomplete        bool       `json:"incomplete"`
	UpdatedAt         *time.Time `json:"updated_at"`
}

type pageRow struct {
	game, profile, edition int64
	title                  string
	source                 Source
}

// pages builds game pages from their publications, newest first, so a page
// holds no copy that could drift from its sources.
func pages(ctx context.Context, db querier, where string, args ...any) ([]*Game, error) {
	rows, err := query(ctx, db, func(r *sql.Rows) (pageRow, error) {
		var row pageRow
		var published, processed int64
		var raw string
		var sourceID, feedID sql.NullInt64
		var feedTitle, title, address sql.NullString
		var pub, proc sql.NullInt64
		var parsed sql.NullString
		err := r.Scan(&row.game, &row.profile, &row.title, &row.edition,
			&sourceID, &feedID, &feedTitle, &title, &address, &pub, &proc, &parsed)
		published, processed, raw = pub.Int64, proc.Int64, parsed.String
		row.source = Source{ID: sourceID.Int64, FeedID: feedID.Int64, FeedTitle: feedTitle.String, Title: title.String,
			URL: address.String, PublishedAt: fromUnix(published), ProcessedAt: fromUnix(processed), Parsed: unmarshalParsed(raw)}
		return row, err
	}, `SELECT g.id, g.profile_id, g.title, e.id, p.id, p.feed_id, p.feed_title, p.title, p.url,
		p.published_at, p.processed_at, p.parsed
		FROM games g JOIN editions e ON e.game_id = g.id
		LEFT JOIN publications p ON p.edition_id = e.id
		WHERE `+where+` ORDER BY p.published_at DESC, p.id DESC, e.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	var games []*Game
	byID := map[int64]*Game{}
	editions := map[int64]int{}
	for _, row := range rows {
		g := byID[row.game]
		if g == nil {
			g = &Game{ID: row.game, ProfileID: row.profile, Title: row.title, Genres: []string{}, Images: []string{}, Platforms: []string{}}
			byID[row.game] = g
			games = append(games, g)
		}
		i, ok := editions[row.edition]
		if !ok {
			i = len(g.Editions)
			editions[row.edition] = i
			g.Editions = append(g.Editions, Edition{ID: row.edition, Magnets: []string{}, TorrentURLs: []string{}, Missing: []string{}, Sources: []Source{}, Links: []Link{}})
		}
		if row.source.ID == 0 {
			continue
		}
		e, p := &g.Editions[i], row.source.Parsed
		e.Sources = append(e.Sources, row.source)
		fill(&e.Platform, p.Platform)
		fill(&e.Version, p.Version)
		fill(&e.Size, p.Size)
		for _, m := range p.Magnets {
			if !slices.Contains(e.Magnets, m) {
				e.Magnets = append(e.Magnets, m)
			}
		}
		for _, link := range p.TorrentURLs {
			if !slices.Contains(e.TorrentURLs, link) {
				e.TorrentURLs = append(e.TorrentURLs, link)
			}
		}
		fill(&g.Cover, p.Cover)
		fill(&g.Description, p.Description)
		fill(&g.Developer, p.Developer)
		if g.Year == 0 {
			g.Year = p.Year
		}
		if len(g.Genres) == 0 && len(p.Genres) > 0 {
			g.Genres = p.Genres
		}
		for _, img := range p.Images {
			if len(g.Images) < 12 && !slices.Contains(g.Images, img) {
				g.Images = append(g.Images, img)
			}
		}
		if p.Platform != "" && !slices.Contains(g.Platforms, p.Platform) {
			g.Platforms = append(g.Platforms, p.Platform)
		}
		if g.UpdatedAt == nil {
			g.UpdatedAt = row.source.PublishedAt
		}
	}
	for _, g := range games {
		g.Images = slices.DeleteFunc(g.Images, func(u string) bool { return u == g.Cover })
		for i := range g.Editions {
			e := &g.Editions[i]
			// Missing fields are those no source of the edition provides.
			for _, field := range []struct{ name, value string }{
				{"cover", g.Cover}, {"description", g.Description}, {"genre", strings.Join(g.Genres, ",")},
				{"platform", e.Platform}, {"version", e.Version}, {"size", e.Size},
			} {
				if field.value == "" {
					e.Missing = append(e.Missing, field.name)
					g.Incomplete = true
				}
			}
		}
	}
	return games, nil
}

// magnetEditions counts the editions that offer a magnet from a publication,
// which the shortcut to add a torrent needs without opening the page.
func (g *Game) magnetEditions() int {
	n := 0
	for _, e := range g.Editions {
		if len(e.Magnets) > 0 || len(e.TorrentURLs) > 0 {
			n++
		}
	}
	return n
}

func fill(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// snapshot reads pages and links in one transaction, so a concurrent move
// cannot make them disagree.
func (s *Service) snapshot(ctx context.Context, where string, args ...any) ([]*Game, []Link, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	games, err := pages(ctx, tx, where, args...)
	if err != nil {
		return nil, nil, err
	}
	links, err := links(ctx, tx, where, args...)
	return games, links, err
}

// Games lists the pages of a profile, filtered by title.
func (s *Service) Games(ctx context.Context, profileID int64, search string) ([]GameSummary, error) {
	if _, err := s.Profile(ctx, profileID); err != nil {
		return nil, err
	}
	games, links, err := s.snapshot(ctx, "g.profile_id = ?", profileID)
	if err != nil {
		return nil, err
	}
	type torrentCounts struct{ linked, completed int }
	counts := map[int64]torrentCounts{}
	for _, l := range links {
		count := counts[l.GameID]
		count.linked++
		if l.lastSeenComplete() {
			count.completed++
		}
		counts[l.GameID] = count
	}
	out := []GameSummary{}
	needle := content.Fold(search)
	for _, g := range games {
		if needle != "" && !strings.Contains(content.Fold(g.Title), needle) {
			continue
		}
		count := counts[g.ID]
		out = append(out, GameSummary{ID: g.ID, Title: g.Title, Cover: g.Cover, Genres: g.Genres, Platforms: g.Platforms,
			Editions: len(g.Editions), MagnetEditions: g.magnetEditions(), Torrents: count.linked, CompletedTorrents: count.completed,
			Incomplete: g.Incomplete, UpdatedAt: g.UpdatedAt})
	}
	return out, nil
}

// Game returns one page with its editions, sources and stored torrent links.
func (s *Service) Game(ctx context.Context, id int64) (*Game, error) {
	games, links, err := s.snapshot(ctx, "g.id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(games) == 0 {
		return nil, ErrNotFound
	}
	g := games[0]
	for _, l := range links {
		for i := range g.Editions {
			if g.Editions[i].ID == l.EditionID {
				g.Editions[i].Links = append(g.Editions[i].Links, l)
			}
		}
	}
	return g, nil
}

// MoveEdition takes an edition to another page of the same profile, or to a
// new page with gameID 0. Sources and torrent links move with it.
func (s *Service) MoveEdition(ctx context.Context, editionID, gameID int64) (int64, error) {
	s.processing.Lock()
	defer s.processing.Unlock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var from, profile int64
	var siblings int
	err = tx.QueryRowContext(ctx, `SELECT g.id, g.profile_id, (SELECT COUNT(*) FROM editions x WHERE x.game_id = g.id)
		FROM editions e JOIN games g ON g.id = e.game_id WHERE e.id = ?`, editionID).Scan(&from, &profile, &siblings)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	} else if err != nil {
		return 0, err
	}
	switch {
	case gameID == from || (gameID == 0 && siblings == 1):
		return from, nil
	case gameID == 0:
		res, err := tx.ExecContext(ctx, "INSERT INTO games(profile_id, title, match_key) SELECT profile_id, title, match_key FROM games WHERE id = ?", from)
		if err != nil {
			return 0, err
		}
		if gameID, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	default:
		var other int64
		err := tx.QueryRowContext(ctx, "SELECT profile_id FROM games WHERE id = ?", gameID).Scan(&other)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		} else if err != nil {
			return 0, err
		}
		if other != profile {
			return 0, ValidationError("a ficha de destino pertence a outro perfil")
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE editions SET game_id = ? WHERE id = ?", gameID, editionID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM games WHERE id = ? AND NOT EXISTS (SELECT 1 FROM editions WHERE game_id = ?)", from, from); err != nil {
		return 0, err
	}
	return gameID, tx.Commit()
}
