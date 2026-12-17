package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jfxdev/scout/internal/content"
	"github.com/jfxdev/scout/internal/freshrss"
)

type Feed struct {
	freshrss.Feed
	ProfileID int64 `json:"profile_id"`
}

func (s *Service) Feeds(ctx context.Context) ([]Feed, error) {
	remote, err := s.Feed.Feeds(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.feedProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Feed, 0, len(remote))
	for _, f := range remote {
		item := Feed{Feed: f}
		if l, ok := links[f.ID]; ok && sameSource(l.url, f.URL) {
			item.ProfileID = l.profileID
		}
		out = append(out, item)
	}
	return out, nil
}

// sameSource guards a stored association: a recreated FreshRSS account reuses
// feed ids. Only differences a redirect of the same feed commonly introduces
// (scheme, "www.", trailing slash) are accepted; after any other change of
// address the operator links the feed again.
func sameSource(stored, current string) bool {
	normalize := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return raw
		}
		port := u.Port()
		if port == "80" || port == "443" {
			port = ""
		}
		return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + ":" + port +
			strings.TrimSuffix(u.EscapedPath(), "/") + "?" + u.RawQuery
	}
	return normalize(stored) == normalize(current)
}

type feedLink struct {
	feedID, profileID int64
	url               string
}

func (s *Service) feedProfiles(ctx context.Context) (map[int64]feedLink, error) {
	links, err := query(ctx, s.DB, func(r *sql.Rows) (feedLink, error) {
		var l feedLink
		return l, r.Scan(&l.feedID, &l.url, &l.profileID)
	}, "SELECT feed_id, feed_url, profile_id FROM feed_profiles")
	out := map[int64]feedLink{}
	for _, l := range links {
		out[l.feedID] = l
	}
	return out, err
}

func validLabel(name string) error {
	if utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "/\n\r") {
		return ValidationError("categoria inválida: até 100 caracteres, sem barra")
	}
	return nil
}

// Subscribe adds a feed in FreshRSS and optionally sets title, category and
// profile. The subscription stays when a later step fails, and the error says so.
func (s *Service) Subscribe(ctx context.Context, address, title, category string, profileID int64) (int64, error) {
	address = strings.TrimSpace(address)
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(address) > 2048 {
		return 0, ValidationError("informe o endereço http(s) do feed")
	}
	title, category = strings.TrimSpace(title), strings.TrimSpace(category)
	if err := validLabel(category); err != nil {
		return 0, err
	}
	if profileID != 0 {
		if _, err := s.Profile(ctx, profileID); err != nil {
			return 0, err
		}
	}
	id, err := s.Feed.Subscribe(ctx, address)
	if err != nil {
		return 0, err
	}
	if title != "" || category != "" {
		var t, c *string
		if title != "" {
			t = &title
		}
		if category != "" {
			c = &category
		}
		if err := s.editFeed(ctx, id, t, c); err != nil {
			return id, err
		}
	}
	// FreshRSS reuses no id while the account lives, but clear a stale link.
	if err := s.unlinkFeed(ctx, id); err != nil {
		return id, err
	}
	if profileID != 0 {
		return id, s.SetFeedProfile(ctx, id, profileID)
	}
	return id, nil
}

func (s *Service) EditFeed(ctx context.Context, id int64, title, category *string) error {
	if title != nil {
		v := strings.TrimSpace(*title)
		if v == "" || utf8.RuneCountInString(v) > 200 {
			return ValidationError("informe um nome de até 200 caracteres")
		}
		title = &v
	}
	if category != nil {
		v := strings.TrimSpace(*category)
		if err := validLabel(v); err != nil {
			return err
		}
		category = &v
	}
	return s.editFeed(ctx, id, title, category)
}

// editFeed applies a change and reads it back: FreshRSS answers success even
// when it ignores a rename or cannot create a category.
func (s *Service) editFeed(ctx context.Context, id int64, title, category *string) error {
	before, err := s.Feed.Feed(ctx, id)
	if err != nil {
		return err
	}
	if err := s.Feed.Edit(ctx, id, title, category); err != nil {
		return err
	}
	after, err := s.Feed.Feed(ctx, id)
	if err != nil {
		return err
	}
	if (title != nil && ignored(*title, before.Title, after.Title)) ||
		(category != nil && ignored(*category, before.Category, after.Category)) {
		return &freshrss.RejectedError{Message: "o FreshRSS não aplicou a alteração de nome ou categoria"}
	}
	return nil
}

