package app

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestTorrentFetchNetworkBoundary(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Error("credentials sent")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "http://public.example/file.torrent", http.StatusFound)
		case "/internal":
			http.Redirect(w, r, "http://hidden.example/secret", http.StatusFound)
		case "/literal":
			http.Redirect(w, r, "http://127.0.0.1/secret", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "http://public.example/loop", http.StatusFound)
		case "/large":
			w.Header().Set("Content-Length", "5242881")
			w.WriteHeader(200)
		default:
			io.WriteString(w, "synthetic torrent")
		}
	}))
	defer server.Close()
	resolve := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "hidden.example" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if !strings.HasPrefix(address, "8.8.8.8:") {
			t.Errorf("unexpected destination: %s", address)
		}
		var d net.Dialer
		return d.DialContext(ctx, network, server.Listener.Addr().String())
	}
	client := torrentHTTPClient(resolve, dial)
	defer client.CloseIdleConnections()
	if got, err := readTorrent(context.Background(), client, "http://public.example/redirect?secret=synthetic"); err != nil || string(got) != "synthetic torrent" {
		t.Fatalf("read: %q %v", got, err)
	}
	for _, path := range []string{"/internal", "/literal", "/loop", "/large"} {
		before := calls
		if _, err := readTorrent(context.Background(), client, "http://public.example"+path); err == nil {
			t.Errorf("accepted %s", path)
		}
		if (path == "/internal" || path == "/literal") && calls != before+1 {
			t.Errorf("followed unsafe redirect: %s", path)
		}
	}
	for _, addr := range []string{"127.0.0.1", "10.1.2.3", "100.64.0.1", "169.254.169.254", "::1", "::ffff:127.0.0.1", "2002:7f00:1::"} {
		if publicTorrentIP(netip.MustParseAddr(addr)) {
			t.Errorf("accepted %s", addr)
		}
	}
}

func TestPublicationURLAuthorization(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`INSERT INTO games(id,profile_id,title,match_key) VALUES (1,1,'Teste','teste')`,
		`INSERT INTO editions(id,game_id) VALUES (1,1),(2,1)`,
		`INSERT INTO publications(profile_id,edition_id,feed_id,feed_title,item_id,url,title,match_key,published_at,processed_at,parsed) VALUES (1,1,1,'teste','a','','teste','teste',0,0,'{"torrent_urls":["https://example.org/a.torrent"]}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: db}
	for _, tc := range []struct {
		id      int64
		url     string
		allowed bool
	}{
		{1, "https://example.org/a.torrent", true}, {2, "https://example.org/a.torrent", false}, {1, "https://example.org/other.torrent", false},
	} {
		err := s.checkSource(ctx, tc.id, tc.url)
		if (err == nil) != tc.allowed {
			t.Errorf("edition %d URL %s: %v", tc.id, tc.url, err)
		}
	}
	if _, err := db.Exec(`UPDATE profiles SET config='{"torrent_sources":["file"]}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.checkSource(ctx, 1, "https://example.org/a.torrent"); err == nil {
		t.Fatal("accepted disabled publication source")
	}
}
