package chat

import (
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func (m Message) Proto() *events.Message {
	return &events.Message{
		MsgId: m.MsgID.String(), ChatId: m.ChatID.String(), SenderId: m.SenderID.String(),
		Payload: m.Payload, CreatedAt: timestamppb.New(m.CreatedAt), Seq: m.Seq,
	}
}

func (m Message) Encode() []byte { return Marshal(m.Proto()) }

func DecodeMessage(value []byte) (Message, error) {
	var record events.Message
	if err := proto.Unmarshal(value, &record); err != nil {
		return Message{}, fault.ErrRecordInvalid.Wrap(err)
	}
	ids, err := parseIDs(record.GetChatId(), record.GetMsgId(), record.GetSenderId())
	if err != nil {
		return Message{}, err
	}

	return Message{
		ChatID: ids[0], MsgID: ids[1], SenderID: ids[2], Seq: record.GetSeq(),
		Payload: record.GetPayload(), CreatedAt: record.GetCreatedAt().AsTime(),
	}, nil
}

func (w Watermark) Receipt(kind events.ReceiptKind) *events.Receipt {
	seq := w.Delivered
	if kind == events.ReceiptKind_RECEIPT_KIND_READ {
		seq = w.Read
	}

	return &events.Receipt{
		ChatId: w.ChatID.String(), UserId: w.UserID.String(), Kind: kind, Seq: seq,
	}
}

func DecodeReceipt(value []byte) (Watermark, error) {
	var record events.Receipt
	if err := proto.Unmarshal(value, &record); err != nil {
		return Watermark{}, fault.ErrRecordInvalid.Wrap(err)
	}
	ids, err := parseIDs(record.GetChatId(), record.GetUserId())
	if err != nil {
		return Watermark{}, err
	}
	mark := Watermark{ChatID: ids[0], UserID: ids[1]}
	switch record.GetKind() {
	case events.ReceiptKind_RECEIPT_KIND_READ:
		return mark.Raise(Watermark{Read: record.GetSeq()}), nil
	case events.ReceiptKind_RECEIPT_KIND_DELIVERED:
		return mark.Raise(Watermark{Delivered: record.GetSeq()}), nil
	case events.ReceiptKind_RECEIPT_KIND_UNSPECIFIED:
	}

	return Watermark{}, fault.ErrRecordInvalid
}

// Marshal panics because our own messages fail to encode only through a bug.
func Marshal(message proto.Message) []byte {
	value, err := proto.Marshal(message)
	if err != nil {
		panic(err)
	}

	return value
}

func parseIDs(texts ...string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(texts))
	for i, text := range texts {
		id, err := uuid.Parse(text)
		if err != nil {
			return nil, fault.ErrRecordInvalid.Wrap(err)
		}
		ids[i] = id
	}

	return ids, nil
}
