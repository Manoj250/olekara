package main

import (
	"strings"
	"testing"

	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

func failures(values map[string]string) string {
	env := servicetest.Env(values)
	load(env)
	if err := env.Err(); err != nil {
		return err.Error()
	}

	return ""
}

func TestIAMRefusesToStartWithoutItsSecretsAndStores(t *testing.T) {
	t.Parallel()
	got := failures(nil)
	for _, name := range []string{"SERVICE_API_KEY", "DATABASE_URL", "REDIS_NODES"} {
		if !strings.Contains(got, name) {
			t.Errorf("failures = %q, want them to name %s", got, name)
		}
	}
}

func TestOnlyKnownStoresAndKindsAreAccepted(t *testing.T) {
	t.Parallel()
	valid := map[string]string{
		"SERVICE_API_KEY": "key", "REDIS_NODES": "redis:6379", "IDENTITY_STORE": "memory",
	}
	if got := failures(valid); got != "" {
		t.Fatalf("failures = %q, want none", got)
	}
	for name, value := range map[string]string{
		"IDENTITY_STORE": "mongo", "CHAT_KINDS": "group,channel",
	} {
		settings := map[string]string{name: value}
		for key, value := range valid {
			if _, ok := settings[key]; !ok {
				settings[key] = value
			}
		}
		if got := failures(settings); !strings.Contains(got, name) {
			t.Errorf("%s=%s: failures = %q", name, value, got)
		}
	}
}
