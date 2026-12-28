package bus_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/chat"
)

func TestADroppedRecordIsLoggedByPlaceAndNotByContent(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	record := bus.Record{Topic: "messages", Partition: 3, Offset: 7, Value: []byte("not protobuf")}
	_, err := chat.DecodeMessage(record.Value)
	bus.LogDropped(t.Context(), slog.New(slog.NewJSONHandler(&output, nil)), record, err)

	var line map[string]any
	if err := json.Unmarshal(output.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]any{
		"level": "ERROR", "code": "RECORD_INVALID", "topic": "messages", "partition": 3.0, "offset": 7.0,
	} {
		if line[field] != want {
			t.Errorf("%s = %v, want %v", field, line[field], want)
		}
	}
	if bytes.Contains(output.Bytes(), record.Value) {
		t.Errorf("the log holds the content: %s", output.String())
	}
}
