// Package freshrss talks to FreshRSS through its Google Reader compatible API.
// Contract checked against FreshRSS 1.30.4.
package freshrss

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotConfigured means no FreshRSS account was configured.
	ErrNotConfigured = errors.New("FreshRSS não configurado")
	// ErrUnavailable means FreshRSS could not be reached or misbehaved.
	ErrUnavailable = errors.New("FreshRSS indisponível")
	// ErrAuth means FreshRSS refused the configured account.
	ErrAuth = errors.New("FreshRSS recusou as credenciais configuradas")
)

// RejectedError carries a refusal FreshRSS gave for a valid request.
type RejectedError struct{ Message string }

func (e *RejectedError) Error() string { return "FreshRSS recusou a operação: " + e.Message }

const (
	labelPrefix   = "user/-/label/"
	uncategorized = "Uncategorized"
	maxBody       = 20 << 20
)

type Feed struct {
	// ID is the numeric part of the stream id "feed/<id>".
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	SiteURL  string `json:"site_url"`
	Category string `json:"category"`
}

type Item struct {
	ID        string
	Title     string
	URL       string
	Published time.Time
	HTML      string
}

type Client struct {
	base, user, password string
	http                 *http.Client

	mu   sync.Mutex
	auth string
}

// New returns a client for the FreshRSS instance at base.
func New(base, user, password string) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"), user: user, password: password,
		http: &http.Client{
			Timeout: 30 * time.Second,
			// A redirect would carry the account token to another place.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) configured() bool {
	return c != nil && c.base != "" && c.user != "" && c.password != ""
}

func (c *Client) endpoint(path string) string { return c.base + "/api/greader.php/" + path }

func (c *Client) login(ctx context.Context, stale string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.auth != "" && c.auth != stale {
		return c.auth, nil
	}
	c.auth = ""
	form := url.Values{"Email": {c.user}, "Passwd": {c.password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("accounts/ClientLogin"), strings.NewReader(form.Encode()))
	if err != nil {
		return "", ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, body, err := c.send(req)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", ErrAuth
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("%w: status %d", ErrUnavailable, status)
	}
	for _, line := range strings.Split(string(body), "\n") {
		if token, ok := strings.CutPrefix(strings.TrimSpace(line), "Auth="); ok && token != "" {
			c.auth = token
			return token, nil
		}
	}
	return "", fmt.Errorf("%w: resposta de login inesperada", ErrUnavailable)
}

func (c *Client) send(req *http.Request) (int, []byte, error) {
	res, err := c.http.Do(req)
	if err != nil {
		// The transport error names the internal address, so it is not returned.
		return 0, nil, ErrUnavailable
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return 0, nil, ErrUnavailable
	}
	return res.StatusCode, body, nil
}

// do performs an authenticated request, logging in again once on 401.
func (c *Client) do(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	if !c.configured() {
		return nil, ErrNotConfigured
	}
	auth, err := c.login(ctx, "")
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path), body)
		if err != nil {
			return nil, ErrUnavailable
		}
		req.Header.Set("Authorization", "GoogleLogin auth="+auth)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		status, data, err := c.send(req)
		switch {
		case err != nil:
			return nil, err
		case status == http.StatusUnauthorized && attempt == 0:
			if auth, err = c.login(ctx, auth); err != nil {
				return nil, err
			}
		case status == http.StatusUnauthorized:
			return nil, ErrAuth
		case status == http.StatusBadRequest:
			return nil, &RejectedError{Message: "requisição inválida"}
		case status != http.StatusOK:
			return nil, fmt.Errorf("%w: status %d", ErrUnavailable, status)
		default:
			return data, nil
		}
	}
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	data, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: resposta inesperada", ErrUnavailable)
	}
	return nil
}

func (c *Client) write(ctx context.Context, path string, form url.Values) ([]byte, error) {
	token, err := c.do(ctx, http.MethodGet, "reader/api/0/token", nil)
	if err != nil {
		return nil, err
	}
	form.Set("T", strings.TrimSpace(string(token)))
	return c.do(ctx, http.MethodPost, path, form)
}

// Ping checks that the configured account can be used.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "reader/api/0/token", nil)
	return err
}

func (c *Client) Feeds(ctx context.Context) ([]Feed, error) {
	var res struct {
		Subscriptions []struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			URL        string `json:"url"`
			HTMLURL    string `json:"htmlUrl"`
			Categories []struct {
				Label string `json:"label"`
			} `json:"categories"`
		} `json:"subscriptions"`
	}
	if err := c.getJSON(ctx, "reader/api/0/subscription/list?output=json", &res); err != nil {
		return nil, err
	}
	feeds := make([]Feed, 0, len(res.Subscriptions))
	for _, s := range res.Subscriptions {
		id, ok := feedNumber(s.ID)
		if !ok {
			continue
		}
		f := Feed{ID: id, Title: s.Title, URL: s.URL, SiteURL: s.HTMLURL}
		if len(s.Categories) > 0 && s.Categories[0].Label != uncategorized {
			f.Category = s.Categories[0].Label
		}
		feeds = append(feeds, f)
	}
	return feeds, nil
}

