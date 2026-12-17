package app

import (
	"database/sql"
	"sync"

	"github.com/jfxdev/scout/internal/freshrss"
	"github.com/jfxdev/scout/internal/gardarr"
)

type Service struct {
	DB   *sql.DB
	Feed *freshrss.Client
	// Torrents is never nil; an unconfigured client answers ErrNotConfigured.
	Torrents *gardarr.Client

	// processing serializes publication processing and grouping decisions.
	processing sync.Mutex
	// adding serializes torrent additions, so that a repeated request cannot
	// overtake the one still in flight.
	adding sync.Mutex
}
