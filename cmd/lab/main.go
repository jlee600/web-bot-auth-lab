package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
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
	mode := flag.String("mode", "demo", "demo, bench, quota, limiters, replay, reliability, origin, or traffic")
	botLimit := flag.Int("bot-limit", 100, "signed bot requests allowed per quota window")
	anonymousLimit := flag.Int("anonymous-limit", 25, "anonymous requests allowed per quota window")
	attempts := flag.Int("attempts", 200, "requests sent per identity and replica in each quota window")
	window := flag.Int("window", 3, "quota window length in seconds")
	duration := flag.Int("duration", 2, "seconds of measured load per round")
	warmup := flag.Int("warmup", 0, "seconds of warmup per round")
	modes := flag.String("modes", "direct,proxy,uncached,cached", "comma-separated benchmark modes")
	rotation := flag.Bool("rotation", true, "include the key rotation run")
	profileDir := flag.String("profile-dir", "", "write diagnostic CPU profiles to a new directory")
	rates := flag.String("rates", "150", "comma-separated offered requests per second")
	rounds := flag.Int("rounds", 3, "benchmark rounds per rate")
	listen := flag.String("listen", "", "baseline listener")
	upstream := flag.String("upstream", "", "baseline upstream")
	flag.Parse()

	if *mode == "origin" {
		if *listen == "" {
			return fmt.Errorf("origin needs a listener")
		}
		return serveLabOrigin(*listen)
	}
	if *mode == "traffic" {
		rate, err := strconv.Atoi(*rates)
		if err != nil {
			return fmt.Errorf("traffic expects one offered rate")
		}
		return deploymentTraffic(*upstream, rate, *duration)
	}
	if *mode == "baseline" {
		target, err := url.Parse(*upstream)
		if err != nil || target.Host == "" || *listen == "" {
			return fmt.Errorf("baseline needs a listener and upstream")
		}
		server := &http.Server{
			Addr: *listen, Handler: httputil.NewSingleHostReverseProxy(target),
			ReadHeaderTimeout: 3 * time.Second,
		}
		return server.ListenAndServe()
	}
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
	case "reliability":
		return s.reliability()
	case "replay":
		if *attempts < 1 || *attempts > 1000 || *rounds < 1 || *rounds > 20 {
			return fmt.Errorf("replay check requires 1 to 1000 attempts and 1 to 20 rounds")
		}
		return s.checkReplay(*rounds, *attempts)
	case "limiters":
		if *rounds < 1 || *rounds > 20 || *window < 2 || *window > 60 || *attempts > 1000 ||
			*botLimit < 2 || *attempts <= *botLimit {
			return fmt.Errorf("limiter comparison requires 1 to 20 rounds, a 2 to 60 second window, and 3 to 1000 attempts exceeding the bot limit")
		}
		return s.compareLimiters(*rounds, *window, *attempts, *botLimit)
	case "quota":
		if *rounds < 1 || *rounds > 20 || *window < 1 || *window > 60 ||
			*attempts > 1000 || *botLimit < 1 || *anonymousLimit < 1 ||
			*attempts <= max(*botLimit, *anonymousLimit) {
			return fmt.Errorf("quota requires 1 to 20 rounds, a 1 to 60 second window, and attempts greater than both positive limits and at most 1000")
		}
		return s.measureQuota(*rounds, *window, *attempts, *botLimit, *anonymousLimit)
	case "demo":
		return s.demo()
	case "bench":
		var offered []int
		seenRates := make(map[int]bool)
		for _, value := range strings.Split(*rates, ",") {
			rate, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || rate < 1 || rate > 20000 {
				return fmt.Errorf("invalid offered rate %q (expected 1 to 20000)", value)
			}
			if seenRates[rate] {
				return fmt.Errorf("duplicate offered rate %d", rate)
			}
			seenRates[rate] = true
			offered = append(offered, rate)
		}
		if *rounds < 1 || *rounds > 20 {
			return fmt.Errorf("rounds must be between 1 and 20")
		}
		if *duration < 1 || *duration > 300 || *warmup < 0 || *warmup > 60 {
			return fmt.Errorf("duration must be between 1 and 300 seconds and warmup between 0 and 60 seconds")
		}
		for _, rate := range offered {
			if rate*max(*duration, *warmup) > maxSamples {
				return fmt.Errorf("rate and duration schedule more than %d requests per phase", maxSamples)
			}
		}
		selected := strings.Split(*modes, ",")
		seen := make(map[string]bool, len(selected))
		for i, name := range selected {
			name = strings.TrimSpace(name)
			switch name {
			case "direct", "proxy", "uncached", "cached":
			default:
				return fmt.Errorf("unknown benchmark mode %q", name)
			}
			if seen[name] {
				return fmt.Errorf("duplicate benchmark mode %q", name)
			}
			seen[name], selected[i] = true, name
		}
		if *profileDir != "" {
			profile, err := startDriverProfile(*profileDir)
			if err != nil {
				return err
			}
			defer profile.Close()
			defer pprof.StopCPUProfile()
		}
		return s.bench(exe, offered, *rounds, benchOptions{
			duration:   time.Duration(*duration) * time.Second,
			warmup:     time.Duration(*warmup) * time.Second,
			modes:      selected,
			rotation:   *rotation,
			profileDir: *profileDir,
		})
	default:
		return fmt.Errorf("unknown mode %q", *mode)
	}
}
func startDriverProfile(directory string) (*os.File, error) {
	if err := os.Mkdir(directory, 0700); err != nil {
		return nil, err
	}
	profile, err := os.Create(filepath.Join(directory, "driver.pprof"))
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(profile); err != nil {
		profile.Close()
		return nil, err
	}
	return profile, nil
}

func main() {
	if e := execute(); e != nil {
		log.Fatal(e)
	}
}
