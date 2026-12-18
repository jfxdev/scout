package api_test

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jfxdev/scout/internal/api"
	"github.com/jfxdev/scout/internal/app"
	"github.com/jfxdev/scout/internal/auth"
	"github.com/jfxdev/scout/internal/config"
	"github.com/jfxdev/scout/internal/freshrss"
	"github.com/jfxdev/scout/internal/gardarr"
	"golang.org/x/crypto/bcrypt"
)

const password = "senha-de-teste-123"

type env struct {
	t       *testing.T
	url     string
	client  *http.Client
	csrf    string
	rss     *fakeFreshRSS
	gardarr *fakeGardarr
	db      string
}

func setup(t *testing.T) *env {
	t.Helper()
	rss, rssServer := newFreshRSS(t)
	g, gServer := newGardarr(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := app.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	server := httptest.NewUnstartedServer(nil)
	public, _ := url.Parse("http://" + server.Listener.Addr().String())
	cfg := config.Config{
		PublicURL: public, AuthMode: config.AuthPassword, PasswordHash: string(hash), SessionTTL: time.Hour,
		FreshRSSURL: rssServer.URL, FreshRSSUser: "u", FreshRSSPassword: "api-test",
		GardarrURL: gServer.URL, GardarrToken: "gdr_test",
	}
	service := &app.Service{DB: db, Feed: freshrss.New(rssServer.URL, "u", "api-test"), Torrents: gardarr.New(gServer.URL, "gdr_test")}
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>scout")}}
	server.Config.Handler = api.New(cfg, service, auth.New(cfg, db), static)
	server.Start()
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	return &env{t: t, url: server.URL, client: &http.Client{Jar: jar}, rss: rss, gardarr: g, db: dir}
}

func (e *env) send(method, path, contentType string, body io.Reader, headers map[string]string) (int, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.url+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if e.csrf != "" {
		req.Header.Set("X-CSRF-Token", e.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// call sends JSON, expects a status and decodes the answer into out.
func (e *env) call(want int, method, path string, in, out any) {
	e.t.Helper()
	var body io.Reader
	contentType := ""
	if in != nil {
		raw, _ := json.Marshal(in)
		body, contentType = bytes.NewReader(raw), "application/json"
	}
	status, data := e.send(method, path, contentType, body, nil)
	if status != want {
		e.t.Fatalf("%s %s: status %d, want %d: %s", method, path, status, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
}

func (e *env) login() {
	e.t.Helper()
	var session struct{ CSRF string }
	e.call(200, "POST", "/api/auth/login", map[string]string{"password": password}, &session)
	e.csrf = session.CSRF
}

func (e *env) add(want int, edition int64, fields map[string]string, fileName string, file []byte) app.Attempt {
	e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	if file != nil {
		part, _ := w.CreateFormFile("torrent", fileName)
		part.Write(file)
	}
	w.Close()
	status, data := e.send("POST", "/api/editions/"+id(edition)+"/torrents", w.FormDataContentType(), &buf, nil)
	if status != want {
		e.t.Fatalf("add: status %d, want %d: %s", status, want, data)
	}
	var a app.Attempt
	json.Unmarshal(data, &a)
	return a
}

func id(v int64) string { return strconv.FormatInt(v, 10) }

func (e *env) games(profile int64) []app.GameSummary {
	e.t.Helper()
	var games []app.GameSummary
	e.call(200, "GET", "/api/profiles/"+id(profile)+"/games", nil, &games)
	return games
}

func (e *env) game(game int64) app.Game {
	e.t.Helper()
	var out struct{ Game app.Game }
	e.call(200, "GET", "/api/games/"+id(game), nil, &out)
	return out.Game
}

func (e *env) overview() app.Overview {
	e.t.Helper()
	var o app.Overview
	e.call(200, "GET", "/api/torrents", nil, &o)
	return o
}

// seed subscribes the synthetic feed with the SpoonGirl profile and processes it.
func (e *env) seed() (feed int64, lanterna app.Game) {
	e.t.Helper()
	e.login()
	var created struct{ ID int64 }
	e.call(200, "POST", "/api/feeds", map[string]any{"url": "http://feed.test/jogos.xml", "profile_id": 1}, &created)
	var res app.SyncResult
	e.call(200, "POST", "/api/feeds/"+id(created.ID)+"/process", nil, &res)
	if res.Read != 6 || res.New != 6 || res.Unrecognized != 1 {
		e.t.Fatalf("process %+v", res)
	}
	for _, g := range e.games(1) {
		if g.Title == "Lanterna de Vidro" {
			return created.ID, e.game(g.ID)
		}
	}
	e.t.Fatal("page not created")
	return
}

func TestAuthentication(t *testing.T) {
	e := setup(t)
	e.call(401, "GET", "/api/feeds", nil, nil)
	e.call(401, "GET", "/api/torrents", nil, nil)
	e.call(401, "POST", "/api/auth/login", map[string]string{"password": "errada"}, nil)
	// A plain form cannot sign in, and another origin neither.
	if status, _ := e.send("POST", "/api/auth/login", "application/x-www-form-urlencoded", strings.NewReader("password="+password), nil); status != 400 {
		t.Fatal("form login", status)
	}
	if status, _ := e.send("POST", "/api/auth/login", "application/json", strings.NewReader(`{"password":"`+password+`"}`),
		map[string]string{"Origin": "https://evil.example.org"}); status != 403 {
		t.Fatal("cross origin login", status)
	}
	e.login()
	e.call(200, "GET", "/api/profiles", nil, nil)
	csrf := e.csrf
	e.csrf = ""
	e.call(403, "POST", "/api/profiles", map[string]any{"name": "x", "kind": "game"}, nil)
	e.csrf = "forjado"
	e.call(403, "POST", "/api/profiles", map[string]any{"name": "x", "kind": "game"}, nil)
	e.csrf = csrf
	if status, _ := e.send("POST", "/api/auth/logout", "", nil, map[string]string{"Origin": "https://evil.example.org"}); status != 403 {
		t.Fatal("cross origin write", status)
	}
	e.call(204, "POST", "/api/auth/logout", nil, nil)
	e.call(401, "GET", "/api/profiles", nil, nil)
}

func TestLoginIsThrottled(t *testing.T) {
	e := setup(t)
	for range 5 {
		e.call(401, "POST", "/api/auth/login", map[string]string{"password": "errada"}, nil)
	}
	e.call(429, "POST", "/api/auth/login", map[string]string{"password": password}, nil)
}

func TestHealthAndStatic(t *testing.T) {
	e := setup(t)
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 200, "/perfis": 200, "/assets/x.js": 404, "/api/nada": 401} {
		if status, body := e.send("GET", path, "", nil, nil); status != want {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
}

func TestFeedsAndProfiles(t *testing.T) {
	e := setup(t)
	feed, _ := e.seed()
	var list struct {
		Feeds      []app.Feed
		Categories []string
	}
	e.call(204, "PATCH", "/api/feeds/"+id(feed), map[string]any{"title": "Renomeado", "category": "Jogos"}, nil)
	e.call(200, "GET", "/api/feeds", nil, &list)
	if f := list.Feeds[0]; f.Title != "Renomeado" || f.Category != "Jogos" || f.ProfileID != 1 {
		t.Fatalf("%+v", f)
	}
	e.call(422, "POST", "/api/feeds", map[string]any{"url": "http://feed.test/jogos.xml"}, nil)
	e.call(400, "POST", "/api/feeds", map[string]any{"url": "file:///etc/passwd"}, nil)
	e.call(404, "DELETE", "/api/feeds/999", nil, nil)

	// A second feed shares the profile; the same posts do not duplicate.
	var created struct{ ID int64 }
	e.call(200, "POST", "/api/feeds", map[string]any{"url": "http://mirror.test/jogos.xml", "profile_id": 1}, &created)
	before := len(e.games(1))
	var res app.SyncResult
	e.call(200, "POST", "/api/feeds/"+id(created.ID)+"/process", nil, &res)
	if res.New != 0 || len(e.games(1)) != before {
		t.Fatalf("mirror duplicated: %+v", res)
	}

	// Switching the profile keeps the pages of the previous one.
	var profile app.Profile
	e.call(200, "POST", "/api/profiles", map[string]any{"name": "Outro perfil", "kind": "game", "config": map[string]any{"torrent_category": "jogos"}}, &profile)
	e.call(409, "POST", "/api/profiles", map[string]any{"name": "Outro perfil", "kind": "game"}, nil)
	e.call(400, "POST", "/api/profiles", map[string]any{"name": "Vídeo", "kind": "video"}, nil)
	e.call(204, "PUT", "/api/feeds/"+id(feed)+"/profile", map[string]any{"profile_id": profile.ID}, nil)
	e.call(200, "POST", "/api/feeds/"+id(feed)+"/process", nil, &res)
	if len(e.games(1)) != before || len(e.games(profile.ID)) != before {
		t.Fatalf("pages %d and %d, want %d", len(e.games(1)), len(e.games(profile.ID)), before)
	}

	// Removing the subscription keeps the pages too.
	e.call(204, "DELETE", "/api/feeds/"+id(feed), nil, nil)
	if len(e.games(profile.ID)) != before {
		t.Fatal("pages removed with the feed")
	}
	e.rss.down = true
	e.call(503, "GET", "/api/feeds", nil, nil)
}

func TestPagesEditionsAndReprocessing(t *testing.T) {
	e := setup(t)
	feed, lanterna := e.seed()
	if len(lanterna.Editions) != 2 || lanterna.Incomplete || lanterna.Developer != "Estúdio Farol" {
		t.Fatalf("lanterna %+v", lanterna)
	}
	titles := map[string]int{}
	for _, g := range e.games(1) {
		titles[g.Title]++
	}
	// Same title, different developers: two games. The unrecognized post: none.
	if titles["Maré Alta"] != 2 || titles["Boletim semanal"] != 0 || titles["Órbita Sete"] != 1 || len(titles) != 3 {
		t.Fatalf("%v", titles)
	}

	e.gardarr.add(workerA, strings.Repeat("a", 40))
	edition := lanterna.Editions[0].ID
	e.call(204, "POST", "/api/editions/"+id(edition)+"/links", map[string]string{"worker_id": workerA, "hash": strings.Repeat("A", 40)}, nil)

	// A changed post keeps its edition and its link.
	for _, item := range e.rss.items {
		if item["title"] == "Lanterna de Vidro [Linux] v1.3.0" {
			item["title"] = "Lanterna de Vidro [Linux] v1.3.1"
			item["summary"] = map[string]string{"content": "<p>Versão: 1.3.1</p><p>Plataforma: Linux</p>"}
		}
	}
	var res app.SyncResult
	e.call(200, "POST", "/api/feeds/"+id(feed)+"/process", nil, &res)
	if res.New != 0 || res.Updated != 1 {
		t.Fatalf("%+v", res)
	}
	after := e.game(lanterna.ID)
	if len(after.Editions) != 2 || after.Editions[0].ID != edition || after.Editions[0].Version != "1.3.1" || len(after.Editions[0].Links) != 1 {
		t.Fatalf("%+v", after.Editions)
	}

	// The operator splits and joins pages; links follow the edition.
	var moved struct {
		GameID int64 `json:"game_id"`
	}
	e.call(200, "POST", "/api/editions/"+id(edition)+"/move", map[string]int64{"game_id": 0}, &moved)
	if moved.GameID == lanterna.ID || len(e.game(moved.GameID).Editions[0].Links) != 1 {
		t.Fatal("split lost data")
	}
	e.call(200, "POST", "/api/editions/"+id(edition)+"/move", map[string]int64{"game_id": lanterna.ID}, nil)
	e.call(404, "GET", "/api/games/"+id(moved.GameID), nil, nil)
	e.call(200, "POST", "/api/feeds/"+id(feed)+"/process", nil, &res)
	if res.New != 0 || len(e.game(lanterna.ID).Editions) != 2 {
		t.Fatal("reprocess after move duplicated")
	}

	// An unrecognized publication only gets a page on request.
	var items app.FeedItems
	e.call(200, "GET", "/api/feeds/"+id(feed)+"/items", nil, &items)
	for _, item := range items.Items {
		if item.Title == "Boletim semanal" {
			if item.GameID != 0 || item.Parsed == nil || item.Parsed.Status != "unrecognized" {
				t.Fatalf("%+v", item)
			}
			e.call(200, "POST", "/api/feeds/"+id(feed)+"/pages", map[string]int64{"publication_id": item.PublicationID}, &moved)
			if e.game(moved.GameID).Title != "Boletim semanal" {
				t.Fatal("page")
			}
		}
	}
	if e.gardarr.additions != 0 {
		t.Fatal("processing feeds must never add torrents")
	}
}

const hashA = "1111111111111111111111111111111111111111"

// magnetA is the magnet of the Windows edition of Lanterna de Vidro in the
// synthetic feed.
const magnetA = "magnet:?xt=urn:btih:" + hashA + "&dn=Lanterna.de.Vidro.1.2.0"

// editions returns the Windows edition, whose publication has a magnet, and
// the Linux one, whose publication has none.
func editions(t *testing.T, lanterna app.Game) (windows, linux app.Edition) {
	t.Helper()
	for _, e := range lanterna.Editions {
		switch e.Platform {
		case "Windows":
			windows = e
		case "Linux":
			linux = e
		}
	}
	if !slices.Equal(windows.Magnets, []string{magnetA}) || len(linux.Magnets) != 0 {
		t.Fatalf("editions %+v", lanterna.Editions)
	}
	return windows, linux
}

// torrentFile builds a synthetic .torrent and its info-hash.
func torrentFile(name string) ([]byte, string) {
	info := fmt.Sprintf("d6:lengthi1e4:name%d:%s12:piece lengthi16384e6:pieces20:%se", len(name), name, strings.Repeat("a", 20))
	sum := sha1.Sum([]byte(info))
	return []byte("d4:info" + info + "e"), hex.EncodeToString(sum[:])
}

// allowSources sets the torrent sources of SpoonGirl, keeping its category.
func (e *env) allowSources(sources ...string) {
	e.t.Helper()
	config := map[string]any{"torrent_category": "Games", "torrent_sources": sources}
	e.call(200, "PATCH", "/api/profiles/1", map[string]any{"name": "SpoonGirl", "config": config}, nil)
}

func TestTorrentSources(t *testing.T) {
	e := setup(t)
	feed, lanterna := e.seed()
	windows, linux := editions(t, lanterna)

	var profiles []app.Profile
	e.call(200, "GET", "/api/profiles", nil, &profiles)
	if got := profiles[0].Config; !slices.Equal(got.TorrentSources, []string{"publication"}) || got.TorrentCategory != "Games" {
		t.Fatalf("SpoonGirl must only offer the publication's links: %+v", got)
	}
	// A profile saved without the setting allows both; none or an unknown one is refused.
	var other app.Profile
	e.call(200, "POST", "/api/profiles", map[string]any{"name": "Outro", "kind": "game"}, &other)
	if !slices.Equal(other.Config.TorrentSources, []string{"publication", "file"}) {
		t.Fatalf("%+v", other.Config)
	}
	for _, sources := range [][]string{{}, {"colado"}, {"file", "file"}} {
		e.call(400, "PATCH", "/api/profiles/"+id(other.ID), map[string]any{"name": "Outro", "config": map[string]any{"torrent_sources": sources}}, nil)
	}
	e.call(200, "PATCH", "/api/profiles/"+id(other.ID), map[string]any{"name": "Outro", "config": map[string]any{"torrent_sources": []string{"file", "publication"}}}, &other)
	if !slices.Equal(other.Config.TorrentSources, []string{"publication", "file"}) {
		t.Fatalf("%+v", other.Config)
	}

	// The shortcuts know, without opening the page, whether anything can be offered.
	for _, g := range e.games(1) {
		if g.ID == lanterna.ID && (g.Editions != 2 || g.MagnetEditions != 1) {
			t.Fatalf("%+v", g)
		}
	}
	var items app.FeedItems
	e.call(200, "GET", "/api/feeds/"+id(feed)+"/items", nil, &items)
	for _, item := range items.Items {
		if item.Title == "Lanterna de Vidro [Linux] v1.3.0" && (item.EditionID != linux.ID || item.Editions != 2 || item.MagnetEditions != 1) {
			t.Fatalf("%+v", item)
		}
	}

	file, fileHash := torrentFile("pessoal")
	pasted := "magnet:?xt=urn:btih:" + strings.Repeat("3", 40)
	add := func(want int, edition int64, request, magnet string, file []byte) {
		t.Helper()
		e.add(want, edition, map[string]string{"request_id": request, "worker_id": workerA, "magnet_uri": magnet}, "teste.torrent", file)
	}
	// Publication only: a pasted magnet, one from another edition and a file are refused.
	add(400, windows.ID, "origem-1", pasted, nil)
	add(400, windows.ID, "origem-2", magnetA+"&tr=http://tracker.example.invalid/announce", nil)
	add(400, linux.ID, "origem-3", magnetA, nil)
	add(400, windows.ID, "origem-4", "", file)
	// An HTTP link not stored for the edition is rejected before any network access.
	e.add(400, windows.ID, map[string]string{"request_id": "origem-url", "worker_id": workerA, "torrent_url": "https://example.invalid/a.torrent"}, "", nil)
	if e.gardarr.additions != 0 {
		t.Fatal("a refused source reached Gardarr")
	}
	add(200, windows.ID, "origem-5", magnetA, nil)

	// File only: the publication's magnet is refused, a file is accepted.
	e.allowSources("file")
	add(400, windows.ID, "origem-6", magnetA, nil)
	add(200, linux.ID, "origem-7", "", file)
	// Both: still only the publication's magnets, never a pasted one.
	e.allowSources("publication", "file")
	add(400, windows.ID, "origem-8", pasted, nil)
	if e.gardarr.additions != 2 || len(e.overview().Torrents) != 2 || e.overview().Torrents[1].Hash != fileHash {
		t.Fatalf("additions %d: %+v", e.gardarr.additions, e.overview().Torrents)
	}
}

func TestAddTorrent(t *testing.T) {
	e := setup(t)
	_, lanterna := e.seed()
	windows, linux := editions(t, lanterna)
	edition := windows.ID
	fields := map[string]string{"request_id": "solicitacao-1", "worker_id": workerA, "magnet_uri": magnetA, "category": "jogos"}

	first := e.add(200, edition, fields, "", nil)
	again := e.add(200, edition, fields, "", nil)
	if first.Status != app.AttemptConfirmed || again.Status != app.AttemptConfirmed || e.gardarr.additions != 1 || e.gardarr.lastCategory != "jogos" {
		t.Fatalf("%+v %+v additions %d", first, again, e.gardarr.additions)
	}
	// Another request for the same torrent links without adding again.
	fields["request_id"] = "solicitacao-2"
	if a := e.add(200, edition, fields, "", nil); !a.AlreadyPresent || e.gardarr.additions != 1 {
		t.Fatalf("%+v", a)
	}
	if after, _ := editions(t, e.game(lanterna.ID)); len(after.Links) != 1 || after.Links[0].Hash != hashA {
		t.Fatalf("%+v", after.Links)
	}
	// Reusing a request id for something else is refused.
	fields["worker_id"] = workerB
	e.add(409, edition, fields, "", nil)

	e.allowSources("publication", "file")
	e.add(400, edition, map[string]string{"request_id": "solicitacao-3", "worker_id": workerA, "magnet_uri": "magnet:?dn=semhash"}, "", nil)
	e.add(400, edition, map[string]string{"request_id": "solicitacao-4", "worker_id": workerA}, "x.torrent", []byte("nada"))
	e.add(404, 9999, map[string]string{"request_id": "solicitacao-5", "worker_id": workerA, "magnet_uri": magnetA}, "", nil)

	file, _ := torrentFile("teste")
	if a := e.add(200, linux.ID, map[string]string{"request_id": "solicitacao-6", "worker_id": workerB}, "teste.torrent", file); a.Status != app.AttemptConfirmed {
		t.Fatalf("%+v", a)
	}
}

func TestAddTorrentUncertain(t *testing.T) {
	e := setup(t)
	_, lanterna := e.seed()
	windows, _ := editions(t, lanterna)
	edition := windows.ID
	e.allowSources("publication", "file")

	// The answer is lost but the torrent was added: it is found, not repeated.
	e.gardarr.loseResponse = true
	a := e.add(200, edition, map[string]string{"request_id": "solicitacao-1", "worker_id": workerA, "magnet_uri": magnetA}, "", nil)
	if a.Status != app.AttemptConfirmed || e.gardarr.additions != 1 {
		t.Fatalf("%+v", a)
	}

	// Nothing was added and nothing can be told: the attempt stays unknown.
	e.gardarr.loseResponse, e.gardarr.dropAdd = false, true
	file, fileHash := torrentFile("incerto")
	fields := map[string]string{"request_id": "solicitacao-2", "worker_id": workerA}
	if a = e.add(200, edition, fields, "incerto.torrent", file); a.Status != app.AttemptUnknown {
		t.Fatalf("%+v", a)
	}
	// Repeating the same request only checks; it does not send again.
	e.gardarr.dropAdd = false
	sent := e.gardarr.additions
	if a = e.add(200, edition, fields, "incerto.torrent", file); a.Status != app.AttemptUnknown || e.gardarr.additions != sent {
		t.Fatalf("%+v", a)
	}
	// It shows up later and the check links it.
	e.gardarr.add(workerA, fileHash)
	e.call(200, "POST", "/api/attempts/solicitacao-2/check", nil, &a)
	if after, _ := editions(t, e.game(lanterna.ID)); a.Status != app.AttemptConfirmed || len(after.Links) != 2 {
		t.Fatalf("%+v", a)
	}

	// A refusal is final.
	e.gardarr.refuseAdd = true
	a = e.add(200, edition, map[string]string{"request_id": "solicitacao-3", "worker_id": workerB, "magnet_uri": magnetA}, "", nil)
	if a.Status != app.AttemptFailed {
		t.Fatalf("%+v", a)
	}

	// With the worker or Gardarr down nothing is sent.
	e.gardarr.refuseAdd = false
	sent = e.gardarr.additions
	e.gardarr.workerDown[workerB] = true
	e.add(503, edition, map[string]string{"request_id": "solicitacao-4", "worker_id": workerB, "magnet_uri": magnetA}, "", nil)
	e.gardarr.down = true
	e.add(503, edition, map[string]string{"request_id": "solicitacao-5", "worker_id": workerA, "magnet_uri": magnetA}, "", nil)
	if e.gardarr.additions != sent {
		t.Fatal("sent while unavailable")
	}
}

func TestLinksSurviveOutagesAndReassign(t *testing.T) {
	e := setup(t)
	_, lanterna := e.seed()
	edition := lanterna.Editions[0].ID
	e.gardarr.add(workerA, hashA)
	e.call(204, "POST", "/api/editions/"+id(edition)+"/links", map[string]string{"worker_id": workerA, "hash": hashA}, nil)
	status := func() (app.Overview, app.Link) {
		o := e.overview()
		if len(o.Links) != 1 {
			t.Fatalf("links %+v", o.Links)
		}
		return o, o.Links[0]
	}
	if _, l := status(); l.Status != app.LinkObserved || l.Torrent.Progress != 42.5 || l.WorkerName != "Alfa" {
		t.Fatalf("%+v", l)
	}
	e.call(204, "POST", "/api/torrents/"+workerA+"/"+hashA+"/pause", nil, nil)
	if _, l := status(); l.State != "STOPPED_DOWNLOAD" {
		t.Fatal(l.State)
	}
	e.call(204, "POST", "/api/torrents/"+workerA+"/"+hashA+"/resume", nil, nil)

	e.gardarr.down = true
	if o, l := status(); o.Available || o.Error == "" || l.Status != app.LinkUnknown || l.Name == "" {
		t.Fatalf("%+v %+v", o, l)
	}
	e.call(503, "POST", "/api/torrents/"+workerA+"/"+hashA+"/pause", nil, nil)
	e.gardarr.down = false
	e.gardarr.workerDown[workerA] = true
	if o, l := status(); !o.Available || l.Status != app.LinkWorkerUnavailable {
		t.Fatalf("%+v", l)
	}
	e.gardarr.workerDown[workerA] = false

	// The torrent moves to another worker.
	e.gardarr.torrents[0].worker = workerB
	_, l := status()
	if l.Status != app.LinkMissing || len(l.OtherWorkers) != 1 || l.OtherWorkers[0] != workerB {
		t.Fatalf("%+v", l)
	}
	e.call(204, "PATCH", "/api/links/"+id(l.ID), map[string]string{"worker_id": workerB, "hash": hashA}, nil)
	if _, l = status(); l.Status != app.LinkObserved || l.WorkerID != workerB {
		t.Fatalf("%+v", l)
	}
	e.call(204, "DELETE", "/api/links/"+id(l.ID), nil, nil)
	if o := e.overview(); len(o.Links) != 0 || len(o.Torrents) != 1 {
		t.Fatal("unlinking must not touch the torrent")
	}
}

func TestGamesSummarizeLastObservedCompletion(t *testing.T) {
	e := setup(t)
	_, game := e.seed()
	e.gardarr.add(workerA, hashA)
	e.gardarr.add(workerB, hashA)
	for i, worker := range []string{workerA, workerB} {
		e.call(204, "POST", "/api/editions/"+id(game.Editions[i].ID)+"/links", map[string]string{"worker_id": worker, "hash": hashA}, nil)
	}
	check := func(completed int) {
		t.Helper()
		for _, summary := range e.games(1) {
			if summary.ID == game.ID {
				if summary.Torrents != 2 || summary.CompletedTorrents != completed {
					t.Fatalf("wanted 2 links and %d completed, got %+v", completed, summary)
				}
				return
			}
			if summary.Torrents != 0 || summary.CompletedTorrents != 0 {
				t.Fatalf("unlinked game counted a torrent: %+v", summary)
			}
		}
		t.Fatal("game absent from summary")
	}
	check(0)

	e.gardarr.mu.Lock()
	e.gardarr.torrents[0].state, e.gardarr.torrents[0].progress = "ERROR", 100
	e.gardarr.torrents[1].state, e.gardarr.torrents[1].progress = "STALLED_UPLOAD", 100
	e.gardarr.mu.Unlock()
	check(0) // The grid does not read Gardarr itself.
	e.overview()
	check(1)

	e.gardarr.mu.Lock()
	e.gardarr.torrents[1].progress = 99.9
	e.gardarr.mu.Unlock()
	e.overview()
	check(0)

	e.gardarr.mu.Lock()
	e.gardarr.torrents[0].state = "STOPPED_UPLOAD"
	e.gardarr.mu.Unlock()
	e.overview()
	check(1)
}

func TestAddTorrentKeepsCategorySpelling(t *testing.T) {
	e := setup(t)
	_, lanterna := e.seed()
	edition := lanterna.Editions[0].ID

	var profiles []app.Profile
	e.call(200, "GET", "/api/profiles", nil, &profiles)
	if i := slices.IndexFunc(profiles, func(p app.Profile) bool { return p.Slug == "spoongirl" }); i < 0 || profiles[i].Config.TorrentCategory != "Games" {
		t.Fatalf("SpoonGirl must suggest the games category: %+v", profiles)
	}

	// Production has both spellings: worker A uses "games", Gardarr registers "Games".
	e.gardarr.categories = []string{"Games", "Filmes"}
	e.gardarr.addIn(workerA, strings.Repeat("a", 40), "games")
	e.gardarr.addIn(workerA, strings.Repeat("b", 40), "Filmes")
	e.allowSources("file")
	n := 0
	send := func(worker, category string) string {
		t.Helper()
		n++
		file, _ := torrentFile(fmt.Sprintf("categoria-%d", n))
		fields := map[string]string{"request_id": fmt.Sprintf("categoria-%d", n), "worker_id": worker, "category": category}
		if a := e.add(200, edition, fields, "teste.torrent", file); a.Status != app.AttemptConfirmed {
			t.Fatalf("%+v", a)
		}
		return e.gardarr.lastCategory
	}
	for _, tc := range []struct{ worker, category, want string }{
		{workerA, "Games", "games"},   // the spelling the worker already uses
		{workerB, "games", "Games"},   // nothing on the worker: Gardarr's spelling
		{workerB, "GAMES", "Games"},   // now in use on worker B as well
		{workerA, "jogos", "jogos"},   // unknown everywhere: as requested
		{workerA, "filmes", "Filmes"}, // any category, not only games
		{workerA, "", ""},
	} {
		if got := send(tc.worker, tc.category); got != tc.want {
			t.Errorf("%s on %s: sent %q, want %q", tc.category, tc.worker, got, tc.want)
		}
	}

	// Without the registry, the worker's torrents still decide.
	e.gardarr.categories = nil
	if got := send(workerA, "GAMES"); got != "games" {
		t.Errorf("registry down: sent %q", got)
	}
	if got := send(workerB, "Jogos"); got != "Jogos" {
		t.Errorf("registry down, unknown category: sent %q", got)
	}

	// A magnet from the publication follows the same rule.
	e.allowSources("publication")
	windows, _ := editions(t, lanterna)
	fields := map[string]string{"request_id": "categoria-magnet", "worker_id": workerA, "category": "Games", "magnet_uri": magnetA}
	if a := e.add(200, windows.ID, fields, "", nil); a.Status != app.AttemptConfirmed || e.gardarr.lastCategory != "games" {
		t.Fatalf("%+v sent %q", a, e.gardarr.lastCategory)
	}
	// Existing torrents keep their categories.
	for _, tt := range e.gardarr.torrents {
		if tt.hash == strings.Repeat("a", 40) && tt.category != "games" {
			t.Fatalf("existing torrent changed: %+v", tt)
		}
	}
}
