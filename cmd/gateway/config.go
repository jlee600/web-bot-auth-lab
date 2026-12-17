package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/gateway"
)

type registration struct {
	Agent, Directory string
	Limit            int
}

type config struct {
	Listen, Upstream, Redis, CA, Namespace string
	WindowSeconds, CacheSeconds, Anonymous int
	Shadow                                 bool
	QuotaAlgorithm                         string
	ReplayProtection                       bool
	StaleCacheSeconds                      int
	QuotaOnError                           string
	AdminListen, TraceEndpoint             string
	TraceSampleRate                        *float64
	Bots                                   []registration

	limiter      gateway.Limiter
	upstreamURL  *url.URL
	directoryTLS *tls.Config
}

func loadConfig(path string) (config, error) {
	file, err := os.Open(path)
	if err != nil {
		return config{}, err
	}
	defer file.Close()

	var cfg config
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return config{}, fmt.Errorf("%s: expected one JSON object", path)
	}
	if err := cfg.validate(); err != nil {
		return config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func (cfg *config) validate() error {
	if !validAddress(cfg.Listen) {
		return fmt.Errorf("Listen must be a host and port")
	}
	if cfg.AdminListen != "" && !validAddress(cfg.AdminListen) {
		return fmt.Errorf("AdminListen must be a host and port")
	}
	if cfg.TraceEndpoint != "" {
		if _, err := parseHTTPURL(cfg.TraceEndpoint); err != nil {
			return fmt.Errorf("TraceEndpoint: %w", err)
		}
	}
	if cfg.TraceSampleRate != nil && (*cfg.TraceSampleRate < 0 || *cfg.TraceSampleRate > 1) {
		return fmt.Errorf("TraceSampleRate must be between 0 and 1")
	}
	if !validAddress(cfg.Redis) {
		return fmt.Errorf("Redis must be a host and port")
	}
	if strings.TrimSpace(cfg.Namespace) == "" {
		return fmt.Errorf("Namespace must not be empty")
	}
	maxSeconds := int64(math.MaxInt64) / int64(time.Second)
	if cfg.WindowSeconds < 1 || int64(cfg.WindowSeconds) > maxSeconds {
		return fmt.Errorf("WindowSeconds must be a positive duration")
	}
	if cfg.CacheSeconds < 0 || int64(cfg.CacheSeconds) > maxSeconds {
		return fmt.Errorf("CacheSeconds must be a nonnegative duration")
	}
	if cfg.StaleCacheSeconds < 0 || int64(cfg.StaleCacheSeconds) > maxSeconds ||
		(cfg.StaleCacheSeconds > 0 && cfg.CacheSeconds == 0) {
		return fmt.Errorf("StaleCacheSeconds requires a positive cache duration and cannot be negative")
	}
	switch cfg.QuotaOnError {
	case "", "closed", "anonymous":
	default:
		return fmt.Errorf("QuotaOnError must be closed or anonymous")
	}
	if cfg.Anonymous < 1 {
		return fmt.Errorf("Anonymous must be a positive quota")
	}

	limiter, err := gateway.ParseLimiter(cfg.QuotaAlgorithm)
	if err != nil {
		return err
	}
	cfg.limiter = limiter
	if limiter != gateway.FixedWindow && (cfg.WindowSeconds > 3600 || cfg.Anonymous > 1_000_000) {
		return fmt.Errorf("token bucket and GCRA require a window of at most one hour and limits of at most 1000000")
	}

	upstream, err := parseHTTPURL(cfg.Upstream)
	if err != nil {
		return fmt.Errorf("Upstream: %w", err)
	}
	cfg.upstreamURL = upstream

	seen := make(map[string]bool, len(cfg.Bots))
	for i, bot := range cfg.Bots {
		agent, err := parseHTTPURL(bot.Agent)
		if err != nil || agent.Scheme != "https" || !validAgentField(bot.Agent) {
			return fmt.Errorf("Bots[%d].Agent must be an HTTPS URL usable as a signature field", i)
		}
		directory, err := parseHTTPURL(bot.Directory)
		if err != nil || directory.Scheme != "https" {
			return fmt.Errorf("Bots[%d].Directory must be an HTTPS URL", i)
		}
		if bot.Limit < 1 || (limiter != gateway.FixedWindow && bot.Limit > 1_000_000) {
			return fmt.Errorf("Bots[%d].Limit is outside the range for %s", i, limiter)
		}
		if seen[bot.Agent] {
			return fmt.Errorf("Bots[%d].Agent duplicates an earlier registration", i)
		}
		seen[bot.Agent] = true
	}

	if cfg.CA != "" {
		pem, err := os.ReadFile(cfg.CA)
		if err != nil {
			return fmt.Errorf("CA: %w", err)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return fmt.Errorf("CA must contain at least one PEM certificate")
		}
		cfg.directoryTLS = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return nil
}

func validAddress(address string) bool {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	_, err = strconv.ParseUint(port, 10, 16)
	return err == nil
}

func parseHTTPURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("expected an HTTP or HTTPS URL without credentials or a fragment")
	}
	return parsed, nil
}

func validAgentField(value string) bool {
	for _, char := range value {
		if char < 0x21 || char > 0x7e || char == '"' || char == '\\' {
			return false
		}
	}
	return true
}
