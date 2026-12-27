package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	c := &Config{}
	c.JWT.Secret = "at-least-sixteen-chars-long-secret"
	c.Listen.Port = "8081"
	c.Mongo.URI = "mongodb://localhost:27017"

	if err := c.Validate(); err != nil {
		t.Fatalf("expected valid, got: %v", err)
	}

	c.JWT.Secret = "short"
	if err := c.Validate(); err == nil {
		t.Fatal("expected short-secret error")
	}
}

// TestLoadFixture verifies the shipped config.yml parses without touching the
// global singleton (MustLoad sync.Once would bite other tests).
func TestLoadFixture(t *testing.T) {
	// Walk up from the test file to find the repo's api/config.yml.
	path, err := findConfigYML()
	if err != nil {
		t.Skipf("config.yml not locatable: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if len(raw) == 0 {
		t.Fatalf("%s is empty", path)
	}

	// Sanity: the fixture should parse into a validator-friendly shape.
	// We inline a one-off parse via cleanenv.ReadConfig.
	c := &Config{}
	if err := readTestConfig(path, c); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if c.JWT.AccessTTL < time.Minute {
		t.Errorf("access TTL absurdly small: %v", c.JWT.AccessTTL)
	}
}

// TestLoadProdTemplate parses api/opscore.yml with its placeholders
// rendered the way deploy.yml renders them.
//
// This guards a failure mode the dev-config test can't see: the prod
// template quotes every value, so a field typed as a YAML list (or an int,
// or a duration) fails to unmarshal from `key: ""` and takes the whole API
// down at boot — after a green CI run. onec.allow_cidrs is a string for
// exactly this reason.
func TestLoadProdTemplate(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	var path string
	for i := 0; i < 5; i++ {
		candidate := filepath.Join(dir, "opscore.yml")
		if _, statErr := os.Stat(candidate); statErr == nil {
			path = candidate
			break
		}
		dir = filepath.Dir(dir)
	}
	if path == "" {
		t.Skip("opscore.yml not locatable")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	// Render placeholders the way CI does: empty for unset vars, plus real
	// values for the few fields that must parse as non-strings.
	values := map[string]string{
		"JWT_SECRET":       "at-least-sixteen-chars-long-secret",
		"JWT_ACCESS_TTL":   "15m",
		"JWT_REFRESH_TTL":  "720h",
		"PORT":             "8081",
		"MONGO_URI":        "mongodb://127.0.0.1:27017",
		"MONGO_DB":         "opscore",
		"SEED_ON_BOOT":     "false",
		"MAILER_ENABLED":   "false",
		"TIME_ZONE":        "Europe/Kyiv",
		"PUBLIC_URL":       "https://ops.example.com",
		"CORS_ORIGINS":     "https://ops.example.com",
		"ONEC_ENCODING":    "utf-8",
		"ONEC_ALLOW_CIDRS": "",     // the case that broke: empty scalar
		"MCP_ENABLED":      "true", // CI defaults it via ${MCP_ENABLED:-true}
	}
	rendered := string(raw)
	for k, v := range values {
		rendered = strings.ReplaceAll(rendered, "${"+k+"}", v)
	}
	// Anything still unsubstituted becomes empty, as CI's sed would leave it.
	rendered = placeholderRE.ReplaceAllString(rendered, "")

	tmp := filepath.Join(t.TempDir(), "opscore.yml")
	if err := os.WriteFile(tmp, []byte(rendered), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	c := &Config{}
	if err := readTestConfig(tmp, c); err != nil {
		t.Fatalf("parse rendered opscore.yml: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("rendered prod template is invalid: %v", err)
	}
}

var placeholderRE = regexp.MustCompile(`\$\{[A-Z_]+\}`)

func findConfigYML() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 5; i++ {
		candidate := filepath.Join(dir, "config.yml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", os.ErrNotExist
}
