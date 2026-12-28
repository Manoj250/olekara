defmodule Olekara.Chat.V1.ReceiptKind do
  @moduledoc false

  use Protobuf,
    enum: true,
    full_name: "olekara.chat.v1.ReceiptKind",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :RECEIPT_KIND_UNSPECIFIED, 0
  field :RECEIPT_KIND_DELIVERED, 1
  field :RECEIPT_KIND_READ, 2
end

defmodule Olekara.Chat.V1.Message do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.Message",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :msg_id, 1, type: :string, json_name: "msgId"
  field :chat_id, 2, type: :string, json_name: "chatId"
  field :sender_id, 3, type: :string, json_name: "senderId"
  field :payload, 4, type: :bytes
  field :created_at, 5, type: Google.Protobuf.Timestamp, json_name: "createdAt"
  field :seq, 6, type: :int64
end

defmodule Olekara.Chat.V1.Receipt do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.Receipt",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :chat_id, 1, type: :string, json_name: "chatId"
  field :user_id, 2, type: :string, json_name: "userId"
  field :kind, 3, type: Olekara.Chat.V1.ReceiptKind, enum: true
  field :seq, 4, type: :int64
end

defmodule Olekara.Chat.V1.ChatEvent do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.ChatEvent",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  oneof :event, 0

  field :message, 1, type: Olekara.Chat.V1.Message, oneof: 0
  field :watermark, 2, type: Olekara.Chat.V1.Receipt, oneof: 0
end

defmodule Olekara.Chat.V1.Notify do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.Notify",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :chat_id, 1, type: :string, json_name: "chatId"
  field :seq, 2, type: :int64
end

defmodule Olekara.Chat.V1.ControlEvent do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.ControlEvent",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  oneof :event, 0

  field :session_revoked, 1,
    type: Olekara.Chat.V1.SessionRevoked,
    json_name: "sessionRevoked",
    oneof: 0

  field :access_changed, 2,
    type: Olekara.Chat.V1.AccessChanged,
    json_name: "accessChanged",
    oneof: 0
end

defmodule Olekara.Chat.V1.SessionRevoked do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.SessionRevoked",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :session_id, 1, type: :string, json_name: "sessionId"
end

defmodule Olekara.Chat.V1.AccessChanged do
  @moduledoc false

  use Protobuf,
    full_name: "olekara.chat.v1.AccessChanged",
    protoc_gen_elixir_version: "0.17.1",
    syntax: :proto3

  field :chat_id, 1, type: :string, json_name: "chatId"
end
