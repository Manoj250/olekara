package iamclient_test

import (
	"testing"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/libs/go/iamclient/iamclienttest"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	t.Parallel()
	iamclienttest.Run(t, func(*testing.T) iamclienttest.World {
		memory := iamclient.NewMemory()

		return iamclienttest.World{
			IAM: memory, LogIn: memory.LogIn, Chat: memory.AddChat,
			Block: func(chatID, _, _ uuid.UUID) { memory.Block(chatID) },
		}
	})
}
