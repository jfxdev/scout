package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/jfxdev/scout/internal/content"
)

type member struct {
	game, edition int64
	parsed        content.Parsed
}

// assignEdition chooses or creates the edition for a new publication.
//
// A title alone never joins two publications. They share a game page only when
// the title matches and the developer or the cover also matches, without any
// disagreement of developer or year. The operator can move editions afterwards.
func assignEdition(ctx context.Context, tx *sql.Tx, profileID int64, p content.Parsed) (int64, error) {
	key := content.MatchKey(p.Title)
	var members []member
	if key != "" {
		var err error
		members, err = query(ctx, tx, func(r *sql.Rows) (member, error) {
			var m member
			var raw string
			err := r.Scan(&m.game, &m.edition, &raw)
			m.parsed = unmarshalParsed(raw)
			return m, err
		}, `SELECT g.id, e.id, p.parsed FROM games g
			JOIN editions e ON e.game_id = g.id
			JOIN publications p ON p.edition_id = e.id
			WHERE g.profile_id = ? AND g.match_key = ? ORDER BY g.id, e.id`, profileID, key)
		if err != nil {
			return 0, err
		}
	}
	game := matchGame(members, p)
	if game != 0 {
		for _, m := range members {
			if m.game == game && sameEdition(m.parsed, p) {
				return m.edition, nil
			}
		}
	} else {
		title := p.Title
		if title == "" {
			title = "Sem título"
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO games(profile_id, title, match_key) VALUES (?, ?, ?)", profileID, title, key)
		if err != nil {
			return 0, err
		}
		if game, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO editions(game_id) VALUES (?)", game)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// matchGame returns the page a publication belongs to, or 0 when none or more
// than one qualifies: in doubt, pages stay separate.
func matchGame(members []member, p content.Parsed) int64 {
	corroborated, conflicting, sameYear := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	var order []int64
	for _, m := range members {
		if !slices.Contains(order, m.game) {
			order = append(order, m.game)
		}
		sameDeveloper := p.Developer != "" && content.Fold(m.parsed.Developer) == content.Fold(p.Developer)
		if sameDeveloper || (p.Cover != "" && m.parsed.Cover == p.Cover) {
			corroborated[m.game] = true
		}
		if (p.Developer != "" && m.parsed.Developer != "" && !sameDeveloper) ||
			(p.Year != 0 && m.parsed.Year != 0 && p.Year != m.parsed.Year) {
			conflicting[m.game] = true
		}
		if m.parsed.Year == p.Year {
			sameYear[m.game] = true
		}
	}
	candidates := slices.DeleteFunc(order, func(id int64) bool { return !corroborated[id] || conflicting[id] })
	if len(candidates) > 1 {
		// Only a page agreeing on the year, known or not, settles the doubt.
		candidates = slices.DeleteFunc(candidates, func(id int64) bool { return !sameYear[id] })
	}
	if len(candidates) != 1 {
		return 0
	}
	return candidates[0]
}

// sameEdition requires version, platform and size in both publications: with
// any of them missing two releases cannot be told apart.
func sameEdition(a, b content.Parsed) bool {
	return b.Version != "" && b.Platform != "" && b.SizeBytes != 0 && a.Version == b.Version &&
		content.Fold(a.Platform) == content.Fold(b.Platform) && a.SizeBytes == b.SizeBytes
}
