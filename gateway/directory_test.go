package gateway

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestConcurrentDirectoryReads(t *testing.T) {
	var calls atomic.Int32
	pub, _, _ := ed25519.GenerateKey(nil)
	c := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		body := fmt.Sprintf(`{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"first","x":"%s"}]}`, base64.RawURLEncoding.EncodeToString(pub))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	d := Directory{URL: "https://registered.example/keys", Client: c, TTL: time.Minute}
	var wg sync.WaitGroup
	for i := 0; i < 48; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("GET", "/catalog", nil)
			k, e := d.Lookup(r, "first")
			if e != nil || !k.Equal(pub) {
				t.Errorf("unexpected lookup %v", e)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("got %d fetches", calls.Load())
	}
}
func TestQuotaOutage(t *testing.T) {
	p := Policy{Anonymous: 10, Allow: func(context.Context, string, int) (bool, error) { return false, context.DeadlineExceeded }}
	r := httptest.NewRequest("GET", "http://store.test/catalog", nil)
	w := httptest.NewRecorder()
	p.Handler(r.URL).ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestCanceledLookupDoesNotCancelSharedRefresh(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	pub, _, _ := ed25519.GenerateKey(nil)
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-release:
		}
		body := fmt.Sprintf(`{"keys":[{"kty":"OKP","crv":"Ed25519","kid":"first","x":"%s"}]}`, base64.RawURLEncoding.EncodeToString(pub))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	d := Directory{URL: "https://registered.example/keys", Client: client, TTL: time.Minute}
	ctx, cancel := context.WithCancel(context.Background())
	canceled := make(chan error, 1)
	go func() {
		_, err := d.Lookup(httptest.NewRequest("GET", "/catalog", nil).WithContext(ctx), "first")
		canceled <- err
	}()
	<-started
	cancel()
	if err := <-canceled; err != context.Canceled {
		t.Fatalf("canceled request got %v", err)
	}
	close(release)
	got, err := d.Lookup(httptest.NewRequest("GET", "/catalog", nil), "first")
	if err != nil || !got.Equal(pub) {
		t.Fatalf("shared refresh after caller canceled: %v", err)
	}
}

func TestUncachedDirectoryBacksOffAfterFetchFailure(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})}
	d := Directory{URL: "https://registered.example/keys", Client: client}
	for range 2 {
		if _, err := d.Lookup(httptest.NewRequest("GET", "/catalog", nil), "first"); err == nil {
			t.Fatal("accepted a key while the directory was unavailable")
		}
	}
	if calls != 1 {
		t.Fatalf("expected one failed fetch during backoff, got %d", calls)
	}
}