// ignored reports a requested change that left the stored value as it was.
// FreshRSS rewrites some characters (escaping, "&" as its fullwidth form), so a
// value that moved counts as applied even if it differs from the request.
func ignored(want, before, after string) bool {
	clean := func(v string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(html.UnescapeString(v), "＆", "&")), " ")
	}
	return before == after && clean(want) != clean(after)
}

// unlinkFeed waits for publication writes in progress, so that none is stored
// after the association is gone.
func (s *Service) unlinkFeed(ctx context.Context, id int64) error {
	s.processing.Lock()
	defer s.processing.Unlock()
	_, err := s.DB.ExecContext(ctx, "DELETE FROM feed_profiles WHERE feed_id = ?", id)
	return err
}

// Unsubscribe removes the subscription. Game pages and torrent links stay.
func (s *Service) Unsubscribe(ctx context.Context, id int64) error {
	if _, err := s.Feed.Feed(ctx, id); err != nil {
		return err
	}
	if err := s.Feed.Unsubscribe(ctx, id); err != nil {
		return err
	}
	return s.unlinkFeed(ctx, id)
}

// SetFeedProfile links a feed to a profile, or unlinks it with profile 0.
// Pages already produced by a previous profile are kept in that profile.
func (s *Service) SetFeedProfile(ctx context.Context, feedID, profileID int64) error {
	if profileID == 0 {
		return s.unlinkFeed(ctx, feedID)
	}
	if _, err := s.Profile(ctx, profileID); err != nil {
		return err
	}
	feed, err := s.Feed.Feed(ctx, feedID)
	if err != nil {
		return err
	}
	s.processing.Lock()
	defer s.processing.Unlock()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO feed_profiles(feed_id, feed_url, profile_id) VALUES (?, ?, ?)
		ON CONFLICT(feed_id) DO UPDATE SET feed_url = excluded.feed_url, profile_id = excluded.profile_id`,
		feedID, feed.URL, profileID)
	return err
}

type FeedItem struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	URL       string          `json:"url"`
	Thumbnail string          `json:"thumbnail"`
	Published *time.Time      `json:"published"`
	Parsed    *content.Parsed `json:"parsed"`
	GameID    int64           `json:"game_id"`
	// EditionID is the edition of the publication. Editions and
	// MagnetEditions describe its page, as in GameSummary.
	EditionID      int64 `json:"edition_id"`
	Editions       int   `json:"editions"`
	MagnetEditions int   `json:"magnet_editions"`
	// PublicationID is the stored record matching this item, which may have
	// been first read from another feed.
	PublicationID int64 `json:"publication_id"`
}

type FeedItems struct {
	Feed         Feed       `json:"feed"`
	Items        []FeedItem `json:"items"`
	Continuation string     `json:"continuation"`
}

// Items lists publications of a feed with the result of their processing.
func (s *Service) Items(ctx context.Context, feedID int64, continuation string) (FeedItems, error) {
	var out FeedItems
	feeds, err := s.Feeds(ctx)
	if err != nil {
		return out, err
	}
	found := false
	for _, f := range feeds {
		if f.ID == feedID {
			out.Feed, found = f, true
		}
	}
	if !found {
		return out, freshrss.ErrFeedNotFound
	}
	items, next, err := s.Feed.Items(ctx, feedID, 30, continuation)
	if err != nil {
		return out, err
	}
	out.Continuation = next
	out.Items = make([]FeedItem, 0, len(items))
	for _, item := range items {
		view := FeedItem{ID: item.ID, Title: item.Title}
		view.URL, _ = content.SafeURL(item.URL, "")
		view.Thumbnail = content.Thumbnail(item.HTML, view.URL)
		view.Published = fromUnix(unix(item.Published))
		if out.Feed.ProfileID != 0 {
			var parsed string
			var game, edition sql.NullInt64
			var publication int64
			err := s.DB.QueryRowContext(ctx, `SELECT p.id, p.parsed, e.game_id, e.id FROM publications p
				LEFT JOIN editions e ON e.id = p.edition_id
				WHERE p.profile_id = ? AND (p.item_id = ? OR (p.url <> '' AND p.url = ? AND p.title = ?))
				ORDER BY p.item_id = ? DESC LIMIT 1`,
				out.Feed.ProfileID, item.ID, view.URL, item.Title, item.ID).Scan(&publication, &parsed, &game, &edition)
			switch {
			case err == nil:
				p := unmarshalParsed(parsed)
				view.Parsed, view.GameID, view.EditionID, view.PublicationID = &p, game.Int64, edition.Int64, publication
			case !errors.Is(err, sql.ErrNoRows):
				return out, err
			}
		}
		out.Items = append(out.Items, view)
	}
	return out, s.countEditions(ctx, out.Items)
}

// countEditions fills what the shortcut to add a torrent needs to know about
// the page of each item.
func (s *Service) countEditions(ctx context.Context, items []FeedItem) error {
	var ids []any
	for _, item := range items {
		if item.GameID != 0 {
			ids = append(ids, item.GameID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	games, err := pages(ctx, s.DB, "g.id IN (?"+strings.Repeat(", ?", len(ids)-1)+")", ids...)
	if err != nil {
		return err
	}
	byID := map[int64]*Game{}
	for _, g := range games {
		byID[g.ID] = g
	}
	for i := range items {
		if g := byID[items[i].GameID]; g != nil {
			items[i].Editions, items[i].MagnetEditions = len(g.Editions), g.magnetEditions()
		}
	}
	return nil
}

// SyncResult counts what a processing run did.
type SyncResult struct {
	Read         int `json:"read"`
	New          int `json:"new"`
	Updated      int `json:"updated"`
	Unrecognized int `json:"unrecognized"`
}

const (
	syncPages = 4
	pageSize  = 50
)

// Sync processes the recent publications of a feed with its profile. It can be
// repeated: publications are recognized and keep their edition and links.
// Nothing here talks to Gardarr.
func (s *Service) Sync(ctx context.Context, feedID int64) (SyncResult, error) {
	var res SyncResult
	feed, err := s.Feed.Feed(ctx, feedID)
	if err != nil {
		return res, err
	}
	unlinked := ValidationError("associe um perfil ao feed antes de processar")
	if _, ok, err := s.feedProfile(ctx, feed); err != nil || !ok {
		if err != nil {
			return res, err
		}
		return res, unlinked
	}
	var items []freshrss.Item
	continuation := ""
	for range syncPages {
		page, next, err := s.Feed.Items(ctx, feedID, pageSize, continuation)
		if err != nil {
			return res, err
		}
		items = append(items, page...)
		if continuation = next; next == "" {
			break
		}
	}
	// The association is read again under the lock: it may have changed while
	// FreshRSS was answering.
	s.processing.Lock()
	defer s.processing.Unlock()
	link, ok, err := s.feedProfile(ctx, feed)
	if err != nil {
		return res, err
	}
	if !ok {
		return res, unlinked
	}
	profile, err := s.Profile(ctx, link)
	if err != nil {
		return res, err
	}
	interpreter, ok := content.Lookup(profile.Kind)
	if !ok {
		return res, ValidationError("tipo de conteúdo desconhecido")
	}
	// Oldest first, so that later publications join what earlier ones created.
	for i := len(items) - 1; i >= 0; i-- {
		if err := s.process(ctx, profile, interpreter, feed, items[i], &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Service) feedProfile(ctx context.Context, feed freshrss.Feed) (int64, bool, error) {
	links, err := s.feedProfiles(ctx)
	if err != nil {
		return 0, false, err
	}
	l, ok := links[feed.ID]
	if !ok || !sameSource(l.url, feed.URL) {
		return 0, false, nil
	}
	return l.profileID, true, nil
}

// SyncAll processes every linked feed. It returns the first error after trying
// all of them.
func (s *Service) SyncAll(ctx context.Context) error {
	feeds, err := s.Feeds(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, f := range feeds {
		if f.ProfileID == 0 {
			continue
		}
		if _, err := s.Sync(ctx, f.ID); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// process records one publication. The identity is the FreshRSS item; the same
// address and title cover a resubscribed feed and a post present in two feeds.
func (s *Service) process(ctx context.Context, profile Profile, interpreter content.Interpreter, feed freshrss.Feed, item freshrss.Item, res *SyncResult) error {
	res.Read++
	address, _ := content.SafeURL(item.URL, "")
	parsed := interpreter.Parse(profile.Config, content.Publication{Title: item.Title, URL: item.URL, HTML: item.HTML})
	raw, err := json.Marshal(parsed)
	if err != nil {
		return err
	}
	if parsed.Status == content.StatusUnrecognized {
		res.Unrecognized++
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var (
		id, owner  int64
		edition    sql.NullInt64
		stored     string
		storedItem string
	)
	err = tx.QueryRowContext(ctx, `SELECT id, edition_id, parsed, item_id, feed_id FROM publications
		WHERE profile_id = ? AND (item_id = ? OR (url <> '' AND url = ? AND title = ?))
		ORDER BY item_id = ? DESC, id LIMIT 1`,
		profile.ID, item.ID, address, item.Title, item.ID).Scan(&id, &edition, &stored, &storedItem, &owner)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if exists && storedItem != item.ID && owner != feed.ID {
		// The same post in another linked feed stays with its first source.
		var linked int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM feed_profiles WHERE feed_id = ? AND profile_id = ?", owner, profile.ID).Scan(&linked); err != nil {
			return err
		}
		if linked > 0 {
			return nil
		}
	}

	if !edition.Valid && recognized(parsed) {
		e, err := assignEdition(ctx, tx, profile.ID, parsed)
		if err != nil {
			return err
		}
		edition = sql.NullInt64{Int64: e, Valid: true}
	}
	args := []any{edition, feed.ID, feed.Title, item.ID, address, item.Title, content.MatchKey(parsed.Title),
		unix(item.Published), time.Now().Unix(), string(raw)}
	if exists {
		_, err = tx.ExecContext(ctx, `UPDATE publications SET edition_id = ?, feed_id = ?, feed_title = ?, item_id = ?,
			url = ?, title = ?, match_key = ?, published_at = ?, processed_at = ?, parsed = ? WHERE id = ?`, append(args, id)...)
		if stored != string(raw) {
			res.Updated++
		}
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO publications(edition_id, feed_id, feed_title, item_id, url, title,
			match_key, published_at, processed_at, parsed, profile_id) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, append(args, profile.ID)...)
		res.New++
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func recognized(p content.Parsed) bool { return p.Status != content.StatusUnrecognized }

// CreatePage makes a game page for a publication that was not recognized, at
// the operator's request.
func (s *Service) CreatePage(ctx context.Context, feedID, publicationID int64) (int64, error) {
	feed, err := s.Feed.Feed(ctx, feedID)
	if err != nil {
		return 0, err
	}
	s.processing.Lock()
	defer s.processing.Unlock()
	profileID, ok, err := s.feedProfile(ctx, feed)
	if err != nil || !ok {
		return 0, errors.Join(err, ErrNotFound)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var game sql.NullInt64
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT e.game_id, p.parsed FROM publications p
		LEFT JOIN editions e ON e.id = p.edition_id WHERE p.profile_id = ? AND p.id = ?`, profileID, publicationID).
		Scan(&game, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	} else if err != nil {
		return 0, err
	}
	if game.Valid {
		return game.Int64, nil
	}
	e, err := assignEdition(ctx, tx, profileID, unmarshalParsed(raw))
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE publications SET edition_id = ? WHERE id = ?", e, publicationID); err != nil {
		return 0, err
	}
	var gameID int64
	if err := tx.QueryRowContext(ctx, "SELECT game_id FROM editions WHERE id = ?", e).Scan(&gameID); err != nil {
		return 0, err
	}
	return gameID, tx.Commit()
}
