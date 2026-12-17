// Package torrentid computes the info-hashes of magnet links and .torrent
// files, so a torrent can be identified before it is sent to a worker.
package torrentid

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

var (
	ErrMagnet = errors.New("link magnet inválido ou sem info-hash")
	ErrFile   = errors.New("arquivo .torrent inválido")
)

const maxDepth = 64

// NormalizeHash returns the lowercase form of a hex info-hash.
func NormalizeHash(h string) (string, bool) {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) != 40 && len(h) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", false
	}
	return h, true
}

// Magnet returns the info-hashes of a magnet link, the one qBittorrent uses as
// the torrent id first.
func Magnet(raw string) ([]string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "magnet" {
		return nil, ErrMagnet
	}
	var v1, v2 string
	for _, xt := range u.Query()["xt"] {
		lower := strings.ToLower(xt)
		if h, ok := strings.CutPrefix(lower, "urn:btih:"); ok {
			switch len(h) {
			case 40:
				if n, ok := NormalizeHash(h); ok {
					v1 = n
				}
			case 32:
				if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h)); err == nil {
					v1 = hex.EncodeToString(b)
				}
			}
		}
		// Multihash prefix 1220: sha2-256, 32 bytes.
		if h, ok := strings.CutPrefix(lower, "urn:btmh:1220"); ok {
			if n, ok := NormalizeHash(h); ok && len(n) == 64 {
				v2 = n
			}
		}
	}
	out := hashes(v1, v2)
	if len(out) == 0 {
		return nil, ErrMagnet
	}
	return out, nil
}

// File returns the info-hashes of a .torrent file.
func File(data []byte) ([]string, error) {
	info, err := infoDict(data)
	if err != nil {
		return nil, ErrFile
	}
	keys, err := dictKeys(info)
	if err != nil {
		return nil, ErrFile
	}
	var v1, v2 string
	if _, ok := keys["pieces"]; ok {
		sum := sha1.Sum(info)
		v1 = hex.EncodeToString(sum[:])
	}
	if string(keys["meta version"]) == "i2e" {
		sum := sha256.Sum256(info)
		v2 = hex.EncodeToString(sum[:])
	}
	out := hashes(v1, v2)
	if len(out) == 0 {
		return nil, ErrFile
	}
	return out, nil
}

func hashes(v1, v2 string) []string {
	var out []string
	if v1 != "" {
		out = append(out, v1)
	}
	if v2 != "" {
		// qBittorrent identifies a v2-only torrent by the truncated hash.
		out = append(out, v2[:40], v2)
	}
	return out
}

func infoDict(data []byte) ([]byte, error) {
	keys, err := dictKeys(data)
	if err != nil {
		return nil, err
	}
	info, ok := keys["info"]
	if !ok || len(info) == 0 || info[0] != 'd' {
		return nil, ErrFile
	}
	return info, nil
}

// dictKeys maps each key of a bencoded dictionary to its raw value.
func dictKeys(data []byte) (map[string][]byte, error) {
	if len(data) == 0 || data[0] != 'd' {
		return nil, ErrFile
	}
	out := map[string][]byte{}
	pos := 1
	for {
		if pos >= len(data) {
			return nil, ErrFile
		}
		if data[pos] == 'e' {
			return out, nil
		}
		key, next, err := byteString(data, pos)
		if err != nil {
			return nil, err
		}
		end, err := skip(data, next, 0)
		if err != nil {
			return nil, err
		}
		out[string(key)] = data[next:end]
		pos = end
	}
}

func byteString(data []byte, pos int) ([]byte, int, error) {
	colon := pos
	for colon < len(data) && data[colon] >= '0' && data[colon] <= '9' {
		colon++
	}
	if colon == pos || colon >= len(data) || data[colon] != ':' {
		return nil, 0, ErrFile
	}
	n, err := strconv.Atoi(string(data[pos:colon]))
	if err != nil || n < 0 || n > len(data)-colon-1 {
		return nil, 0, ErrFile
	}
	return data[colon+1 : colon+1+n], colon + 1 + n, nil
}

// skip returns the position after the value starting at pos.
func skip(data []byte, pos, depth int) (int, error) {
	if pos >= len(data) || depth > maxDepth {
		return 0, ErrFile
	}
	switch data[pos] {
	case 'i':
		for i := pos + 1; i < len(data); i++ {
			if data[i] == 'e' {
				return i + 1, nil
			}
		}
		return 0, ErrFile
	case 'l', 'd':
		pos++
		for pos < len(data) && data[pos] != 'e' {
			next, err := skip(data, pos, depth+1)
			if err != nil {
				return 0, err
			}
			pos = next
		}
		if pos >= len(data) {
			return 0, ErrFile
		}
		return pos + 1, nil
	default:
		_, next, err := byteString(data, pos)
		return next, err
	}
}
