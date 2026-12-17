package main

import (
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
	namespace := cfg.Namespace + ":enforce"
	if cfg.Shadow {
		namespace = cfg.Namespace + ":shadow"
	}
	window := time.Duration(cfg.WindowSeconds) * time.Second
	policy := gateway.Policy{
		Allow: gateway.RedisLimiter(store, namespace, window, cfg.limiter), Anonymous: cfg.Anonymous,
		Shadow: cfg.Shadow, QuotaFailOpen: cfg.QuotaOnError == "anonymous", Bots: make(map[string]gateway.Bot, len(cfg.Bots)),
	}
	if cfg.ReplayProtection {
		policy.Remember = gateway.RedisReplay(store, namespace)
	}
	for _, bot := range cfg.Bots {
		directory := &gateway.Directory{
			URL: bot.Directory, Client: directoryClient, TTL: time.Duration(cfg.CacheSeconds) * time.Second,
			StaleTTL: time.Duration(cfg.StaleCacheSeconds) * time.Second,
		}
		policy.Bots[fmt.Sprintf("sig1=%q", bot.Agent)] = gateway.Bot{
			Agent: bot.Agent, Lookup: directory.Lookup, Limit: bot.Limit,
		}
	}
	server := &http.Server{
		Addr: cfg.Listen, Handler: policy.Handler(cfg.upstreamURL),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384,
	}
	log.Printf("listening on %s", cfg.Listen)
	if profilePath == "" {
		return server.ListenAndServe()
	}
	return serveWithProfile(server, profilePath)
}

func serveWithProfile(server *http.Server, path string) error {
	profile, err := os.Create(path)
	if err != nil {
		return err
	}
	defer profile.Close()
	if err := pprof.StartCPUProfile(profile); err != nil {
		return err
	}
	defer pprof.StopCPUProfile()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-stop:
			_ = server.Close()
		case <-done:
		}
	}()
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}
