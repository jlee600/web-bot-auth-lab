package gateway

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignatureProfile(t *testing.T) {
	now := time.Unix(1700000000, 0)
	pub, priv, _ := ed25519.GenerateKey(nil)
	request := func() *http.Request {
		r := httptest.NewRequest("GET", "http://store.test/catalog?a=1", nil)
		Sign(r, "https://bot.test", "first", priv, now)
		return r
	}
	lookup := func(*http.Request, string) (ed25519.PublicKey, error) { return pub, nil }
	r := request()
	want := `"@method": GET
"@request-target": /catalog?a=1
"@authority": store.test
"signature-agent";key="sig1": "https://bot.test"
"@signature-params": ("@method" "@request-target" "@authority" "signature-agent";key="sig1");created=1700000000;expires=1700000030;keyid="first";alg="ed25519";tag="web-bot-auth"`
	if string(base(r, "https://bot.test", strings.TrimPrefix(r.Header.Get("Signature-Input"), "sig1="))) != want {
		t.Fatal("unexpected signature base")
	}
	if !Verified(r, "https://bot.test", lookup, now) {
		t.Fatal("valid request rejected")
	}
	if Verified(r, "https://bot.test", lookup, now.Add(30*time.Second)) {
		t.Fatal("expired")
	}
	for _, change := range []func(*http.Request){func(r *http.Request) { r.URL.Path = "/other" }, func(r *http.Request) { r.Header.Add("Signature-Agent", "second") }, func(r *http.Request) { r.Header.Set("Signature", "sig1=:") }} {
		r := request()
		change(r)
		if Verified(r, "https://bot.test", lookup, now) {
			t.Fatal("invalid request accepted")
		}
	}
}
