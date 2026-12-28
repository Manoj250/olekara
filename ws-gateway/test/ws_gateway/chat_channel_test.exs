defmodule WsGateway.ChatChannelTest do
  use WsGateway.ChannelCase, async: true

  alias Olekara.Chat.V1.{ChatEvent, Message, Receipt}
  alias WsGateway.Bus

  @max_payload 65_536

  describe "joining" do
    test "is refused alike for unknown chats and for chats you are not in" do
      {token, _caller} = log_in()
      {:ok, socket} = open(token)

      for chat_id <- [new_id(), new_id()] do
        assert {:error, %{code: "CHAT_NOT_FOUND"}} =
                 subscribe_and_join(socket, Fanout.chat(chat_id))
      end

      assert {:error, %{code: "REQUEST_INVALID"}} = subscribe_and_join(socket, "chat:nope")
    end

    test "is retryable when iam is down" do
      {token, caller} = log_in()
      {:ok, socket} = open(token)
      chat_id = new_id()
      IAM.put_access(chat_id, caller.user_id, :unavailable)

      assert {:error, %{code: "IAM_UNAVAILABLE", retryable: true}} =
               subscribe_and_join(socket, Fanout.chat(chat_id))
    end

    test "is refused when live events cannot flow" do
      {token, caller} = log_in()
      {:ok, socket} = open(token)
      chat_id = new_id()
      IAM.put_access(chat_id, caller.user_id, %{can_read: true, can_send: true, kind: "group"})
      Fanout.Memory.fail(Fanout.chat(chat_id))

      assert {:error, %{code: "FANOUT_UNAVAILABLE", retryable: true}} =
               subscribe_and_join(socket, Fanout.chat(chat_id))
    end

    test "listens before it checks, so a removal in between is not missed" do
      {token, caller} = log_in()
      {:ok, socket} = open(token)
      chat_id = new_id()
      IAM.put_access(chat_id, caller.user_id, %{can_read: true, can_send: true, kind: "group"})
      :sys.suspend(IAM)
      join = Task.async(fn -> subscribe_and_join(socket, Fanout.chat(chat_id)) end)
      listening = await_listener(Fanout.chat(chat_id), 1000)
      :sys.resume(IAM)

      assert listening
      assert {:ok, _reply, _channel} = Task.await(join)
    end
  end

  defp await_listener(_channel, 0), do: false

  defp await_listener(channel, tries) do
    Registry.lookup(Fanout.Memory, channel) != [] or
      (Process.sleep(1) && await_listener(channel, tries - 1))
  end

  describe "in an open chat" do
    setup :open_chat

    test "a send is queued under the socket's identity, then answered", context do
      msg_id = new_id()
      payload = Base.encode64("hi")
      body = %{"msg_id" => msg_id, "payload" => payload, "sender_id" => new_id()}
      assert_reply push(context.channel, "send", body), :ok

      assert [record] = Bus.Memory.records("messages", context.chat_id)

      assert %Message{msg_id: ^msg_id, payload: "hi", seq: 0} = message = Message.decode(record)
      assert message.sender_id == context.user_id
      assert message.chat_id == context.chat_id
    end

    test "a failed send names the message and may be retried", context do
      Bus.Memory.fail(context.chat_id)
      msg_id = new_id()
      ref = push(context.channel, "send", %{"msg_id" => msg_id, "payload" => "aGk="})

      assert_reply ref, :error, %{code: "BUS_UNAVAILABLE", retryable: true, msg_id: ^msg_id}
    end

    test "bad messages are refused where the sender can be told", context do
      too_big = Base.encode64(:binary.copy("a", @max_payload + 1))

      for body <- [
            %{},
            %{"msg_id" => "1", "payload" => "aGk="},
            %{"msg_id" => new_id(), "payload" => "not base64!"},
            %{"msg_id" => new_id(), "payload" => ""},
            %{"msg_id" => new_id(), "payload" => too_big}
          ] do
        ref = push(context.channel, "send", body)
        assert_reply ref, :error, %{code: "REQUEST_INVALID", retryable: false}
      end

      assert Bus.Memory.records("messages", context.chat_id) == []
    end

    test "live messages and ticks are pushed", context do
      [msg_id, sender_id] = [new_id(), new_id()]
      created_at = Google.Protobuf.from_datetime(~U[2026-12-27 10:00:00Z])

      message = %Message{
        msg_id: msg_id,
        chat_id: context.chat_id,
        sender_id: sender_id,
        payload: "hi",
        created_at: created_at,
        seq: 7
      }

      publish(Fanout.chat(context.chat_id), %ChatEvent{event: {:message, message}})

      assert_push "message", %{
        seq: 7,
        msg_id: ^msg_id,
        sender_id: ^sender_id,
        payload: "aGk=",
        created_at: ~U[2026-12-27 10:00:00.000Z]
      }

      receipt = %Receipt{user_id: sender_id, kind: :RECEIPT_KIND_READ, seq: 7}
      publish(Fanout.chat(context.chat_id), %ChatEvent{event: {:watermark, receipt}})
      assert_push "watermark", %{user_id: ^sender_id, kind: "read", seq: 7}
    end

    test "being removed closes the chat", context do
      Process.monitor(context.channel.channel_pid)
      Process.unlink(context.channel.channel_pid)
      IAM.put_access(context.chat_id, context.user_id, nil)
      access_changed(context.user_id, context.chat_id)

      assert_receive {:DOWN, _ref, :process, _pid, _reason}
    end

    test "being blocked stops sending but not reading", context do
      IAM.put_access(context.chat_id, context.user_id, %{
        can_read: true,
        can_send: false,
        kind: "group"
      })

      access_changed(context.user_id, context.chat_id)
      ref = push(context.channel, "send", %{"msg_id" => new_id(), "payload" => "aGk="})

      assert_reply ref, :error, %{code: "CHAT_SEND_FORBIDDEN"}
    end

    test "a change in another chat changes nothing here", context do
      # Asking iam now would close the chat, while a sweep from another test skips it.
      IAM.put_access(context.chat_id, context.user_id, :unavailable)
      access_changed(context.user_id, new_id())
      ref = push(context.channel, "send", %{"msg_id" => new_id(), "payload" => "aGk="})

      assert_reply ref, :ok
    end

    test "a lost connection to Redis is announced", context do
      Fanout.Memory.drop(Fanout.chat(context.chat_id))

      assert_push "gap", %{}
    end
  end
end
