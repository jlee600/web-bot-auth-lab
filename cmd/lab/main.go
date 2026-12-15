package main

import (
	"flag"
	"fmt"
	"github.com/jlee600/web-bot-auth-lab/internal/lab"
	"log"
	"os"
	"path/filepath"
	"time"
)

type session struct {
	site              *lab.Site
	binary, redis, ns string
	replicas          []*lab.Replica
}

func (s *session) start(group string, ttl, quota int, shadow bool) *lab.Replica {
	r, e := s.site.Start(s.binary, s.redis, s.ns+":"+group, ttl, quota, shadow)
	if e != nil {
		panic(e)
	}
	s.replicas = append(s.replicas, r)
	return r
}
func execute() error {
	redis := flag.String("redis", "127.0.0.1:6379", "Redis address")
	mode := flag.String("mode", "demo", "demo or bench")
	flag.Parse()
	root, e := os.MkdirTemp("", "bot-lab-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	site, e := lab.NewSite(root)
	if e != nil {
		return e
	}
	defer site.Close()
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	s := session{site: site, binary: filepath.Join(filepath.Dir(exe), "gateway"), redis: *redis, ns: fmt.Sprintf("lab-%d", time.Now().UnixNano())}
	defer func() {
		for _, r := range s.replicas {
			r.Close()
		}
	}()
	switch *mode {
	case "demo":
		return s.demo()
	case "bench":
		return s.bench()
	default:
		return fmt.Errorf("unknown mode %q", *mode)
	}
}
func main() {
	if e := execute(); e != nil {
		log.Fatal(e)
	}
}
