package freshrss

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Feed addresses can carry a credential, which must not reach request lines.
func TestSubscribeKeepsAddressOutOfRequestLines(t *testing.T) {
	const address = "https://tracker.example.org/rss/chave-ficticia?passkey=valor-ficticio&c=1"
	var lines []string
	var received, token string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lines = append(lines, r.RequestURI)
		switch {
		case strings.HasSuffix(r.URL.Path, "/accounts/ClientLogin"):
			io.WriteString(w, "Auth=operador/abc\n")
		case strings.HasSuffix(r.URL.Path, "/token"):
			io.WriteString(w, "t0k\n")
		case strings.HasSuffix(r.URL.Path, "/subscription/quickadd"):
			received, token = r.PostFormValue("quickadd"), r.PostFormValue("T")
			io.WriteString(w, `{"numResults":1,"streamId":"feed/7"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	id, err := New(server.URL, "operador", "senha").Subscribe(context.Background(), address)
	if err != nil || id != 7 {
		t.Fatalf("id %d: %v", id, err)
	}
	// Failures do not print the address.
	if received != address || token != "t0k" {
		t.Fatal("the address or the token did not arrive in the form body")
	}
	for _, line := range lines {
		if strings.Contains(line, "ficticio") || strings.Contains(line, "ficticia") {
			t.Fatal("the address reached a request line")
		}
	}
}
