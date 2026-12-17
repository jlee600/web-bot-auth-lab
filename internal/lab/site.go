// Package lab owns the local services used by the demo and measurements.
package lab

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const Agent = "https://catalog.example"

type Site struct {
	Dir, Origin *httptest.Server
	Root        string
	Queries     atomic.Int64
	DelayMS     atomic.Int64
	Down        atomic.Bool
	mu          sync.RWMutex
	keys        map[string]ed25519.PrivateKey
}

func NewSite(root string) (*Site, error) {
	s := &Site{Root: root, keys: map[string]ed25519.PrivateKey{}}
	s.Add("first")
	s.Dir = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Queries.Add(1)
		time.Sleep(time.Duration(s.DelayMS.Load()) * time.Millisecond)
		if s.Down.Load() {
			http.Error(w, "unavailable", 503)
			return
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		keys := []map[string]string{}
		for id, priv := range s.keys {
			keys = append(keys, map[string]string{"kty": "OKP", "crv": "Ed25519", "kid": id, "x": base64.RawURLEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))})
		}
		json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	s.Origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Verified-Bot")
		if id == "" {
			id = "anonymous"
		}
		fmt.Fprint(w, id)
	}))
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Dir.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(root, "directory.pem"), cert, 0600); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
func (s *Site) Add(id string) {
	_, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		panic(e)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[id] = priv
}
func (s *Site) Key(id string) ed25519.PrivateKey {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.keys[id]
}
func (s *Site) Remove(id string) { s.mu.Lock(); defer s.mu.Unlock(); delete(s.keys, id) }
func (s *Site) Close()           { s.Dir.Close(); s.Origin.Close() }
