package gateway

import (
	"context"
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
	URL        string
	TTL        time.Duration
	StaleTTL   time.Duration
	Client     *http.Client
	Observe    func(event string)
	TraceStage StartStage

	mu       sync.Mutex
	until    time.Time
	retryAt  time.Time
	keys     map[string]ed25519.PublicKey
	lastErr  error
	inFlight chan struct{}
}

func (d *Directory) fetch(ctx context.Context) (map[string]ed25519.PublicKey, error) {
	ctx, end := d.TraceStage.begin(ctx, "directory.fetch")
	defer end()
	u, e := url.Parse(d.URL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid HTTPS directory")
	}
	client := *d.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, e := http.NewRequestWithContext(ctx, "GET", d.URL, nil)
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

var errUnknownKey = errors.New("unknown key")

func (d *Directory) observed(event string) {
	if d.Observe != nil {
		d.Observe(event)
	}
}

func (d *Directory) Lookup(r *http.Request, id string) (ed25519.PublicKey, error) {
	ctx := r.Context()
	if d.TTL <= 0 {
		return d.uncached(ctx, id)
	}
	for {
		d.mu.Lock()
		now := time.Now()
		key := d.keys[id]
		if now.Before(d.until) {
			d.mu.Unlock()
			if key == nil {
				d.observed("negative")
				return nil, errUnknownKey
			}
			d.observed("hit")
			return key, nil
		}

		stale := key != nil && now.Before(d.until.Add(d.StaleTTL))
		if now.Before(d.retryAt) {
			err := d.lastErr
			d.mu.Unlock()
			if stale {
				d.observed("stale")
				return key, nil
			}
			d.observed("backoff")
			return nil, err
		}
		pending := d.inFlight
		if pending == nil {
			pending = make(chan struct{})
			d.inFlight = pending
			go d.refresh(pending)
		}
		d.mu.Unlock()

		if stale {
			d.observed("stale")
			return key, nil
		}
		d.observed("wait")
		select {
		case <-pending:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (d *Directory) uncached(ctx context.Context, id string) (ed25519.PublicKey, error) {
	d.mu.Lock()
	if time.Now().Before(d.retryAt) {
		err := d.lastErr
		d.mu.Unlock()
		d.observed("backoff")
		return nil, err
	}
	d.mu.Unlock()

	keys, err := d.fetch(ctx)
	if err != nil {
		if ctx.Err() == nil {
			d.mu.Lock()
			d.lastErr, d.retryAt = err, time.Now().Add(time.Second)
			d.mu.Unlock()
		}
		d.observed("refresh_error")
		return nil, err
	}
	d.observed("refresh_success")
	if key := keys[id]; key != nil {
		return key, nil
	}
	d.observed("negative")
	return nil, errUnknownKey
}

func (d *Directory) refresh(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	keys, err := d.fetch(ctx)
	d.mu.Lock()
	d.lastErr = err
	if err == nil {
		d.keys, d.until = keys, time.Now().Add(d.TTL)
		d.retryAt = time.Time{}
	} else {
		d.retryAt = time.Now().Add(time.Second)
	}
	d.inFlight = nil
	close(done)
	d.mu.Unlock()
	if err == nil {
		d.observed("refresh_success")
	} else {
		d.observed("refresh_error")
	}
}
