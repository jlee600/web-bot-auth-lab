package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/pprof"
	"strings"
	"syscall"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/gateway"
	"github.com/redis/go-redis/v9"
)

func usage(w io.Writer) {
	fmt.Fprintln(w, `Bot Identity Gateway

Usage:
  gateway serve    [-config gateway.json] [-cpu-profile FILE]
  gateway validate [-config gateway.json]
  gateway help

serve starts the reverse proxy.
validate checks the configuration and optional CA file without opening a network connection.`)
}

func run(args []string, stdout, stderr io.Writer) error {
	command := "serve"
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			usage(stdout)
			return nil
		case "serve", "validate":
			command, args = args[0], args[1:]
		default:
			// Keep the original `gateway -config file` invocation working.
			if !strings.HasPrefix(args[0], "-") {
				return fmt.Errorf("unknown command %q; see 'gateway help'", args[0])
			}
		}
	}

	flags := flag.NewFlagSet("gateway "+command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("config", "gateway.json", "path to the gateway configuration")
	var profilePath string
	if command == "serve" {
		flags.StringVar(&profilePath, "cpu-profile", "", "write a local CPU profile on exit")
	}
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: gateway %s [-config gateway.json]\n", command)
		flags.SetOutput(stderr)
		flags.PrintDefaults()
		flags.SetOutput(io.Discard)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("%s takes no positional arguments", command)
	}

	cfg, err := loadConfig(*path)
	if err != nil {
		return err
	}
	if command == "validate" {
		mode := "enforcement"
		if cfg.Shadow {
			mode = "shadow"
		}
		fmt.Fprintf(stdout, "Valid configuration (%s mode, bot count %d).\n", mode, len(cfg.Bots))
		return nil
	}
	return serve(cfg, profilePath)
}

func serve(cfg config, profilePath string) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	if cfg.directoryTLS != nil {
		transport.TLSClientConfig = cfg.directoryTLS
	}
	directoryClient := &http.Client{Timeout: 2 * time.Second, Transport: transport}

	store := redis.NewClient(&redis.Options{
		Addr: cfg.Redis, DialTimeout: time.Second, ReadTimeout: time.Second,
		WriteTimeout: time.Second, MaxRetries: -1,
	})
	defer store.Close()
	t, err := newTelemetry(cfg)
	if err != nil {
		return fmt.Errorf("configure telemetry: %w", err)
	}
	defer t.close()
	namespace := cfg.Namespace + ":enforce"
	if cfg.Shadow {
		namespace = cfg.Namespace + ":shadow"
	}
	window := time.Duration(cfg.WindowSeconds) * time.Second
	policy := gateway.Policy{
		Allow: gateway.RedisLimiter(store, namespace, window, cfg.limiter), Anonymous: cfg.Anonymous,
		Shadow: cfg.Shadow, QuotaFailOpen: cfg.QuotaOnError == "anonymous", Bots: make(map[string]gateway.Bot, len(cfg.Bots)),
	}
	if t.registry != nil {
		policy.ObserveDecision = t.observeDecision
	}
	if t.provider != nil {
		policy.TraceStage = t.stage
	}
	if cfg.ReplayProtection {
		policy.Remember = gateway.RedisReplay(store, namespace)
	}
	for _, bot := range cfg.Bots {
		directory := &gateway.Directory{
			URL: bot.Directory, Client: directoryClient, TTL: time.Duration(cfg.CacheSeconds) * time.Second,
			StaleTTL: time.Duration(cfg.StaleCacheSeconds) * time.Second,
		}
		if t.registry != nil {
			directory.Observe = t.observeDirectory
		}
		directory.TraceStage = policy.TraceStage
		policy.Bots[fmt.Sprintf("sig1=%q", bot.Agent)] = gateway.Bot{
			Agent: bot.Agent, Lookup: directory.Lookup, Limit: bot.Limit,
		}
	}
	server := &http.Server{
		Addr: cfg.Listen, Handler: t.observeRequests(policy.Handler(cfg.upstreamURL)),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384,
	}
	servers := []*http.Server{server}
	if cfg.AdminListen != "" {
		servers = append(servers, &http.Server{
			Addr: cfg.AdminListen, Handler: t.adminHandler(store, !policy.QuotaFailOpen || cfg.ReplayProtection),
			ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		})
	}
	if profilePath != "" {
		profile, err := os.Create(profilePath)
		if err != nil {
			return err
		}
		defer profile.Close()
		if err := pprof.StartCPUProfile(profile); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}
	return runServers(servers)
}

func runServers(servers []*http.Server) error {
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	result := make(chan error, len(servers))
	for _, server := range servers {
		go func() {
			log.Printf("listening on %s", server.Addr)
			result <- server.ListenAndServe()
		}()
	}
	var serveErr error
	select {
	case <-stop.Done():
	case serveErr = <-result:
	}
	ctx, complete := context.WithTimeout(context.Background(), 2*time.Second)
	defer complete()
	for _, server := range servers {
		if err := server.Shutdown(ctx); err != nil {
			_ = server.Close()
		}
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}
