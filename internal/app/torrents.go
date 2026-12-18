package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jfxdev/scout/internal/content"
	"github.com/jfxdev/scout/internal/gardarr"
	"github.com/jfxdev/scout/internal/torrentid"
)

// Link states, as observed at the time of the request.
const (
	LinkObserved          = "observed"
	LinkMissing           = "missing"
	LinkWorkerUnavailable = "worker_unavailable"
	LinkWorkerRemoved     = "worker_removed"
	LinkUnknown           = "unknown"
)

const (
	AttemptPending   = "pending"
	AttemptConfirmed = "confirmed"
	AttemptFailed    = "failed"
	AttemptUnknown   = "unknown"
)

// MaxTorrentFile bounds an uploaded .torrent, as Gardarr does.
const MaxTorrentFile = 5 << 20

// Link joins an edition and one torrent instance, identified by worker and
// info-hash. It is only removed or reassigned by the operator.
type Link struct {
	ID         int64      `json:"id"`
	EditionID  int64      `json:"edition_id"`
	GameID     int64      `json:"game_id"`
	GameTitle  string     `json:"game_title"`
	ProfileID  int64      `json:"profile_id"`
	WorkerID   string     `json:"worker_id"`
	WorkerName string     `json:"worker_name"`
	Hash       string     `json:"hash"`
	Name       string     `json:"name"`
	State      string     `json:"state"`
	Progress   float64    `json:"progress"`
	LastSeenAt *time.Time `json:"last_seen_at"`
	Status     string     `json:"status"`
	// OtherWorkers lists workers that hold the same info-hash.
	OtherWorkers []string         `json:"other_workers"`
	Torrent      *gardarr.Torrent `json:"torrent"`
}

func (l Link) lastSeenComplete() bool {
	if l.LastSeenAt == nil || l.Progress != 100 {
		return false
	}
	switch l.State {
	case "UPLOADING", "FORCED_UPLOAD", "STALLED_UPLOAD", "QUEUED_UPLOAD", "PAUSED_UPLOAD", "STOPPED_UPLOAD":
		return true
	default:
		return false
	}
}

func links(ctx context.Context, db querier, where string, args ...any) ([]Link, error) {
	return query(ctx, db, func(r *sql.Rows) (Link, error) {
		l := Link{Status: LinkUnknown, OtherWorkers: []string{}}
		var seen int64
		err := r.Scan(&l.ID, &l.EditionID, &l.GameID, &l.GameTitle, &l.ProfileID, &l.WorkerID, &l.Hash, &l.Name, &l.State, &l.Progress, &seen)
		l.LastSeenAt = fromUnix(seen)
		return l, err
	}, `SELECT l.id, l.edition_id, g.id, g.title, g.profile_id, l.worker_id, l.hash, l.name, l.state, l.progress, l.last_seen_at
		FROM torrent_links l JOIN editions e ON e.id = l.edition_id JOIN games g ON g.id = e.game_id
		WHERE `+where+` ORDER BY l.id`, args...)
}

type Overview struct {
	// Available is false when Gardarr could not be asked: the lists then say
	// nothing about which torrents exist.
	Available   bool              `json:"available"`
	Error       string            `json:"error"`
	Workers     []gardarr.Worker  `json:"workers"`
	Unavailable []string          `json:"unavailable_workers"`
	Torrents    []gardarr.Torrent `json:"torrents"`
	Links       []Link            `json:"links"`
}

