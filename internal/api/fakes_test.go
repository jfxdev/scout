package api_test

// Fakes follow the answers captured from FreshRSS 1.30.4 and the handlers of
// Gardarr v1.3.1. The e2e directory runs the same flow against the real ones.

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type fakeSub struct {
	id                   int
	title, url, category string
}

type fakeFreshRSS struct {
	mu    sync.Mutex
	down  bool
	next  int
	subs  []*fakeSub
	items []map[string]any
}

func newFreshRSS(t *testing.T) (*fakeFreshRSS, *httptest.Server) {
	t.Helper()
	data, err := os.ReadFile("../../e2e/feed/jogos.xml")
	if err != nil {
		t.Fatal(err)
	}
	var feed struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		t.Fatal(err)
	}
	f := &fakeFreshRSS{}
	// Newest first, as the stream answers.
	for i := len(feed.Items) - 1; i >= 0; i-- {
		it := feed.Items[i]
		f.items = append(f.items, map[string]any{
			"id": fmt.Sprintf("tag:google.com,2005:reader/item/%016x", i+1), "title": it.Title,
			"published": 1796637600 + i*86400,
			"canonical": []map[string]string{{"href": it.Link}},
			"summary":   map[string]string{"content": it.Description},
		})
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeFreshRSS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/greader.php/")
	r.ParseForm()
	if path == "accounts/ClientLogin" {
		if r.PostForm.Get("Passwd") != "api-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, "SID=u/abc\nLSID=null\nAuth=u/abc\n")
		return
	}
	if r.Header.Get("Authorization") != "GoogleLogin auth=u/abc" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	stream := func(s *fakeSub) string { return "feed/" + strconv.Itoa(s.id) }
	find := func(id string) *fakeSub {
		for _, s := range f.subs {
			if stream(s) == id {
				return s
			}
		}
		return nil
	}
	switch {
	case path == "reader/api/0/token":
		io.WriteString(w, "writetoken\n")
	case path == "reader/api/0/subscription/list":
		list := []map[string]any{}
		for _, s := range f.subs {
			list = append(list, map[string]any{"id": stream(s), "title": s.title, "url": s.url, "htmlUrl": "http://feed.test/",
				"categories": []map[string]string{{"label": s.category}}})
		}
		json.NewEncoder(w).Encode(map[string]any{"subscriptions": list})
	case path == "reader/api/0/tag/list":
		tags := []map[string]string{{"id": "user/-/state/com.google/starred"}}
		for _, s := range f.subs {
			tags = append(tags, map[string]string{"id": "user/-/label/" + s.category, "type": "folder"})
		}
		json.NewEncoder(w).Encode(map[string]any{"tags": tags})
	case path == "reader/api/0/subscription/quickadd":
		address := r.PostFormValue("quickadd")
		if slices.ContainsFunc(f.subs, func(s *fakeSub) bool { return s.url == address }) {
			json.NewEncoder(w).Encode(map[string]any{"numResults": 0, "error": "Already subscribed! " + address})
			return
		}
		f.next++
		s := &fakeSub{id: f.next, title: "Feed de teste", url: address, category: "Uncategorized"}
		f.subs = append(f.subs, s)
		json.NewEncoder(w).Encode(map[string]any{"numResults": 1, "streamId": stream(s)})
	case path == "reader/api/0/subscription/edit":
		s := find(r.PostForm.Get("s"))
		if s == nil || r.PostForm.Get("T") != "writetoken" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.PostForm.Get("ac") == "unsubscribe" {
			f.subs = slices.DeleteFunc(f.subs, func(x *fakeSub) bool { return x == s })
		} else {
			if v := r.PostForm.Get("t"); v != "" {
				s.title = v
			}
			if v := r.PostForm.Get("a"); v != "" {
				s.category = strings.TrimPrefix(v, "user/-/label/")
			}
		}
		io.WriteString(w, "OK")
	case strings.HasPrefix(path, "reader/api/0/stream/contents/"):
		s := find(strings.TrimPrefix(path, "reader/api/0/stream/contents/"))
		items := []map[string]any{}
		if s != nil && strings.HasSuffix(s.url, "jogos.xml") {
			for _, it := range f.items {
				it["origin"] = map[string]string{"streamId": stream(s)}
				items = append(items, it)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

const (
	workerA = "11111111-1111-4111-8111-111111111111"
	workerB = "22222222-2222-4222-8222-222222222222"
)

type fakeTorrent struct {
	worker, hash, state, category string
	progress                      float64
}

type fakeGardarr struct {
	mu            sync.Mutex
	down          bool
	workerDown    map[string]bool
	loseResponse  bool // apply the addition, then fail the answer
	refuseAdd     bool
	dropAdd       bool // fail without applying
	additions     int
	torrents      []*fakeTorrent
	lastCategory  string
	lastDirectory string
	// categories is Gardarr's category registry; nil answers an error.
	categories []string
}

func newGardarr(t *testing.T) (*fakeGardarr, *httptest.Server) {
	g := &fakeGardarr{workerDown: map[string]bool{}}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return g, srv
}

func (g *fakeGardarr) add(worker, hash string) { g.addIn(worker, hash, "") }

// addIn adds a torrent with a category, as qBittorrent does: a category is
// free text and an unknown one is created.
func (g *fakeGardarr) addIn(worker, hash, category string) {
	for _, t := range g.torrents {
		if t.worker == worker && t.hash == hash {
			return
		}
	}
	g.torrents = append(g.torrents, &fakeTorrent{worker: worker, hash: hash, state: "DOWNLOADING", category: category, progress: 42.5})
}

func (g *fakeGardarr) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer gdr_test" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if g.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/v1/workers/":
		json.NewEncoder(w).Encode([]map[string]string{
			{"uuid": workerA, "name": "Alfa", "status": "ACTIVE"}, {"uuid": workerB, "name": "Beta", "status": "ACTIVE"},
		})
	case r.URL.Path == "/v1/workers/tasks":
		tasks, errs := []map[string]any{}, map[string]string{}
		for id, down := range g.workerDown {
			if down {
				errs[id] = "offline"
			}
		}
		for _, t := range g.torrents {
			if !g.workerDown[t.worker] {
				tasks = append(tasks, map[string]any{"worker_id": t.worker, "hash": t.hash, "name": "torrent " + t.hash[:6],
					"state": t.state, "progress": t.progress, "size": 1000, "category": t.category})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"tasks": tasks, "errors": errs})
	case r.URL.Path == "/v1/categories" && r.Method == http.MethodGet:
		if g.categories == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		list := []map[string]string{}
		for i, name := range g.categories {
			list = append(list, map[string]string{"id": fmt.Sprint(i), "name": name, "release_type": "game", "metadata_source": "tgdb"})
		}
		json.NewEncoder(w).Encode(list)
	case len(parts) >= 4 && parts[1] == "worker" && parts[3] == "task":
		worker := parts[2]
		if len(parts) == 6 {
			for _, t := range g.torrents {
				if t.worker == worker && t.hash == parts[4] {
					t.state = map[string]string{"stop": "STOPPED_DOWNLOAD", "start": "DOWNLOADING"}[parts[5]]
				}
			}
			w.Write([]byte(`{}`))
			return
		}
		g.additions++
		if g.refuseAdd {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if g.dropAdd {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var hash string
		if len(parts) == 5 {
			file, _, err := r.FormFile("torrent")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			g.lastCategory = r.FormValue("category")
			data, _ := io.ReadAll(file)
			_, info, _ := strings.Cut(string(data), "4:info")
			sum := sha1.Sum([]byte(info[:len(info)-1]))
			hash = hex.EncodeToString(sum[:])
		} else {
			var body struct {
				Magnet   string `json:"magnet_uri"`
				Category string `json:"category"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			g.lastCategory = body.Category
			u, _ := url.Parse(body.Magnet)
			hash = strings.ToLower(strings.TrimPrefix(u.Query().Get("xt"), "urn:btih:"))
		}
		g.addIn(worker, hash, g.lastCategory)
		if g.loseResponse {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"hash": hash, "was_created": true})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
