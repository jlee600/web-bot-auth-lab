package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleConfig = `{
  "Listen": "127.0.0.1:8080",
  "Upstream": "http://origin.example:9000",
  "Redis": "redis.example:6379",
  "Namespace": "catalog",
  "WindowSeconds": 60,
  "CacheSeconds": 30,
  "Anonymous": 20,
  "Bots": [{"Agent": "https://bot.example", "Directory": "https://bot.example/keys", "Limit": 100}]
}`

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway.json")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateCommand(t *testing.T) {
	path := writeConfig(t, exampleConfig)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"validate", "-config", path}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "Valid configuration") || stderr.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestConfigurationErrors(t *testing.T) {
	tests := []struct{ name, config, message string }{
		{"typo", strings.Replace(exampleConfig, "CacheSeconds", "CacheSecond", 1), "unknown field"},
		{"anonymous quota", strings.Replace(exampleConfig, `"Anonymous": 20`, `"Anonymous": 0`, 1), "Anonymous"},
		{"directory scheme", strings.Replace(exampleConfig, "https://bot.example/keys", "http://bot.example/keys", 1), "Bots[0].Directory"},
		{"trailing data", exampleConfig + " {}", "expected one JSON object"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfig(t, test.config)
			var stdout, stderr bytes.Buffer
			err := run([]string{"validate", "-config", path}, &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("got %v, want an error containing %q", err, test.message)
			}
			if stdout.Len() != 0 {
				t.Fatal("invalid configuration printed a success message")
			}
		})
	}
}