// Overview reads workers and torrents and matches them with the stored links.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	out := Overview{Workers: []gardarr.Worker{}, Unavailable: []string{}, Torrents: []gardarr.Torrent{}}
	stored, err := links(ctx, s.DB, "1 = 1")
	if err != nil {
		return out, err
	}
	out.Links = stored
	listing, err := s.Torrents.List(ctx)
	if err != nil {
		out.Error = integrationMessage(err)
		return out, nil
	}
	workers, err := s.Torrents.Workers(ctx)
	if err != nil {
		out.Error = integrationMessage(err)
		return out, nil
	}
	out.Available, out.Workers, out.Torrents = true, workers, listing.Torrents
	for id := range listing.WorkerErrors {
		out.Unavailable = append(out.Unavailable, id)
	}
	names := map[string]string{}
	for _, w := range workers {
		names[w.ID] = w.Name
	}
	now := time.Now().Unix()
	for i := range out.Links {
		l := &out.Links[i]
		name, known := names[l.WorkerID]
		l.WorkerName = name
		for _, t := range listing.Torrents {
			if t.WorkerID != l.WorkerID && strings.EqualFold(t.Hash, l.Hash) {
				l.OtherWorkers = append(l.OtherWorkers, t.WorkerID)
			}
		}
		t, ok := listing.Find(l.WorkerID, l.Hash)
		switch {
		case ok:
			l.Status, l.Torrent, l.Name, l.State, l.Progress = LinkObserved, &t, t.Name, t.State, t.Progress
			l.LastSeenAt = fromUnix(now)
			if _, err := s.DB.ExecContext(ctx, "UPDATE torrent_links SET name = ?, state = ?, progress = ?, last_seen_at = ? WHERE id = ?",
				t.Name, t.State, t.Progress, now, l.ID); err != nil {
				return out, err
			}
		case listing.WorkerErrors[l.WorkerID]:
			l.Status = LinkWorkerUnavailable
		case !known:
			l.Status = LinkWorkerRemoved
		default:
			l.Status = LinkMissing
		}
	}
	return out, nil
}

func integrationMessage(err error) string {
	var rejected *gardarr.RejectedError
	switch {
	case errors.Is(err, gardarr.ErrNotConfigured), errors.Is(err, gardarr.ErrAuth), errors.As(err, &rejected):
		return err.Error()
	default:
		return gardarr.ErrUnavailable.Error()
	}
}

// observe lists torrents and fails when the given worker could not be listed,
// so that "not found" is never concluded from a failure.
func (s *Service) observe(ctx context.Context, workerID string) (gardarr.Listing, error) {
	listing, err := s.Torrents.List(ctx)
	if err != nil {
		return listing, err
	}
	if listing.WorkerErrors[workerID] {
		return listing, gardarr.ErrUnavailable
	}
	return listing, nil
}

func (s *Service) editionExists(ctx context.Context, id int64) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM editions WHERE id = ?", id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) storeLink(ctx context.Context, editionID int64, t gardarr.Torrent) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO torrent_links(edition_id, worker_id, hash, name, state, progress, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(edition_id, worker_id, hash) DO UPDATE SET name = excluded.name, state = excluded.state,
		progress = excluded.progress, last_seen_at = excluded.last_seen_at`,
		editionID, t.WorkerID, strings.ToLower(t.Hash), t.Name, t.State, t.Progress, time.Now().Unix())
	return err
}

// LinkExisting links a torrent that is already on a worker.
func (s *Service) LinkExisting(ctx context.Context, editionID int64, workerID, hash string) error {
	hash, ok := torrentid.NormalizeHash(hash)
	if !ok || workerID == "" {
		return ValidationError("escolha um torrent")
	}
	if err := s.editionExists(ctx, editionID); err != nil {
		return err
	}
	listing, err := s.observe(ctx, workerID)
	if err != nil {
		return err
	}
	t, ok := listing.Find(workerID, hash)
	if !ok {
		return ValidationError("torrent não encontrado neste worker")
	}
	return s.storeLink(ctx, editionID, t)
}

// Reassign points a link to another instance that is currently observed.
func (s *Service) Reassign(ctx context.Context, linkID int64, workerID, hash string) error {
	hash, ok := torrentid.NormalizeHash(hash)
	if !ok || workerID == "" {
		return ValidationError("escolha um torrent")
	}
	listing, err := s.observe(ctx, workerID)
	if err != nil {
		return err
	}
	t, ok := listing.Find(workerID, hash)
	if !ok {
		return ValidationError("torrent não encontrado neste worker")
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE OR IGNORE torrent_links SET worker_id = ?, hash = ?, name = ?, state = ?, progress = ?, last_seen_at = ?
		WHERE id = ?`, workerID, hash, t.Name, t.State, t.Progress, time.Now().Unix(), linkID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM torrent_links WHERE id = ?", linkID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		return ErrConflict
	}
	return nil
}

