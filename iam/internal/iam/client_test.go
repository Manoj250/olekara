package iam_test

import (
	"testing"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/iamclient/iamclienttest"
)

func TestOtherServicesGetWhatTheyRelyOn(t *testing.T) {
	t.Parallel()
	iamclienttest.Run(t, func(t *testing.T) iamclienttest.World {
		t.Helper()
		started := iamtest.Start(t)

		return iamclienttest.World{
			IAM: started.Client,
			LogIn: func() (string, uuid.UUID) {
				return started.LogIn(t, uuid.NewV7().String())
			},
			Chat: func(kind commonapi.ChatKind, users ...uuid.UUID) uuid.UUID {
				return started.Chat(t, iam.Kind(kind), users[0], users[1:]...)
			},
			Block: func(_, blocker, blocked uuid.UUID) {
				if err := started.Service.Block(t.Context(), blocker, blocked); err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}
