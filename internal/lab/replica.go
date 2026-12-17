package lab

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/gateway"
)

type Replica struct {
	URL      string
	cmd      *exec.Cmd
	profiled bool
}

func availableAddress() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer listener.Close()
	return listener.Addr().String(), nil
}

func (s *Site) Start(bin, redis, namespace string, ttl, quota int, shadow bool) (*Replica, error) {
	return s.StartGateway(bin, redis, namespace, GatewayOptions{
		CacheSeconds: ttl, WindowSeconds: 60, BotLimit: quota, AnonymousLimit: quota, Shadow: shadow,
	})
}

type GatewayOptions struct {
	CacheSeconds, WindowSeconds, BotLimit, AnonymousLimit int
	Shadow                                                bool
	Profile                                               string
	QuotaAlgorithm                                        string
	ReplayProtection                                      bool
	StaleCacheSeconds                                     int
	QuotaOnError                                          string
}

func (s *Site) StartGateway(bin, redis, namespace string, settings GatewayOptions) (*Replica, error) {
	addr, e := availableAddress()
	if e != nil {
		return nil, e
	}
	cfg := map[string]any{
		"Listen": addr, "Upstream": s.Origin.URL, "Redis": redis, "Namespace": namespace,
		"WindowSeconds": settings.WindowSeconds, "CacheSeconds": settings.CacheSeconds,
		"Anonymous": settings.AnonymousLimit, "Shadow": settings.Shadow, "QuotaAlgorithm": settings.QuotaAlgorithm,
		"ReplayProtection": settings.ReplayProtection, "StaleCacheSeconds": settings.StaleCacheSeconds,
		"QuotaOnError": settings.QuotaOnError,
		"CA":           filepath.Join(s.Root, "directory.pem"),
		"Bots":         []map[string]any{{"Agent": Agent, "Directory": s.Dir.URL, "Limit": settings.BotLimit}},
	}
	data, e := json.Marshal(cfg)
	if e != nil {
		return nil, e
	}
	file := filepath.Join(s.Root, fmt.Sprintf("gateway-%s.json", addr))
	if e = os.WriteFile(file, data, 0600); e != nil {
		return nil, e
	}
	args := []string{"serve", "-config", file}
	if settings.Profile != "" {
		args = append(args, "-cpu-profile", settings.Profile)
	}
	return startReplica(addr, bin, settings.Profile != "", args...)
}

func (s *Site) StartBaseline(bin string) (*Replica, error) {
	addr, err := availableAddress()
	if err != nil {
		return nil, err
	}
	return startReplica(addr, bin, false, "-mode", "baseline", "-listen", addr, "-upstream", s.Origin.URL)
}

func startReplica(addr, bin string, profiled bool, args ...string) (*Replica, error) {
	cmd := exec.Command(bin, args...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := &Replica{URL: "http://" + addr, cmd: cmd, profiled: profiled}
	for i := 0; i < 100; i++ {
		conn, e := net.DialTimeout("tcp", addr, 30*time.Millisecond)
		if e == nil {
			conn.Close()
			return r, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.Close()
	return nil, fmt.Errorf("replica did not listen on %s", addr)
}
func (r *Replica) Close() time.Duration {
	if r.profiled && r.cmd.Process.Signal(syscall.SIGTERM) == nil {
		done := make(chan struct{})
		go func() {
			_ = r.cmd.Wait()
			close(done)
		}()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			_ = r.cmd.Process.Kill()
			<-done
		}
	} else {
		_ = r.cmd.Process.Kill()
		_ = r.cmd.Wait()
	}
	if state := r.cmd.ProcessState; state != nil {
		return state.UserTime() + state.SystemTime()
	}
	return 0
}

var Client = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		DialContext:  (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		MaxIdleConns: 256, MaxIdleConnsPerHost: 128, IdleConnTimeout: 30 * time.Second,
	},
}

func Request(url, id string, key ed25519.PrivateKey) (int, string, string, error) {
	return SignedRequest(url, id, key, time.Now(), "")
}

func SignedRequest(url, id string, key ed25519.PrivateKey, signedAt time.Time, nonce string) (int, string, string, error) {
	r, e := http.NewRequest("GET", url+"/catalog", nil)
	if e != nil {
		return 0, "", "", e
	}
	if key != nil {
		if nonce == "" {
			gateway.Sign(r, Agent, id, key, signedAt)
		} else {
			// Use one logical authority when exercising a request across replicas.
			r.Host = "gateway.example"
			if err := gateway.SignWithNonce(r, Agent, id, key, signedAt, nonce); err != nil {
				return 0, "", "", err
			}
		}
	}
	res, e := Client.Do(r)
	if e != nil {
		return 0, "", "", e
	}
	defer res.Body.Close()
	body, e := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header.Get("X-Bot-Decision"), e
}
