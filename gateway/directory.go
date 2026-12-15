package gateway

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type JWK struct{ Kty, Crv, Kid, X string }
type KeySet struct{ Keys []JWK }
type Directory struct {
	URL     string
	TTL     time.Duration
	Client  *http.Client
	mu      sync.Mutex
	until   time.Time
	keys    map[string]ed25519.PublicKey
	lastErr error
}

func (d *Directory) fetch(r *http.Request) (map[string]ed25519.PublicKey, error) {
	u, e := url.Parse(d.URL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid HTTPS directory")
	}
	client := *d.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, e := http.NewRequestWithContext(r.Context(), "GET", d.URL, nil)
	if e != nil {
		return nil, e
	}
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("directory returned %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 65537))
	if e != nil || len(b) > 65536 {
		return nil, errors.New("invalid directory response")
	}
	var set KeySet
	if e = json.Unmarshal(b, &set); e != nil {
		return nil, e
	}
	if len(set.Keys) > 64 {
		return nil, errors.New("too many keys")
	}
	keys := map[string]ed25519.PublicKey{}
	for _, j := range set.Keys {
		if j.Kty != "OKP" || j.Crv != "Ed25519" {
			continue
		}
		raw, e := base64.RawURLEncoding.DecodeString(j.X)
		if e != nil || len(raw) != 32 || keys[j.Kid] != nil || j.Kid == "" {
			return nil, errors.New("invalid key")
		}
		keys[j.Kid] = raw
	}
	return keys, nil
}
func (d *Directory) Lookup(r *http.Request, id string) (ed25519.PublicKey, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !time.Now().Before(d.until) {
		keys, e := d.fetch(r)
		d.keys, d.lastErr = keys, e
		ttl := d.TTL
		if e != nil {
			ttl = time.Second
		}
		d.until = time.Now().Add(ttl)
	}
	if d.lastErr != nil {
		return nil, d.lastErr
	}
	k := d.keys[id]
	if k == nil {
		return nil, errors.New("unknown key")
	}
	return k, nil
}
