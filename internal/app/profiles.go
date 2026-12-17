package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jfxdev/scout/internal/content"
)

type Profile struct {
	ID     int64          `json:"id"`
	Slug   string         `json:"slug"`
	Name   string         `json:"name"`
	Kind   string         `json:"kind"`
	Config content.Config `json:"config"`
	Feeds  int            `json:"feeds"`
	Games  int            `json:"games"`
}

const profileColumns = `SELECT p.id, p.slug, p.name, p.kind, p.config,
  (SELECT COUNT(*) FROM feed_profiles f WHERE f.profile_id = p.id),
  (SELECT COUNT(*) FROM games g WHERE g.profile_id = p.id)
  FROM profiles p`

func scanProfile(r interface{ Scan(...any) error }) (Profile, error) {
	var p Profile
	var config string
	if err := r.Scan(&p.ID, &p.Slug, &p.Name, &p.Kind, &config, &p.Feeds, &p.Games); err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(config), &p.Config)
	return p, nil
}

func (s *Service) Profiles(ctx context.Context) ([]Profile, error) {
	return query(ctx, s.DB, func(r *sql.Rows) (Profile, error) { return scanProfile(r) }, profileColumns+" ORDER BY p.name")
}

func (s *Service) Profile(ctx context.Context, id int64) (Profile, error) {
	p, err := scanProfile(s.DB.QueryRowContext(ctx, profileColumns+" WHERE p.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// SaveProfile creates a profile (id 0) or updates name and configuration. The
// content type of an existing profile does not change.
func (s *Service) SaveProfile(ctx context.Context, id int64, name, kind string, config content.Config) (Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return Profile{}, ValidationError("informe um nome de até 80 caracteres")
	}
	if id != 0 {
		current, err := s.Profile(ctx, id)
		if err != nil {
			return Profile{}, err
		}
		kind = current.Kind
	}
	interpreter, ok := content.Lookup(kind)
	if !ok {
		return Profile{}, ValidationError("tipo de conteúdo desconhecido")
	}
	for field, names := range config.LabelAliases {
		if !slices.Contains(interpreter.Fields(), field) || len(names) > 10 {
			return Profile{}, ValidationError("rótulos alternativos inválidos")
		}
	}
	if len(config.TorrentTags) > 10 || len(config.TorrentCategory) > 100 || len(config.DefaultPlatform) > 100 {
		return Profile{}, ValidationError("configuração acima do limite")
	}
	for _, tag := range config.TorrentTags {
		if strings.TrimSpace(tag) == "" || strings.Contains(tag, ",") || len(tag) > 60 {
			return Profile{}, ValidationError("etiqueta inválida")
		}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return Profile{}, err
	}
	if id != 0 {
		_, err = s.DB.ExecContext(ctx, "UPDATE profiles SET name = ?, config = ? WHERE id = ?", name, string(raw), id)
		if err != nil {
			return Profile{}, err
		}
		return s.Profile(ctx, id)
	}
	slug := strings.ReplaceAll(content.MatchKey(name), " ", "-")
	if slug == "" {
		return Profile{}, ValidationError("o nome precisa ter letras ou números")
	}
	res, err := s.DB.ExecContext(ctx,
		"INSERT INTO profiles(slug, name, kind, config) VALUES (?, ?, ?, ?) ON CONFLICT(slug) DO NOTHING",
		slug, name, kind, string(raw))
	if err != nil {
		return Profile{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Profile{}, ErrConflict
	}
	newID, err := res.LastInsertId()
	if err != nil {
		return Profile{}, err
	}
	return s.Profile(ctx, newID)
}
