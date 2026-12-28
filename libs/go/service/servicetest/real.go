package servicetest

import (
	"os"
	"testing"
)

// Real returns the address of a real store, and skips the test when there is none.
func Real(t *testing.T, name string) string {
	t.Helper()
	address := os.Getenv(name)
	if address == "" {
		t.Skip(name + " is not set")
	}

	return address
}
