package postgres_test

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/iam/internal/postgres"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

// No fake can vouch for SQL, so only cluster/test.sh runs this.
func TestRealPostgresKeepsTheStoreContract(t *testing.T) {
	t.Parallel()
	url := servicetest.Real(t, "TEST_DATABASE_URL")
	conn, err := pgx.Connect(t.Context(), url)
	must(t, err)
	schema, err := os.ReadFile("schema.sql")
	must(t, err)
	space := fmt.Sprintf("test_%d", os.Getpid())
	_, err = conn.Exec(t.Context(),
		"CREATE SCHEMA "+space+"; SET search_path TO "+space+";"+string(schema))
	must(t, err)
	must(t, conn.Close(t.Context()))
	store, err := postgres.Connect(t.Context(), postgres.Config{
		URL: url + "&search_path=" + space, Timeout: time.Second,
	})
	must(t, err)
	t.Cleanup(store.Close)
	iamtest.RunStore(t, store)
}

func TestOurTypesSurviveTheWireFormat(t *testing.T) {
	t.Parallel()
	types := pgtype.NewMap()
	postgres.RegisterTypes(types)
	id, now := uuid.NewV7(), time.UnixMilli(1_800_000_000_000).UTC()
	for name, check := range map[string]struct {
		oid  uint32
		sent any
		into any
	}{
		"uuid":   {pgtype.UUIDOID, id, new(uuid.UUID)},
		"uuids":  {pgtype.UUIDArrayOID, []uuid.UUID{id, uuid.Nil()}, new([]uuid.UUID)},
		"time":   {pgtype.TimestamptzOID, now, new(time.Time)},
		"times":  {pgtype.TimestamptzArrayOID, []time.Time{now}, new([]time.Time)},
		"kind":   {pgtype.TextOID, iam.KindGroup, new(iam.Kind)},
		"hash":   {pgtype.ByteaOID, []byte{0, 1}, new([]byte)},
		"hashes": {pgtype.ByteaArrayOID, [][]byte{{0, 1}}, new([][]byte)},
	} {
		format := types.FormatCodeForOID(check.oid)
		wire, err := types.Encode(check.oid, format, check.sent, nil)
		if err != nil {
			t.Errorf("%s: encode: %v", name, err)

			continue
		}
		if err := types.Scan(check.oid, format, wire, check.into); err != nil {
			t.Errorf("%s: scan: %v", name, err)
		}
		if got := reflect.ValueOf(check.into).Elem().Interface(); !reflect.DeepEqual(got, check.sent) {
			t.Errorf("%s: got %v, want %v", name, got, check.sent)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
