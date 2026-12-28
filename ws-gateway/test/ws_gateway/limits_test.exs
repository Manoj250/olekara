defmodule WsGateway.LimitsTest do
  # Alone, because a new window starts for everyone.
  use WsGateway.ChannelCase, async: false

  alias WsGateway.{Bus, Limits}

  setup :open_chat

  defp send_message(channel),
    do: push(channel, "send", %{"msg_id" => new_id(), "payload" => "aGk="})

  defp use_up(action, act),
    do: for(_try <- 1..Limits.allowed(action), do: assert_reply(act.(), :ok))

  test "a user who sends too fast is refused, and the message goes nowhere", context do
    use_up(:sends, fn -> send_message(context.channel) end)
    msg_id = new_id()
    ref = push(context.channel, "send", %{"msg_id" => msg_id, "payload" => "aGk="})

    assert_reply ref, :error, %{code: "REQUEST_LIMITED", retryable: true, msg_id: ^msg_id}
    sent = Bus.Memory.records("messages", context.chat_id)
    assert length(sent) == Limits.allowed(:sends)
  end

  test "sending works again in the next window", context do
    use_up(:sends, fn -> send_message(context.channel) end)
    Limits.start_window()

    assert_reply send_message(context.channel), :ok
  end

  test "windows end by themselves" do
    start_supervised!({Limits, name: :short_window, window: 1})
    :ets.insert(:short_window, {:counted, 1})

    assert Enum.any?(1..1000, fn _try ->
             Process.sleep(1)
             :ets.info(:short_window, :size) == 0
           end)
  end

  test "a second connection shares the user's allowance", context do
    use_up(:sends, fn -> send_message(context.channel) end)
    {:ok, second} = open(context.token)
    other_chat = new_id()
    IAM.put_access(other_chat, context.user_id, %{can_read: true, can_send: true, kind: "group"})
    {:ok, _reply, channel} = subscribe_and_join(second, Fanout.chat(other_chat))

    assert_reply send_message(channel), :error, %{code: "REQUEST_LIMITED"}
  end

  test "one user's flood does not slow another", context do
    use_up(:sends, fn -> send_message(context.channel) end)
    other = open_chat(%{})

    assert_reply send_message(other.channel), :ok
  end

  test "receipts have their own allowance", context do
    {:ok, _reply, inbox} = subscribe_and_join(context.socket, "inbox")
    receipt = %{"chat_id" => context.chat_id, "kind" => "read", "seq" => 4}
    use_up(:receipts, fn -> push(inbox, "receipt", receipt) end)

    assert_reply push(inbox, "receipt", receipt), :error, %{code: "REQUEST_LIMITED"}
    assert_reply send_message(context.channel), :ok
  end
end
