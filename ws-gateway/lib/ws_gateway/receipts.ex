defmodule WsGateway.Receipts do
  alias Olekara.Chat.V1.Receipt
  alias WsGateway.{Bus, Fault, Id}

  @kinds %{"delivered" => :RECEIPT_KIND_DELIVERED, "read" => :RECEIPT_KIND_READ}
  @names Map.new(@kinds, fn {name, kind} -> {kind, name} end)

  @spec parse(map(), Id.t()) :: {:ok, Receipt.t()} | {:error, Fault.t()}
  def parse(%{"chat_id" => chat_id, "kind" => kind, "seq" => seq}, user_id)
      when is_map_key(@kinds, kind) and is_integer(seq) and seq > 0 do
    if Id.valid?(chat_id),
      do: {:ok, %Receipt{chat_id: chat_id, user_id: user_id, kind: @kinds[kind], seq: seq}},
      else: {:error, Fault.request_invalid()}
  end

  def parse(_body, _user_id), do: {:error, Fault.request_invalid()}

  @spec produce(Receipt.t()) :: :ok | {:error, Fault.t()}
  def produce(receipt) do
    case Bus.produce("receipts", receipt.chat_id, Receipt.encode(receipt)) do
      :ok -> :ok
      {:error, _reason} -> {:error, Fault.bus_unavailable()}
    end
  end

  @spec body(Receipt.t()) :: map()
  def body(receipt), do: %{user_id: receipt.user_id, kind: @names[receipt.kind], seq: receipt.seq}
end
