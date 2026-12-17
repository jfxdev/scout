// Package api serves the Scout HTTP API and the web interface on one origin.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/jfxdev/scout/internal/app"
	"github.com/jfxdev/scout/internal/auth"
	"github.com/jfxdev/scout/internal/config"
	"github.com/jfxdev/scout/internal/content"
	"github.com/jfxdev/scout/internal/freshrss"
	"github.com/jfxdev/scout/internal/gardarr"
)

const (
	maxJSON   = 64 << 10
	maxUpload = app.MaxTorrentFile + 64<<10
)

type server struct {
	cfg  config.Config
	app  *app.Service
	auth *auth.Auth
}

// handler answers with a value to encode, or an error.
type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// New builds the HTTP handler. Every /api route outside /api/auth requires a
// session, and every write also a CSRF token and a same-origin request.
func New(cfg config.Config, service *app.Service, authn *auth.Auth, static fs.FS) http.Handler {
	s := &server{cfg: cfg, app: service, auth: authn}
	private := http.NewServeMux()
	route := func(pattern string, h handler) { private.Handle(pattern, respond(h)) }

	route("GET /api/status", s.status)
	route("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.auth.Logout(w, r)
	})

	route("GET /api/feeds", s.listFeeds)
	route("POST /api/feeds", s.subscribe)
	route("PATCH /api/feeds/{feed}", s.editFeed)
	route("DELETE /api/feeds/{feed}", s.unsubscribe)
	route("PUT /api/feeds/{feed}/profile", s.setFeedProfile)
	route("GET /api/feeds/{feed}/items", s.feedItems)
	route("POST /api/feeds/{feed}/process", s.processFeed)
	route("POST /api/feeds/{feed}/pages", s.createPage)

	route("GET /api/profiles", s.listProfiles)
	route("POST /api/profiles", s.saveProfile)
	route("PATCH /api/profiles/{profile}", s.saveProfile)
	route("GET /api/profiles/{profile}/games", s.listGames)
	route("GET /api/interpreters", s.interpreters)

	route("GET /api/games/{game}", s.game)
	route("POST /api/editions/{edition}/move", s.moveEdition)
	route("POST /api/editions/{edition}/links", s.linkTorrent)
	route("POST /api/editions/{edition}/torrents", s.addTorrent)
	route("PATCH /api/links/{link}", s.reassign)
	route("DELETE /api/links/{link}", s.unlink)
	route("POST /api/attempts/{attempt}/check", s.checkAttempt)
	route("DELETE /api/attempts/{attempt}", s.dismissAttempt)

	route("GET /api/torrents", s.torrents)
	route("POST /api/torrents/{worker}/{hash}/pause", s.pause(true))
	route("POST /api/torrents/{worker}/{hash}/resume", s.pause(false))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	// Readiness covers Scout itself: an integration outage must not restart it.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.app.DB.PingContext(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ready\n")
	})
	mux.Handle("GET /api/auth/session", respond(s.session))
	mux.Handle("POST /api/auth/login", respond(s.login))
	mux.HandleFunc("GET /api/auth/oidc/start", s.oidcStart)
	mux.HandleFunc("GET /api/auth/oidc/callback", s.oidcCallback)
	mux.Handle("/api/", s.protect(private))
	mux.Handle("/", spa(static))
	return headers(mux)
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https: http:; "+
			"style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := s.auth.Session(r.Context(), r)
		if err != nil {
			fail(w, r, err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !s.auth.SameOrigin(r) || !auth.ValidCSRF(r, session) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "requisição recusada: recarregue a página"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// spa serves the built interface, falling back to index.html for its routes.
func spa(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(static, name); name != "" && err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(static, "index.html")
		if err != nil {
			http.Error(w, "interface não instalada", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	})
}

func respond(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := h(w, r)
		switch {
		case err != nil:
			fail(w, r, err)
		case v == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeJSON(w, http.StatusOK, v)
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail maps an error to a status. Unexpected errors are logged, not returned.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		invalid  app.ValidationError
		feedNo   *freshrss.RejectedError
		torrents *gardarr.RejectedError
		tooLarge *http.MaxBytesError
		status   = http.StatusInternalServerError
		code     = "internal"
		message  = err.Error()
	)
	switch {
	case errors.Is(err, auth.ErrNoSession):
		status, code = http.StatusUnauthorized, "no_session"
	case errors.Is(err, auth.ErrCredentials):
		status, code = http.StatusUnauthorized, "credentials"
	case errors.Is(err, auth.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, auth.ErrThrottled):
		status, code = http.StatusTooManyRequests, "throttled"
	case errors.As(err, &tooLarge):
		status, code, message = http.StatusRequestEntityTooLarge, "too_large", "conteúdo acima do limite"
	case errors.As(err, &invalid):
		status, code = http.StatusBadRequest, "invalid"
	case errors.Is(err, app.ErrNotFound), errors.Is(err, freshrss.ErrFeedNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, app.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.As(err, &feedNo):
		status, code = http.StatusUnprocessableEntity, "freshrss_rejected"
	case errors.As(err, &torrents):
		status, code = http.StatusUnprocessableEntity, "gardarr_rejected"
	case errors.Is(err, freshrss.ErrNotConfigured), errors.Is(err, freshrss.ErrAuth), errors.Is(err, freshrss.ErrUnavailable):
		status, code = http.StatusServiceUnavailable, "freshrss_unavailable"
	case errors.Is(err, gardarr.ErrNotConfigured), errors.Is(err, gardarr.ErrAuth), errors.Is(err, gardarr.ErrUnavailable):
		status, code = http.StatusServiceUnavailable, "gardarr_unavailable"
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		message = "erro interno"
	}
	writeJSON(w, status, map[string]string{"error": message, "code": code})
}

// decode reads a JSON body. Requiring the media type keeps plain HTML forms out.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return app.ValidationError("envie JSON")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSON)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return app.ValidationError("corpo inválido")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, app.ErrNotFound
	}
	return id, nil
}

func (s *server) client(r *http.Request) string {
	if s.cfg.TrustProxy {
		// The proxy appends the address it saw; earlier entries are untrusted.
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *server) session(w http.ResponseWriter, r *http.Request) (any, error) {
	out := map[string]any{"mode": s.cfg.AuthMode, "authenticated": false}
	session, err := s.auth.Session(r.Context(), r)
	switch {
	case err == nil:
		out["authenticated"], out["csrf"] = true, session.CSRF
	case !errors.Is(err, auth.ErrNoSession):
		return nil, err
	}
	return out, nil
}

func (s *server) login(w http.ResponseWriter, r *http.Request) (any, error) {
	if !s.auth.SameOrigin(r) {
		return nil, auth.ErrForbidden
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	session, err := s.auth.Password(w, r, s.client(r), body.Password)
	if err != nil {
		return nil, err
	}
	return map[string]any{"mode": s.cfg.AuthMode, "authenticated": true, "csrf": session.CSRF}, nil
}

func (s *server) oidcStart(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthMode != config.AuthOIDC {
		http.NotFound(w, r)
		return
	}
	if err := s.auth.StartOIDC(w, r); err != nil {
		slog.Error("OIDC start failed", "error", err)
		http.Redirect(w, r, "/?login=unavailable", http.StatusFound)
	}
}

func (s *server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthMode != config.AuthOIDC {
		http.NotFound(w, r)
		return
	}
	err := s.auth.FinishOIDC(w, r)
	switch {
	case err == nil:
		http.Redirect(w, r, "/", http.StatusFound)
	case errors.Is(err, auth.ErrForbidden):
		http.Redirect(w, r, "/?login=forbidden", http.StatusFound)
	default:
		slog.Warn("OIDC login failed", "error", err)
		http.Redirect(w, r, "/?login=failed", http.StatusFound)
	}
}

type integration struct {
	Configured bool   `json:"configured"`
	Available  bool   `json:"available"`
	Error      string `json:"error"`
}

func probe(configured bool, ping func() error) integration {
	out := integration{Configured: configured}
	if !configured {
		return out
	}
	if err := ping(); err != nil {
		out.Error = err.Error()
	} else {
		out.Available = true
	}
	return out
}

func (s *server) status(_ http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]integration{
		"freshrss": probe(s.cfg.FreshRSSConfigured(), func() error { return s.app.Feed.Ping(r.Context()) }),
		"gardarr": probe(s.cfg.GardarrConfigured(), func() error {
			_, err := s.app.Torrents.Workers(r.Context())
			return err
		}),
	}, nil
}

func (s *server) listFeeds(_ http.ResponseWriter, r *http.Request) (any, error) {
	feeds, err := s.app.Feeds(r.Context())
	if err != nil {
		return nil, err
	}
	categories, err := s.app.Feed.Categories(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"feeds": feeds, "categories": categories}, nil
}

func (s *server) subscribe(w http.ResponseWriter, r *http.Request) (any, error) {
	var body struct {
		URL       string `json:"url"`
		Title     string `json:"title"`
		Category  string `json:"category"`
		ProfileID int64  `json:"profile_id"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	id, err := s.app.Subscribe(r.Context(), body.URL, body.Title, body.Category, body.ProfileID)
	if err != nil {
		if id != 0 {
			return nil, app.ValidationError("o feed foi cadastrado, mas a configuração não foi concluída: " + err.Error())
		}
		return nil, err
	}
	return map[string]int64{"id": id}, nil
}

func (s *server) editFeed(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	var body struct {
		Title    *string `json:"title"`
		Category *string `json:"category"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	return nil, s.app.EditFeed(r.Context(), id, body.Title, body.Category)
}

func (s *server) unsubscribe(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	return nil, s.app.Unsubscribe(r.Context(), id)
}

func (s *server) setFeedProfile(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	var body struct {
		ProfileID int64 `json:"profile_id"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	return nil, s.app.SetFeedProfile(r.Context(), id, body.ProfileID)
}

func (s *server) feedItems(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	continuation := r.URL.Query().Get("continuation")
	if len(continuation) > 40 || strings.Trim(continuation, "0123456789") != "" {
		return nil, app.ValidationError("paginação inválida")
	}
	return s.app.Items(r.Context(), id, continuation)
}

func (s *server) processFeed(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	return s.app.Sync(r.Context(), id)
}

func (s *server) createPage(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "feed")
	if err != nil {
		return nil, err
	}
	var body struct {
		PublicationID int64 `json:"publication_id"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	game, err := s.app.CreatePage(r.Context(), id, body.PublicationID)
	if err != nil {
		return nil, err
	}
	return map[string]int64{"game_id": game}, nil
}

func (s *server) listProfiles(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.app.Profiles(r.Context())
}

func (s *server) saveProfile(w http.ResponseWriter, r *http.Request) (any, error) {
	var id int64
	if r.PathValue("profile") != "" {
		var err error
		if id, err = pathID(r, "profile"); err != nil {
			return nil, err
		}
	}
	var body struct {
		Name   string         `json:"name"`
		Kind   string         `json:"kind"`
		Config content.Config `json:"config"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	return s.app.SaveProfile(r.Context(), id, body.Name, body.Kind, body.Config)
}

func (s *server) interpreters(http.ResponseWriter, *http.Request) (any, error) {
	out := []map[string]any{}
	for _, i := range content.Interpreters() {
		out = append(out, map[string]any{"kind": i.Kind(), "label": i.Label(), "fields": i.Fields()})
	}
	return out, nil
}

func (s *server) listGames(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "profile")
	if err != nil {
		return nil, err
	}
	return s.app.Games(r.Context(), id, r.URL.Query().Get("q"))
}

func (s *server) game(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "game")
	if err != nil {
		return nil, err
	}
	game, err := s.app.Game(r.Context(), id)
	if err != nil {
		return nil, err
	}
	attempts, err := s.app.Attempts(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"game": game, "attempts": attempts}, nil
}

func (s *server) moveEdition(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "edition")
	if err != nil {
		return nil, err
	}
	var body struct {
		GameID int64 `json:"game_id"`
	}
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	game, err := s.app.MoveEdition(r.Context(), id, body.GameID)
	if err != nil {
		return nil, err
	}
	return map[string]int64{"game_id": game}, nil
}

type instance struct {
	WorkerID string `json:"worker_id"`
	Hash     string `json:"hash"`
}

func (s *server) linkTorrent(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "edition")
	if err != nil {
		return nil, err
	}
	var body instance
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	return nil, s.app.LinkExisting(r.Context(), id, body.WorkerID, body.Hash)
}

func (s *server) reassign(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "link")
	if err != nil {
		return nil, err
	}
	var body instance
	if err := decode(w, r, &body); err != nil {
		return nil, err
	}
	return nil, s.app.Reassign(r.Context(), id, body.WorkerID, body.Hash)
}

func (s *server) unlink(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "link")
	if err != nil {
		return nil, err
	}
	return nil, s.app.Unlink(r.Context(), id)
}

// addTorrent takes a multipart form, with either magnet_uri or a torrent file.
func (s *server) addTorrent(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "edition")
	if err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, app.ValidationError("formulário inválido")
	}
	defer r.MultipartForm.RemoveAll()
	request := app.AddRequest{
		RequestID: r.FormValue("request_id"), EditionID: id, WorkerID: r.FormValue("worker_id"),
		Magnet: r.FormValue("magnet_uri"), TorrentURL: r.FormValue("torrent_url"), Category: strings.TrimSpace(r.FormValue("category")), Tags: []string{},
	}
	for _, tag := range strings.Split(r.FormValue("tags"), ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			request.Tags = append(request.Tags, tag)
		}
	}
	file, header, err := r.FormFile("torrent")
	switch {
	case err == nil:
		defer file.Close()
		request.FileName = header.Filename
		if request.File, err = io.ReadAll(io.LimitReader(file, app.MaxTorrentFile+1)); err != nil {
			return nil, err
		}
	case !errors.Is(err, http.ErrMissingFile):
		return nil, app.ValidationError("arquivo inválido")
	}
	return s.app.Add(r.Context(), request)
}

func (s *server) checkAttempt(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.app.Reconcile(r.Context(), r.PathValue("attempt"))
}

func (s *server) dismissAttempt(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, s.app.DismissAttempt(r.Context(), r.PathValue("attempt"))
}

func (s *server) torrents(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.app.Overview(r.Context())
}

func (s *server) pause(paused bool) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.app.SetPaused(r.Context(), r.PathValue("worker"), r.PathValue("hash"), paused)
	}
}

// Static returns the file system of the built interface.
func Static(dir string) fs.FS { return os.DirFS(dir) }
