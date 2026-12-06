package config

import (
	"testing"
	"time"
)

func TestLoadDefaultsAndFlags(t *testing.T) {
	cfg, err := Load([]string{
		"--rgw.endpoint", "https://rgw.local:8080/",
		"--rgw.access-key", "AK",
		"--rgw.secret-key", "SK",
		"--collectors.enabled", "buckets,accounts",
		"--collect.timeout", "20s",
		"--accounts.extra-ids", "acc1, acc2 ,,acc3",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Endpoint != "https://rgw.local:8080" {
		t.Errorf("endpoint trailing slash not trimmed: %q", cfg.Endpoint)
	}
	if !cfg.Collectors.Buckets || !cfg.Collectors.Accounts {
		t.Errorf("collectors not parsed: %+v", cfg.Collectors)
	}
	if cfg.Collectors.Users {
		t.Errorf("unexpected collectors enabled: %+v", cfg.Collectors)
	}
	if cfg.CollectTimeout != 20*time.Second {
		t.Errorf("collect timeout: got %v", cfg.CollectTimeout)
	}
	if got, want := cfg.ExtraAccountIDs, []string{"acc1", "acc2", "acc3"}; len(got) != len(want) {
		t.Fatalf("extra account ids: got %v want %v", got, want)
	}
}

func TestLoadVersionSkipsValidation(t *testing.T) {
	cfg, err := Load([]string{"--version"})
	if err != nil {
		t.Fatalf("Load(--version): %v", err)
	}
	if !cfg.ShowVersion {
		t.Fatal("expected ShowVersion=true")
	}
}

func TestLoadEnvVariables(t *testing.T) {
	t.Setenv("RADOSGW_ENDPOINT", "https://rgw.env:443/")
	t.Setenv("RADOSGW_ACCESS_KEY", "ENV_AK")
	t.Setenv("RADOSGW_SECRET_KEY", "ENV_SK")
	t.Setenv("RADOSGW_INSECURE_SKIP_VERIFY", "true")
	t.Setenv("RADOSGW_HTTP_TIMEOUT", "15s")
	t.Setenv("RADOSGW_MAX_ATTEMPTS", "5")
	t.Setenv("RADOSGW_RETRY_BACKOFF", "500ms")
	t.Setenv("COLLECT_INTERVAL", "2m")
	t.Setenv("COLLECT_TIMEOUT", "90s")
	t.Setenv("BUCKETS_MIN_SIZE_BYTES", "1024")
	t.Setenv("BUCKETS_MIN_OBJECTS", "10")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Endpoint != "https://rgw.env:443" {
		t.Errorf("endpoint = %q", cfg.Endpoint)
	}
	if !cfg.Insecure {
		t.Error("expected Insecure=true")
	}
	if cfg.HTTPTimeout != 15*time.Second {
		t.Errorf("HTTPTimeout = %v", cfg.HTTPTimeout)
	}
	if cfg.MaxAttempts != 5 {
		t.Errorf("MaxAttempts = %d", cfg.MaxAttempts)
	}
	if cfg.RetryBackoff != 500*time.Millisecond {
		t.Errorf("RetryBackoff = %v", cfg.RetryBackoff)
	}
	if cfg.CollectInterval != 2*time.Minute {
		t.Errorf("CollectInterval = %v", cfg.CollectInterval)
	}
	if cfg.CollectTimeout != 90*time.Second {
		t.Errorf("CollectTimeout = %v", cfg.CollectTimeout)
	}
	if cfg.BucketMinSizeBytes != 1024 || cfg.BucketMinObjects != 10 {
		t.Errorf("thresholds = (%d, %d)", cfg.BucketMinSizeBytes, cfg.BucketMinObjects)
	}
}

func TestLoadLegacyRGWEnvFallback(t *testing.T) {
	t.Setenv("RADOSGW_ENDPOINT", "https://rgw.env")
	t.Setenv("RADOSGW_ACCESS_KEY", "AK")
	t.Setenv("RADOSGW_SECRET_KEY", "SK")
	t.Setenv("RGW_MAX_ATTEMPTS", "4")
	t.Setenv("RGW_RETRY_BACKOFF", "100ms")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MaxAttempts != 4 || cfg.RetryBackoff != 100*time.Millisecond {
		t.Errorf("legacy fallback failed: attempts=%d backoff=%v", cfg.MaxAttempts, cfg.RetryBackoff)
	}
}

func TestLoadInvalidEnvReturnsError(t *testing.T) {
	t.Setenv("RADOSGW_ENDPOINT", "https://rgw.env")
	t.Setenv("RADOSGW_ACCESS_KEY", "AK")
	t.Setenv("RADOSGW_SECRET_KEY", "SK")
	t.Setenv("COLLECT_INTERVAL", "not-a-duration")

	if _, err := Load(nil); err == nil {
		t.Fatal("expected error for invalid COLLECT_INTERVAL")
	}
}

func TestLoadValidation(t *testing.T) {
	base := []string{"--rgw.endpoint", "https://rgw.local", "--rgw.access-key", "AK", "--rgw.secret-key", "SK"}
	cases := map[string][]string{
		"missing endpoint":  {"--rgw.access-key", "AK", "--rgw.secret-key", "SK"},
		"missing keys":      {"--rgw.endpoint", "https://rgw.local"},
		"no collectors":     append(append([]string{}, base...), "--collectors.enabled", ""),
		"unknown collector": append(append([]string{}, base...), "--collectors.enabled", "buckets,invalid"),
		"zero interval":     append(append([]string{}, base...), "--collect.interval", "0s"),
		"zero timeout":      append(append([]string{}, base...), "--collect.timeout", "0s"),
		"zero http timeout": append(append([]string{}, base...), "--rgw.http-timeout", "0s"),
		"zero attempts":     append(append([]string{}, base...), "--rgw.max-attempts", "0"),
		"bad telemetry":     append(append([]string{}, base...), "--web.telemetry-path", "metrics"),
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(args); err == nil {
				t.Errorf("expected validation error for %q", name)
			}
		})
	}
}
