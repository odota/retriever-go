package config

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration for the retriever service.
type Config struct {
	Port                string
	NodeEnv             string
	Provider            string
	RetrieverSecret     string
	RetrieverNumAccount int
	ServiceRegistryHost string
	SteamUser           string
	SteamPass           string
}

// Load reads optional GCE metadata, optional .env file, and environment variables.
// Existing process environment variables take precedence over .env values.
func Load() (*Config, error) {
	if _, err := os.Stat(".env"); os.IsNotExist(err) && os.Getenv("PROVIDER") == "gce" {
		if err := fetchGCEEnv(".env"); err != nil {
			return nil, fmt.Errorf("failed to download GCE config: %w", err)
		}
	}

	_ = loadDotEnv(".env")

	port := getenvDefault("PORT", "")
	if port == "" {
		port = getenvDefault("RETRIEVER_PORT", "5100")
	}

	numAccounts := 10
	if raw := os.Getenv("RETRIEVER_NUM_ACCOUNTS"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			numAccounts = n
		}
	}

	return &Config{
		Port:                port,
		NodeEnv:             getenvDefault("NODE_ENV", "development"),
		Provider:            os.Getenv("PROVIDER"),
		RetrieverSecret:     os.Getenv("RETRIEVER_SECRET"),
		RetrieverNumAccount: numAccounts,
		ServiceRegistryHost: os.Getenv("SERVICE_REGISTRY_HOST"),
		SteamUser:           os.Getenv("STEAM_USER"),
		SteamPass:           os.Getenv("STEAM_PASS"),
	}, nil
}

func getenvDefault(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func fetchGCEEnv(destPath string) error {
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(
		http.MethodGet,
		"http://metadata.google.internal/computeMetadata/v1/project/attributes/env",
		nil,
	)
	if err != nil {
		return err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("metadata server returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, data, 0o600)
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
	return scanner.Err()
}
