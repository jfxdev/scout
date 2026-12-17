package torrentid

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestMagnet(t *testing.T) {
	const hexHash = "0000000000000000000000000000000000000001"
	for _, raw := range []string{
		"magnet:?xt=urn:btih:" + hexHash + "&dn=x",
		"magnet:?dn=x&xt=urn:btih:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB", // base32
	} {
		got, err := Magnet(raw)
		if err != nil || !slices.Equal(got, []string{hexHash}) {
			t.Errorf("%s: %v %v", raw, got, err)
		}
	}
	v2 := strings.Repeat("ab", 32)
	got, err := Magnet("magnet:?xt=urn:btmh:1220" + v2)
	if err != nil || !slices.Equal(got, []string{v2[:40], v2}) {
		t.Errorf("v2: %v %v", got, err)
	}
	for _, raw := range []string{"", "magnet:?dn=x", "https://example.org/?xt=urn:btih:" + hexHash, "magnet:?xt=urn:btih:zz"} {
		if _, err := Magnet(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestFile(t *testing.T) {
	info := "d6:lengthi1e4:name1:a12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaae"
	got, err := File([]byte("d8:announce3:url4:info" + info + "e"))
	sum := sha1.Sum([]byte(info))
	if err != nil || !slices.Equal(got, []string{hex.EncodeToString(sum[:])}) {
		t.Fatalf("%v %v", got, err)
	}
	v2 := "d9:file treede12:meta versioni2e4:name1:ae"
	got, err = File([]byte("d4:info" + v2 + "e"))
	long := sha256.Sum256([]byte(v2))
	if err != nil || got[1] != hex.EncodeToString(long[:]) || got[0] != got[1][:40] {
		t.Fatalf("%v %v", got, err)
	}
	for _, broken := range []string{"", "d", "de", "i1e", "d4:infoi1ee", "d4:infod", "d99999999999:x", "d4:info" + strings.Repeat("l", 1000)} {
		if _, err := File([]byte(broken)); err == nil {
			t.Errorf("%.20q accepted", broken)
		}
	}
}
