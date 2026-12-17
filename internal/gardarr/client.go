// Package gardarr talks to the Gardarr REST API with a personal API token.
// Contract checked against Gardarr v1.3.1.
package gardarr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrNotConfigured = errors.New("Gardarr não configurado")
	// ErrUnavailable means the outcome is unknown: the request may or may not
	// have been applied.
	ErrUnavailable = errors.New("Gardarr indisponível")
	ErrAuth        = errors.New("Gardarr recusou o token configurado")
)

// RejectedError is a definitive refusal: nothing was applied.
type RejectedError struct{ Status int }

func (e *RejectedError) Error() string {
	return fmt.Sprintf("Gardarr recusou a operação (status %d)", e.Status)
}

const maxBody = 50 << 20

type Worker struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type Torrent struct {
	WorkerID      string   `json:"worker_id"`
	Hash          string   `json:"hash"`
	Name          string   `json:"name"`
	State         string   `json:"state"`
	Progress      float64  `json:"progress"`
	Size          int64    `json:"size"`
	Category      string   `json:"category"`
	Tags          []string `json:"tags"`
	DownloadSpeed int64    `json:"download_speed"`
	UploadSpeed   int64    `json:"upload_speed"`
}

type wireTorrent struct {
	WorkerID string   `json:"worker_id"`
	Hash     string   `json:"hash"`
	Name     string   `json:"name"`
	State    string   `json:"state"`
	Progress float64  `json:"progress"`
	Size     int64    `json:"size"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Network  struct {
		Download struct {
			Speed int64 `json:"speed"`
		} `json:"download"`
		Upload struct {
			Speed int64 `json:"speed"`
		} `json:"upload"`
	} `json:"network"`
}

func (w wireTorrent) torrent() Torrent {
	tags := w.Tags
	if tags == nil {
		tags = []string{}
	}
	return Torrent{
		WorkerID: w.WorkerID, Hash: strings.ToLower(w.Hash), Name: w.Name, State: w.State,
		Progress: w.Progress, Size: w.Size, Category: w.Category, Tags: tags,
		DownloadSpeed: w.Network.Download.Speed, UploadSpeed: w.Network.Upload.Speed,
	}
}

// Listing is the torrents of every worker. WorkerErrors holds the ids of the
// workers that could not be listed: absence there says nothing about torrents.
type Listing struct {
	Torrents     []Torrent
	WorkerErrors map[string]bool
}

// Find returns the torrent with one of the given info-hashes on a worker.
func (l Listing) Find(workerID string, hashes ...string) (Torrent, bool) {
	for _, t := range l.Torrents {
		if t.WorkerID != workerID {
			continue
		}
		for _, h := range hashes {
			if strings.EqualFold(t.Hash, h) {
				return t, true
			}
		}
	}
	return Torrent{}, false
}

// Category is an entry of Gardarr's category registry, which is global rather
// than per worker. When a torrent is added, Gardarr hands the category name to
// the worker's qBittorrent as given, and qBittorrent tells "Games" and "games"
// apart: an unknown spelling becomes a new category there.
type Category struct {
	Name        string `json:"name"`
	ReleaseType string `json:"release_type"`
}

type AddOptions struct {
	Category string
	Tags     []string
}

type Client struct {
	base, token string
	read, add   *http.Client
}

// New returns a client for the Gardarr instance at base.
func New(base, token string) *Client {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		base: strings.TrimRight(base, "/"), token: token,
		read: &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect},
		add:  &http.Client{Timeout: 45 * time.Second, CheckRedirect: noRedirect},
	}
}

func (c *Client) do(ctx context.Context, client *http.Client, method, path, contentType string, body []byte, out any) error {
	if c == nil || c.base == "" || c.token == "" {
		return ErrNotConfigured
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		return ErrUnavailable
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrAuth
	case res.StatusCode == http.StatusRequestTimeout || res.StatusCode == http.StatusTooManyRequests:
		return ErrUnavailable
	case res.StatusCode >= 400 && res.StatusCode < 500:
		return &RejectedError{Status: res.StatusCode}
	case res.StatusCode < 200 || res.StatusCode >= 300:
		return ErrUnavailable
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return ErrUnavailable
		}
	}
	return nil
}

func (c *Client) Workers(ctx context.Context) ([]Worker, error) {
	var res []struct {
		UUID   string `json:"uuid"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := c.do(ctx, c.read, http.MethodGet, "/v1/workers/", "", nil, &res); err != nil {
		return nil, err
	}
	out := make([]Worker, 0, len(res))
	for _, w := range res {
		out = append(out, Worker{ID: w.UUID, Name: w.Name, Status: w.Status})
	}
	return out, nil
}

func (c *Client) List(ctx context.Context) (Listing, error) {
	var res struct {
		Tasks  []wireTorrent     `json:"tasks"`
		Errors map[string]string `json:"errors"`
	}
	if err := c.do(ctx, c.read, http.MethodGet, "/v1/workers/tasks", "", nil, &res); err != nil {
		return Listing{}, err
	}
	l := Listing{Torrents: make([]Torrent, 0, len(res.Tasks)), WorkerErrors: map[string]bool{}}
	for _, t := range res.Tasks {
		l.Torrents = append(l.Torrents, t.torrent())
	}
	for id := range res.Errors {
		l.WorkerErrors[id] = true
	}
	return l, nil
}

// Categories lists the categories registered in Gardarr.
func (c *Client) Categories(ctx context.Context) ([]Category, error) {
	var res []Category
	if err := c.do(ctx, c.read, http.MethodGet, "/v1/categories", "", nil, &res); err != nil {
		return nil, err
	}
	return res, nil
}

// AddMagnet asks a worker to add a magnet link. Gardarr returns the existing
// torrent when the info-hash is already there.
func (c *Client) AddMagnet(ctx context.Context, workerID, magnet string, o AddOptions) error {
	body, err := json.Marshal(map[string]any{"magnet_uri": magnet, "category": o.Category, "tags": o.Tags})
	if err != nil {
		return err
	}
	return c.do(ctx, c.add, http.MethodPost, "/v1/worker/"+url.PathEscape(workerID)+"/task", "application/json", body, nil)
}

// AddFile asks a worker to add a .torrent file.
func (c *Client) AddFile(ctx context.Context, workerID, name string, data []byte, o AddOptions) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("torrent", name)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if o.Category != "" {
		if err := w.WriteField("category", o.Category); err != nil {
			return err
		}
	}
	for _, tag := range o.Tags {
		if err := w.WriteField("tags", tag); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.do(ctx, c.add, http.MethodPost, "/v1/worker/"+url.PathEscape(workerID)+"/task/file", w.FormDataContentType(), buf.Bytes(), nil)
}

func (c *Client) Pause(ctx context.Context, workerID, hash string) error {
	return c.action(ctx, workerID, hash, "stop")
}

func (c *Client) Resume(ctx context.Context, workerID, hash string) error {
	return c.action(ctx, workerID, hash, "start")
}

func (c *Client) action(ctx context.Context, workerID, hash, action string) error {
	path := "/v1/worker/" + url.PathEscape(workerID) + "/task/" + url.PathEscape(hash) + "/" + action
	return c.do(ctx, c.read, http.MethodPost, path, "", nil, nil)
}
