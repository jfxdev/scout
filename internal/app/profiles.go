package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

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
	// Clients always see which sources apply, even for an older configuration.
	p.Config.TorrentSources = p.Config.Sources()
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
	if name == "" || utf8.RuneCountInString(name) > 80 {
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
	owner := map[string]string{}
	for field, names := range config.LabelAliases {
		if !slices.Contains(interpreter.Fields(), field) || len(names) > 10 {
			return Profile{}, ValidationError("rótulos alternativos inválidos")
		}
		for _, alias := range names {
			label := content.Fold(alias)
			if other, taken := owner[label]; taken && other != field {
				return Profile{}, ValidationError("um mesmo rótulo não pode indicar dois campos")
			}
			owner[label] = field
		}
	}
	if len(config.TorrentTags) > 10 || utf8.RuneCountInString(config.TorrentCategory) > 100 || utf8.RuneCountInString(config.DefaultPlatform) > 100 {
		return Profile{}, ValidationError("configuração acima do limite")
	}
	for _, tag := range config.TorrentTags {
		if strings.TrimSpace(tag) == "" || strings.Contains(tag, ",") || utf8.RuneCountInString(tag) > 60 {
			return Profile{}, ValidationError("etiqueta inválida")
		}
	}
	// Without the setting every source stays allowed, as before it existed.
	if config.TorrentSources == nil {
		config.TorrentSources = content.TorrentSources()
	}
	var sources []string
	for _, source := range content.TorrentSources() {
		if slices.Contains(config.TorrentSources, source) {
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 {
		return Profile{}, ValidationError("escolha ao menos uma origem de torrent")
	}
	if len(sources) != len(config.TorrentSources) {
		return Profile{}, ValidationError("origem de torrent inválida")
	}
	config.TorrentSources = sources
	raw, err := json.Marshal(config)
	if err != nil {
		return Profile{}, err
	}
	key := content.MatchKey(name)
	if key == "" {
		return Profile{}, ValidationError("o nome precisa ter letras ou números")
	}
	// The response is read inside the transaction: a saved profile is never
	// reported as a failure.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, err
	}
	defer tx.Rollback()
	existing, err := query(ctx, tx, func(r *sql.Rows) (Profile, error) { return scanProfile(r) }, profileColumns)
	if err != nil {
		return Profile{}, err
	}
	slugs := map[string]bool{}
	for _, p := range existing {
		if p.ID != id && content.MatchKey(p.Name) == key {
			return Profile{}, ErrConflict
		}
		slugs[p.Slug] = true
	}
	if id != 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE profiles SET name = ?, config = ? WHERE id = ?", name, string(raw), id); err != nil {
			return Profile{}, err
		}
	} else {
		// A renamed profile keeps its slug, which may be the one derived here.
		base := strings.ReplaceAll(key, " ", "-")
		slug := base
		for n := 2; slugs[slug]; n++ {
			slug = base + "-" + strconv.Itoa(n)
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO profiles(slug, name, kind, config) VALUES (?, ?, ?, ?)", slug, name, kind, string(raw))
		if err != nil {
			return Profile{}, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return Profile{}, err
		}
	}
	saved, err := scanProfile(tx.QueryRowContext(ctx, profileColumns+" WHERE p.id = ?", id))
	if err != nil {
		return Profile{}, err
	}
	return saved, tx.Commit()
}
