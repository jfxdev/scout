package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jfxdev/scout/internal/content"
)

// A fetch uses no proxy, cookies, credentials or caller headers. DNS results
// are checked before connecting directly to the checked address, including on
// every redirect, so a later DNS answer cannot change the destination.
var blockedTorrentRanges = func() []netip.Prefix {
	ranges := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", "fc00::/7", "fe80::/10", "ff00::/8"}
	out := make([]netip.Prefix, 0, len(ranges))
	for _, value := range ranges {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}()

func publicTorrentIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range blockedTorrentRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

type torrentResolver func(context.Context, string) ([]netip.Addr, error)
type torrentDialer func(context.Context, string, string) (net.Conn, error)

func torrentHTTPClient(resolve torrentResolver, dial torrentDialer) *http.Client {
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DisableCompression: true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			var addresses []netip.Addr
			if ip, err := netip.ParseAddr(host); err == nil {
				addresses = []netip.Addr{ip}
			} else {
				addresses, err = resolve(ctx, host)
				if err != nil {
					return nil, err
				}
			}
			if len(addresses) == 0 {
				return nil, errors.New("endereço sem resultado DNS")
			}
			for _, ip := range addresses {
				if !publicTorrentIP(ip) {
					return nil, errors.New("destino não público")
				}
			}
			var last error
			for _, ip := range addresses {
				conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("redirecionamento inseguro")
		}
		if len(via) >= 5 {
			return errors.New("redirecionamentos demais")
		}
		if _, ok := content.SafeURL(req.URL.String(), ""); !ok {
			return errors.New("redirecionamento inválido")
		}
		return nil
	}}
}

func fetchTorrent(ctx context.Context, address string) ([]byte, error) {
	if _, ok := content.SafeURL(address, ""); !ok {
		return nil, errors.New("endereço inválido")
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	client := torrentHTTPClient(func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}, dialer.DialContext)
	defer client.CloseIdleConnections()
	return readTorrent(ctx, client, address)
}

func readTorrent(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("falha ao acessar a origem")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("origem respondeu HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxTorrentFile {
		return nil, errors.New("arquivo maior que 5 MB")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxTorrentFile+1))
	if err != nil {
		return nil, errors.New("falha ao ler arquivo")
	}
	if len(data) > MaxTorrentFile {
		return nil, errors.New("arquivo maior que 5 MB")
	}
	if len(data) == 0 || strings.TrimSpace(string(data)) == "" {
		return nil, errors.New("arquivo vazio")
	}
	return data, nil
}
