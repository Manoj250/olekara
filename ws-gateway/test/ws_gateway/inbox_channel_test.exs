defmodule WsGateway.InboxChannelTest do
  use WsGateway.ChannelCase, async: true

  alias Olekara.Chat.V1.{Notify, Receipt}
  alias WsGateway.Bus

  setup :open_chat

  setup context do
    {:ok, _reply, inbox} = subscribe_and_join(context.socket, "inbox")
    %{inbox: inbox}
  end

  defp notify(context, chat_id),
    do: publish(Fanout.notify(context.user_id), %Notify{chat_id: chat_id, seq: 3})

  test "only chats that are not open are announced", context do
    other = new_id()
    notify(context, context.chat_id)
    notify(context, other)

    assert_push "notify", %{chat_id: ^other, seq: 3}
    refute_received %Phoenix.Socket.Message{event: "notify"}
  end

  test "joining is refused when live events cannot flow" do
    for channel <- [&Fanout.notify/1, &Fanout.control/1] do
      {token, caller} = log_in()
      {:ok, socket} = open(token)
      Fanout.Memory.fail(channel.(caller.user_id))

      assert {:error, %{code: "FANOUT_UNAVAILABLE", retryable: true}} =
               subscribe_and_join(socket, "inbox")
    end
  end

  test "a closed chat is announced again", context do
    Process.unlink(context.channel.channel_pid)
    Process.monitor(context.channel.channel_pid)
    assert_reply leave(context.channel), :ok
    assert_receive {:DOWN, _ref, :process, _pid, _reason}
    chat_id = context.chat_id
    notify(context, chat_id)

    assert_push "notify", %{chat_id: ^chat_id}
  end

  test "another device's open chat does not silence this one", context do
    {:ok, other_device} = open(context.token)
    task = Task.async(fn -> subscribe_and_join(other_device, "inbox") end)
    assert {:ok, _reply, _inbox} = Task.await(task)
    notify(context, context.chat_id)

    refute_receive %Phoenix.Socket.Message{event: "notify"}, 50
  end

  test "a receipt is queued under the socket's identity", context do
    body = %{"chat_id" => context.chat_id, "kind" => "read", "seq" => 4, "user_id" => new_id()}
    assert_reply push(context.inbox, "receipt", body), :ok

    assert [record] = Bus.Memory.records("receipts", context.chat_id)
    assert %Receipt{kind: :RECEIPT_KIND_READ, seq: 4} = receipt = Receipt.decode(record)
    assert receipt.user_id == context.user_id
  end

  test "bad receipts are refused", context do
    valid = %{"chat_id" => context.chat_id, "kind" => "read", "seq" => 4}

    for change <- [%{"chat_id" => "1"}, %{"kind" => "seen"}, %{"seq" => 0}, %{"seq" => "4"}] do
      ref = push(context.inbox, "receipt", Map.merge(valid, change))
      assert_reply ref, :error, %{code: "REQUEST_INVALID"}
    end
  end

  test "receipts stop when membership does", context do
    body = %{"chat_id" => context.chat_id, "kind" => "read", "seq" => 4}
    assert_reply push(context.inbox, "receipt", body), :ok
    Process.unlink(context.channel.channel_pid)
    IAM.put_access(context.chat_id, context.user_id, nil)
    access_changed(context.user_id, context.chat_id)

    assert_reply push(context.inbox, "receipt", body), :error, %{code: "CHAT_NOT_FOUND"}
  end

  test "a socket that has seen many chats starts over instead of growing", context do
    chats = for _chat <- 1..5, do: new_id()

    for chat_id <- chats do
      IAM.put_access(chat_id, context.user_id, %{can_read: true, can_send: true, kind: "group"})
      body = %{"chat_id" => chat_id, "kind" => "read", "seq" => 1}
      assert_reply push(context.inbox, "receipt", body), :ok
    end

    assert MapSet.size(:sys.get_state(context.inbox.channel_pid).assigns.known) <= 2
  end

  test "membership is asked again after a lost connection", context do
    body = %{"chat_id" => context.chat_id, "kind" => "read", "seq" => 4}
    assert_reply push(context.inbox, "receipt", body), :ok
    IAM.put_access(context.chat_id, context.user_id, nil)
    Fanout.Memory.drop(Fanout.notify(context.user_id))

    assert_reply push(context.inbox, "receipt", body), :error, %{code: "CHAT_NOT_FOUND"}
  end

  test "a lost connection to Redis is announced", context do
    Fanout.Memory.drop(Fanout.notify(context.user_id))

    assert_push "gap", %{}
  end

  test "a broadcast takes no receipts", context do
    chat_id = new_id()
    IAM.put_access(chat_id, context.user_id, %{can_read: true, can_send: true, kind: "broadcast"})
    receipt = %{"chat_id" => chat_id, "kind" => "read", "seq" => 1}

    assert_reply push(context.inbox, "receipt", receipt), :error, %{code: "REQUEST_INVALID"}
    assert Bus.Memory.records("receipts", chat_id) == []
  end
end
