package main

import (
	"slices"
	"testing"

	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
	"github.com/Manoj250/olekara/message-writer/internal/writer"
)

func TestEveryTopicIsReadUnlessToldOtherwise(t *testing.T) {
	t.Parallel()
	env := servicetest.Env(nil)
	if got := loadTopics(env); !slices.Equal(got, []string{"messages", "broadcast"}) {
		t.Errorf("topics = %v, want both", got)
	}
	for value, valid := range map[string]bool{
		"broadcast": true, "receipts": false, "messages,messages": false,
	} {
		env := servicetest.Env(map[string]string{"TOPICS": value})
		loadTopics(env)
		if err := env.Err(); (err == nil) != valid {
			t.Errorf("TOPICS=%s: err = %v, want valid = %t", value, err, valid)
		}
	}
}

func TestOnlyBroadcastsNotifyNobody(t *testing.T) {
	t.Parallel()
	iam := iamclient.NewMemory()
	if notified("broadcast", iam) != (writer.Nobody{}) || notified("messages", iam) != iam {
		t.Error("broadcasts notify members, or messages do not")
	}
}