// Feed returns one subscription. FreshRSS answers an unknown stream with the
// whole reading list, so callers must check existence before reading items.
func (c *Client) Feed(ctx context.Context, id int64) (Feed, error) {
	feeds, err := c.Feeds(ctx)
	if err != nil {
		return Feed{}, err
	}
	for _, f := range feeds {
		if f.ID == id {
			return f, nil
		}
	}
	return Feed{}, ErrFeedNotFound
}

// ErrFeedNotFound means the subscription does not exist.
var ErrFeedNotFound = errors.New("feed não encontrado")

func (c *Client) Categories(ctx context.Context) ([]string, error) {
	var res struct {
		Tags []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"tags"`
	}
	if err := c.getJSON(ctx, "reader/api/0/tag/list?output=json", &res); err != nil {
		return nil, err
	}
	out := []string{}
	for _, t := range res.Tags {
		if name, ok := strings.CutPrefix(t.ID, labelPrefix); ok && t.Type == "folder" && name != uncategorized {
			out = append(out, name)
		}
	}
	return out, nil
}

// Subscribe adds a feed and returns its id.
func (c *Client) Subscribe(ctx context.Context, feedURL string) (int64, error) {
	// The address goes in the form body: tracker feeds carry credentials in it,
	// and request lines end up in access logs.
	data, err := c.write(ctx, "reader/api/0/subscription/quickadd", url.Values{"quickadd": {feedURL}})
	if err != nil {
		return 0, err
	}
	var res struct {
		NumResults int    `json:"numResults"`
		StreamID   string `json:"streamId"`
		Error      string `json:"error"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return 0, fmt.Errorf("%w: resposta inesperada", ErrUnavailable)
	}
	id, ok := feedNumber(res.StreamID)
	if res.NumResults == 0 || !ok {
		msg := res.Error
		if msg == "" {
			msg = "o endereço não foi aceito como feed"
		}
		if strings.HasPrefix(msg, "Already subscribed") {
			msg = "este feed já está cadastrado"
		}
		return 0, &RejectedError{Message: msg}
	}
	return id, nil
}

// Edit renames and/or categorizes a subscription. A nil value keeps the
// current one; an empty category moves the feed to the default category.
func (c *Client) Edit(ctx context.Context, id int64, title, category *string) error {
	form := url.Values{"ac": {"edit"}, "s": {streamID(id)}}
	if title != nil {
		form.Set("t", *title)
	}
	if category != nil {
		name := *category
		if name == "" {
			name = uncategorized
		}
		form.Set("a", labelPrefix+name)
	}
	_, err := c.write(ctx, "reader/api/0/subscription/edit", form)
	return err
}

func (c *Client) Unsubscribe(ctx context.Context, id int64) error {
	_, err := c.write(ctx, "reader/api/0/subscription/edit", url.Values{"ac": {"unsubscribe"}, "s": {streamID(id)}})
	return err
}

// Items returns one page of publications, newest first.
func (c *Client) Items(ctx context.Context, id int64, limit int, continuation string) ([]Item, string, error) {
	query := url.Values{"output": {"json"}, "n": {strconv.Itoa(limit)}}
	if continuation != "" {
		query.Set("c", continuation)
	}
	var res struct {
		Continuation string `json:"continuation"`
		Items        []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Published int64  `json:"published"`
			Canonical []struct {
				Href string `json:"href"`
			} `json:"canonical"`
			Summary struct {
				Content string `json:"content"`
			} `json:"summary"`
			Content struct {
				Content string `json:"content"`
			} `json:"content"`
			Origin struct {
				StreamID string `json:"streamId"`
			} `json:"origin"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "reader/api/0/stream/contents/"+streamID(id)+"?"+query.Encode(), &res); err != nil {
		return nil, "", err
	}
	items := make([]Item, 0, len(res.Items))
	for _, raw := range res.Items {
		// Never attribute another feed's publication to this one.
		if raw.ID == "" || (raw.Origin.StreamID != "" && raw.Origin.StreamID != streamID(id)) {
			continue
		}
		item := Item{ID: raw.ID, Title: raw.Title, HTML: raw.Content.Content}
		if item.HTML == "" {
			item.HTML = raw.Summary.Content
		}
		if len(raw.Canonical) > 0 {
			item.URL = raw.Canonical[0].Href
		}
		if raw.Published > 0 {
			item.Published = time.Unix(raw.Published, 0).UTC()
		}
		items = append(items, item)
	}
	return items, res.Continuation, nil
}

func streamID(id int64) string { return "feed/" + strconv.FormatInt(id, 10) }

func feedNumber(stream string) (int64, bool) {
	raw, ok := strings.CutPrefix(stream, "feed/")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}
