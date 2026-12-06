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

func TestLoadValidation(t *testing.T) {
	cases := map[string][]string{
		"missing endpoint": {"--rgw.access-key", "AK", "--rgw.secret-key", "SK"},
		"missing keys":     {"--rgw.endpoint", "https://rgw.local"},
		"no collectors":    {"--rgw.endpoint", "https://rgw.local", "--rgw.access-key", "AK", "--rgw.secret-key", "SK", "--collectors.enabled", ""},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(args); err == nil {
				t.Errorf("expected validation error for %q", name)
			}
		})
	}
}
