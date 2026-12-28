defmodule WsGateway.BroadcastTest do
  # Alone, because a new window starts for everyone.
  use WsGateway.ChannelCase, async: false

  alias Olekara.Chat.V1.{ChatEvent, Message}
  alias WsGateway.{Bus, Limits}

  @moduletag kind: "broadcast"

  setup :open_chat

  defp send_message(channel),
    do: push(channel, "send", %{"msg_id" => new_id(), "payload" => "aGk="})

  # Everything is waiting before the channel reads any of it, so it all falls in one interval.
  defp say_at_once(context, messages) do
    :sys.suspend(context.channel.channel_pid)

    for {seq, size} <- messages do
      created_at = Google.Protobuf.from_datetime(~U[2026-12-28 10:00:00Z])
      message = %Message{seq: seq, payload: :binary.copy("a", size), created_at: created_at}
      publish(Fanout.chat(context.chat_id), %ChatEvent{event: {:message, message}})
    end

    :sys.resume(context.channel.channel_pid)
  end

  test "a message goes to a topic of its own, so it cannot delay groups", context do
    assert_reply send_message(context.channel), :ok

    assert [_record] = Bus.Memory.records("broadcast", context.chat_id)
    assert Bus.Memory.records("messages", context.chat_id) == []
  end

  test "messages close together arrive in one frame, in order", context do
    say_at_once(context, [{1, 1}, {2, 1}, {3, 1}])

    assert_push "messages", %{messages: [%{seq: 1, payload: "YQ=="}, %{seq: 2}, %{seq: 3}]}
    refute_received %Phoenix.Socket.Message{}
  end

  test "what does not fit in a frame is dropped, and the next frame starts empty", context do
    say_at_once(context, [{1, 500}, {2, 400}, {3, 400}])
    assert_push "messages", %{messages: [%{seq: 1}, %{seq: 2}]}

    say_at_once(context, [{4, 1}])
    assert_push "messages", %{messages: [%{seq: 4}]}
  end

  test "a message bigger than a frame travels alone", context do
    say_at_once(context, [{1, 5000}, {2, 1}])

    assert_push "messages", %{messages: [%{seq: 1}]}
  end

  test "slow mode refuses a user's next message until a new window", context do
    for _try <- 1..Limits.allowed(:broadcast_sends),
        do: assert_reply(send_message(context.channel), :ok)

    assert_reply send_message(context.channel), :error, %{
      code: "REQUEST_LIMITED",
      retryable: true
    }

    Limits.start_window()
    assert_reply send_message(context.channel), :ok
  end

  test "a banned user keeps watching but cannot send", context do
    IAM.put_access(context.chat_id, context.user_id, %{
      can_read: true,
      can_send: false,
      kind: "broadcast"
    })

    access_changed(context.user_id, context.chat_id)
    assert_reply send_message(context.channel), :error, %{code: "CHAT_SEND_FORBIDDEN"}

    say_at_once(context, [{1, 1}])
    assert_push "messages", %{messages: [%{seq: 1}]}
  end

  test "a lost connection to Redis is not announced", context do
    Fanout.Memory.drop(Fanout.chat(context.chat_id))
    :sys.get_state(context.channel.channel_pid)

    refute_received %Phoenix.Socket.Message{event: "gap"}
  end
end
