defmodule WsGateway.OutboxTest do
  use WsGateway.ChannelCase, async: true

  alias Olekara.Chat.V1.{ChatEvent, Message}
  alias WsGateway.{Live, Outbox, Phone}

  @payload :binary.copy("a", 65_536)
  # Far more than the backlog and both kernels' buffers together.
  @flood 2000

  setup do
    server = start_supervised!({Bandit, plug: @endpoint, port: 0, startup_log: false})
    {:ok, {_address, port}} = ThousandIsland.listener_info(server)
    chat_id = new_id()
    %{port: port, chat_id: chat_id, topic: Fanout.chat(chat_id)}
  end

  defp open_phone(context) do
    {token, caller} = log_in()

    IAM.put_access(context.chat_id, caller.user_id, %{can_read: true, can_send: true, kind: "group"})

    phone = Phone.connect(context.port, token)
    :ok = Phone.join(phone, context.topic)
    {pid, _id} = List.keyfind(Live.sessions(), caller.session_id, 1)
    {phone, Process.monitor(pid)}
  end

  defp say(context, seq) do
    message = %Message{seq: seq, payload: @payload, created_at: %Google.Protobuf.Timestamp{}}
    publish(context.topic, %ChatEvent{event: {:message, message}})
  end

  test "a phone that stops reading is cut off, and nobody else notices", context do
    {_stalled, gone} = open_phone(context)
    {reader, still_here} = open_phone(context)

    cut_off_at =
      Enum.find(1..@flood, fn seq ->
        say(context, seq)
        assert [_join_ref, nil, _topic, "message", %{"seq" => ^seq}] = Phone.read(reader)
        received?({:DOWN, gone, :process})
      end)

    assert cut_off_at
    refute_received {:DOWN, ^still_here, :process, _pid, _reason}
  end

  test "a phone that keeps up is never cut off, however much it receives", context do
    {phone, gone} = open_phone(context)
    enough = 2 * div(Outbox.limit(), byte_size(@payload))

    for seq <- 1..enough do
      say(context, seq)
      assert [_join_ref, nil, _topic, "message", %{"seq" => ^seq}] = Phone.read(phone)
    end

    refute_received {:DOWN, ^gone, :process, _pid, _reason}
  end

  defp received?({:DOWN, ref, :process}) do
    receive do
      {:DOWN, ^ref, :process, _pid, _reason} -> true
    after
      0 -> false
    end
  end
end
