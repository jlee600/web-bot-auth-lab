package main

import (
	"crypto/ed25519"
	"fmt"
	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"time"
)

func check(r *lab.Replica, id string, key ed25519.PrivateKey, want int, identity, decision string) error {
	status, body, header, e := lab.Request(r.URL, id, key)
	if e != nil {
		return e
	}
	if status != want || (status == 200 && body != identity) || header != decision {
		return fmt.Errorf("got %d %q %q, expected %d %q %q", status, body, header, want, identity, decision)
	}
	return nil
}
func (s *session) demo() error {
	a, b := s.start("quota", 1, 2, false), s.start("quota", 1, 2, false)
	k := s.site.Key("first")
	for i, r := range []*lab.Replica{a, b, a} {
		code := 200
		if i == 2 {
			code = 429
		}
		if e := check(r, "first", k, code, lab.Agent, ""); e != nil {
			return e
		}
	}
	fmt.Println("Shared quota: 200, 200, 429 across two processes")
	r := s.start("observe", 1, 1, true)
	for _, h := range []string{"", "would-limit"} {
		if e := check(r, "first", k, 200, lab.Agent, h); e != nil {
			return e
		}
	}
	fmt.Println("Shadow mode: the over-quota request reached the origin")
	r = s.start("rotation", 1, 100, false)
	if e := check(r, "first", k, 200, lab.Agent, ""); e != nil {
		return e
	}
	s.site.Add("second")
	time.Sleep(1100 * time.Millisecond)
	k2 := s.site.Key("second")
	if e := check(r, "second", k2, 200, lab.Agent, ""); e != nil {
		return e
	}
	s.site.Remove("first")
	time.Sleep(1100 * time.Millisecond)
	if e := check(r, "first", k, 200, "anonymous", ""); e != nil {
		return e
	}
	s.site.Down.Store(true)
	time.Sleep(1100 * time.Millisecond)
	if e := check(r, "second", k2, 200, "anonymous", ""); e != nil {
		return e
	}
	fmt.Println("Rotation: replacement key verified; retired key and unavailable directory received anonymous policy")
	dead, e := s.site.Start(s.binary, "127.0.0.1:0", s.ns, 1, 1, false)
	if e != nil {
		return e
	}
	defer dead.Close()
	if e := check(dead, "", nil, 503, "", ""); e != nil {
		return e
	}
	fmt.Println("Unavailable quota store: 503")
	return nil
}