// Unlink forgets a link. The torrent and its data are not touched.
func (s *Service) Unlink(ctx context.Context, linkID int64) error {
	res, err := s.DB.ExecContext(ctx, "DELETE FROM torrent_links WHERE id = ?", linkID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddRequest is an explicit request to add a torrent for an edition.
type AddRequest struct {
	// RequestID identifies the operator's intent across retries.
	RequestID  string
	EditionID  int64
	WorkerID   string
	Magnet     string
	TorrentURL string
	FileName   string
	File       []byte
	Category   string
	Tags       []string
}

type Attempt struct {
	RequestID string `json:"request_id"`
	EditionID int64  `json:"edition_id"`
	WorkerID  string `json:"worker_id"`
	Status    string `json:"status"`
	Message   string `json:"message"`
	// AlreadyPresent is true when the worker had the torrent before.
	AlreadyPresent bool `json:"already_present"`
	hashes         []string
}

func (s *Service) attempt(ctx context.Context, requestID string) (Attempt, error) {
	a := Attempt{RequestID: requestID}
	var hashes string
	err := s.DB.QueryRowContext(ctx, "SELECT edition_id, worker_id, hashes, status, message FROM add_attempts WHERE request_id = ?", requestID).
		Scan(&a.EditionID, &a.WorkerID, &hashes, &a.Status, &a.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal([]byte(hashes), &a.hashes)
}

// Attempts returns the additions of a page still without a confirmed outcome.
func (s *Service) Attempts(ctx context.Context, gameID int64) ([]Attempt, error) {
	return query(ctx, s.DB, func(r *sql.Rows) (Attempt, error) {
		var a Attempt
		return a, r.Scan(&a.RequestID, &a.EditionID, &a.WorkerID, &a.Status, &a.Message)
	}, `SELECT a.request_id, a.edition_id, a.worker_id, a.status, a.message FROM add_attempts a
		JOIN editions e ON e.id = a.edition_id WHERE e.game_id = ? AND a.status = ? ORDER BY a.created_at`, gameID, AttemptUnknown)
}

func (s *Service) finish(ctx context.Context, a *Attempt, status, message string) error {
	if _, err := s.DB.ExecContext(ctx, "UPDATE add_attempts SET status = ?, message = ? WHERE request_id = ?", status, message, a.RequestID); err != nil {
		return err
	}
	a.Status, a.Message = status, message
	return nil
}

// confirm links the torrent when the worker is observed to hold it.
func (s *Service) confirm(ctx context.Context, a *Attempt, listing gardarr.Listing) (bool, error) {
	t, ok := listing.Find(a.WorkerID, a.hashes...)
	if !ok {
		return false, nil
	}
	if err := s.storeLink(ctx, a.EditionID, t); err != nil {
		return false, err
	}
	return true, s.finish(ctx, a, AttemptConfirmed, "")
}

const uncertain = "O resultado não pôde ser confirmado. Verifique novamente antes de repetir."

// Add sends a torrent to a worker at most once per request. The info-hash is
// computed here, so the outcome can be checked after a lost response.
func (s *Service) Add(ctx context.Context, r AddRequest) (Attempt, error) {
	var a Attempt
	if len(r.RequestID) < 8 || len(r.RequestID) > 80 {
		return a, ValidationError("identificador da solicitação inválido")
	}
	if r.WorkerID == "" {
		return a, ValidationError("escolha um worker")
	}
	if r.TorrentURL != "" {
		if r.Magnet != "" || len(r.File) > 0 {
			return a, ValidationError("informe apenas uma origem")
		}
		if err := s.checkSource(ctx, r.EditionID, r.TorrentURL); err != nil {
			return a, err
		}
		data, err := fetchTorrent(ctx, r.TorrentURL)
		if err != nil {
			return a, ValidationError("não foi possível ler o arquivo da publicação: " + err.Error())
		}
		r.File, r.FileName = data, "publicacao.torrent"
	} else {
		if err := s.checkSource(ctx, r.EditionID, r.Magnet); err != nil {
			return a, err
		}
	}
	var hashes []string
	var err error
	switch {
	case r.Magnet != "" && len(r.File) == 0:
		r.Magnet = strings.TrimSpace(r.Magnet)
		if len(r.Magnet) > 8192 {
			return a, ValidationError("link magnet longo demais")
		}
		hashes, err = torrentid.Magnet(r.Magnet)
	case r.Magnet == "" && len(r.File) > 0:
		if len(r.File) > MaxTorrentFile || !strings.EqualFold(filepath.Ext(r.FileName), ".torrent") {
			return a, ValidationError("envie um arquivo .torrent de até 5 MB")
		}
		hashes, err = torrentid.File(r.File)
	default:
		return a, ValidationError("informe um link magnet ou um arquivo .torrent")
	}
	if err != nil {
		return a, ValidationError(err.Error())
	}
	// A request must reach a definite record even if the browser gives up.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	s.adding.Lock()
	defer s.adding.Unlock()

	previous, err := s.attempt(ctx, r.RequestID)
	switch {
	case err == nil:
		if previous.EditionID != r.EditionID || previous.WorkerID != r.WorkerID || previous.hashes[0] != hashes[0] {
			return a, ErrConflict
		}
		// Additions are serialized, so a pending record was abandoned by an
		// earlier failure and its outcome is unknown.
		if previous.Status == AttemptPending {
			if err := s.finish(ctx, &previous, AttemptUnknown, uncertain); err != nil {
				return a, err
			}
		}
		if previous.Status == AttemptUnknown {
			return s.reconcile(ctx, previous)
		}
		return previous, nil
	case !errors.Is(err, ErrNotFound):
		return a, err
	}
	if err := s.editionExists(ctx, r.EditionID); err != nil {
		return a, err
	}
	// Without a reliable listing nothing is sent.
	listing, err := s.observe(ctx, r.WorkerID)
	if err != nil {
		return a, err
	}

	a = Attempt{RequestID: r.RequestID, EditionID: r.EditionID, WorkerID: r.WorkerID, Status: AttemptPending, hashes: hashes}
	raw, err := json.Marshal(hashes)
	if err != nil {
		return a, err
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO add_attempts(request_id, edition_id, worker_id, hashes, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, a.RequestID, a.EditionID, a.WorkerID, string(raw), a.Status, time.Now().Unix()); err != nil {
		return a, err
	}
	// Whatever fails from here on, the record must not stay pending.
	defer func() {
		if a.Status == AttemptPending {
			// Best effort: a retry settles it if the database is still failing.
			_, _ = s.DB.ExecContext(ctx, "UPDATE add_attempts SET status = ?, message = ? WHERE request_id = ? AND status = ?",
				AttemptUnknown, uncertain, r.RequestID, AttemptPending)
		}
	}()
	if ok, err := s.confirm(ctx, &a, listing); err != nil || ok {
		a.AlreadyPresent = ok
		return a, err
	}

	options := gardarr.AddOptions{Category: s.addCategory(ctx, r.Category, r.WorkerID, listing), Tags: r.Tags}
	if r.Magnet != "" {
		err = s.Torrents.AddMagnet(ctx, r.WorkerID, r.Magnet, options)
	} else {
		err = s.Torrents.AddFile(ctx, r.WorkerID, filepath.Base(r.FileName), r.File, options)
	}
	var rejected *gardarr.RejectedError
	if errors.As(err, &rejected) || errors.Is(err, gardarr.ErrAuth) || errors.Is(err, gardarr.ErrNotConfigured) {
		return a, s.finish(ctx, &a, AttemptFailed, err.Error())
	}
	// Success or lost response: only the listing says what happened.
	listing, listErr := s.observe(ctx, r.WorkerID)
	if listErr == nil {
		if ok, err := s.confirm(ctx, &a, listing); err != nil || ok {
			return a, err
		}
	}
	return a, s.finish(ctx, &a, AttemptUnknown, uncertain)
}

// checkSource only accepts publication links stored for this edition, or a
// personal file when enabled. An empty link denotes a personal file.
func (s *Service) checkSource(ctx context.Context, editionID int64, magnet string) error {
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT p.config FROM editions e JOIN games g ON g.id = e.game_id
		JOIN profiles p ON p.id = g.profile_id WHERE e.id = ?`, editionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var config content.Config
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return fmt.Errorf("profile configuration: %w", err)
	}
	if magnet == "" {
		if !config.Allows(content.SourceFile) {
			return ValidationError("este perfil não aceita arquivo .torrent pessoal")
		}
		return nil
	}
	if !config.Allows(content.SourcePublication) {
		return ValidationError("este perfil não aceita links da publicação")
	}
	parsed, err := query(ctx, s.DB, func(r *sql.Rows) (string, error) {
		var v string
		return v, r.Scan(&v)
	}, "SELECT parsed FROM publications WHERE edition_id = ?", editionID)
	if err != nil {
		return err
	}
	for _, p := range parsed {
		parsed := unmarshalParsed(p)
		if slices.Contains(parsed.Magnets, magnet) || slices.Contains(parsed.TorrentURLs, magnet) {
			return nil
		}
	}
	return ValidationError("o link não está nas publicações desta edição")
}

// Reconcile checks an uncertain addition again. It never sends anything.
func (s *Service) Reconcile(ctx context.Context, requestID string) (Attempt, error) {
	s.adding.Lock()
	defer s.adding.Unlock()
	a, err := s.attempt(ctx, requestID)
	if err != nil {
		return a, err
	}
	if a.Status != AttemptUnknown {
		return a, nil
	}
	return s.reconcile(ctx, a)
}

func (s *Service) reconcile(ctx context.Context, a Attempt) (Attempt, error) {
	listing, err := s.observe(ctx, a.WorkerID)
	if err != nil {
		return a, err
	}
	if ok, err := s.confirm(ctx, &a, listing); err != nil || ok {
		return a, err
	}
	a.Message = "O worker ainda não mostra este torrent. É possível adicioná-lo novamente; o Gardarr não duplica."
	return a, nil
}

// DismissAttempt stops showing an uncertain addition.
func (s *Service) DismissAttempt(ctx context.Context, requestID string) error {
	res, err := s.DB.ExecContext(ctx, "UPDATE add_attempts SET status = ? WHERE request_id = ? AND status = ?", AttemptFailed, requestID, AttemptUnknown)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPaused pauses or resumes one torrent instance.
func (s *Service) SetPaused(ctx context.Context, workerID, hash string, paused bool) error {
	hash, ok := torrentid.NormalizeHash(hash)
	if !ok {
		return ValidationError("torrent inválido")
	}
	listing, err := s.observe(ctx, workerID)
	if err != nil {
		return err
	}
	if _, found := listing.Find(workerID, hash); !found {
		return ErrNotFound
	}
	if paused {
		return s.Torrents.Pause(ctx, workerID, hash)
	}
	return s.Torrents.Resume(ctx, workerID, hash)
}
