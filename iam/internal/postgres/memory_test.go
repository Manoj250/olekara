package postgres_test

import (
	"testing"

	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/iam/internal/postgres"
)

func TestMemoryKeepsTheStoreContract(t *testing.T) {
	t.Parallel()
	iamtest.RunStore(t, postgres.NewMemory())
}
