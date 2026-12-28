defmodule WsGateway.Messages do
  alias Olekara.Chat.V1.Message
  alias WsGateway.{Bus, Fault, Id}

  @max_payload 65_536
  @topics %{"direct" => "messages", "group" => "messages", "broadcast" => "broadcast"}

  @doc "Takes the sender and the chat from the socket, never from the body."
  @spec parse(map(), %{chat_id: Id.t(), user_id: Id.t()}) ::
          {:ok, Message.t()} | {:error, Fault.t()}
  def parse(%{"msg_id" => msg_id, "payload" => encoded}, assigns) when is_binary(encoded) do
    with true <- Id.valid?(msg_id),
         {:ok, payload} when byte_size(payload) in 1..@max_payload <- Base.decode64(encoded) do
      {:ok,
       %Message{
         msg_id: msg_id,
         chat_id: assigns.chat_id,
         sender_id: assigns.user_id,
         payload: payload,
         created_at: Google.Protobuf.from_datetime(DateTime.utc_now(:millisecond))
       }}
    else
      _invalid -> {:error, Fault.request_invalid()}
    end
  end

  def parse(_body, _assigns), do: {:error, Fault.request_invalid()}

  @spec produce(Message.t(), kind :: String.t()) :: :ok | {:error, Fault.t()}
  def produce(message, kind) do
    case Bus.produce(@topics[kind], message.chat_id, Message.encode(message)) do
      :ok -> :ok
      {:error, _reason} -> {:error, Fault.bus_unavailable()}
    end
  end

  @spec body(Message.t()) :: map()
  def body(message) do
    %{
      seq: message.seq,
      msg_id: message.msg_id,
      sender_id: message.sender_id,
      payload: Base.encode64(message.payload),
      created_at:
        message.created_at |> Google.Protobuf.to_datetime() |> DateTime.truncate(:millisecond)
    }
  end
end
