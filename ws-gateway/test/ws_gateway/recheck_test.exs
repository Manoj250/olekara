defmodule WsGateway.RecheckTest do
  # Alone, because a sweep reaches every socket on the pod.
  use WsGateway.ChannelCase, async: false

  alias Phoenix.Socket.Broadcast
  alias WsGateway.Recheck

  describe "with an open chat" do
    setup :open_chat

    test "a lost removal is caught by the next sweep", context do
      Process.monitor(context.channel.channel_pid)
      Process.unlink(context.channel.channel_pid)
      IAM.put_access(context.chat_id, context.user_id, nil)
      Recheck.sweep()

      assert_receive {:DOWN, _ref, :process, _pid, _reason}
    end

    test "a removal that was lost with the connection still closes the chat", context do
      Process.monitor(context.channel.channel_pid)
      Process.unlink(context.channel.channel_pid)
      IAM.put_access(context.chat_id, context.user_id, nil)
      Fanout.Memory.drop(Fanout.chat(context.chat_id))

      assert_receive {:DOWN, _ref, :process, _pid, _reason}
    end
  end

  test "a lost logout is caught by the next sweep" do
    {token, _caller} = log_in()
    {:ok, _socket} = open(token)
    Recheck.sweep()
    refute_received %Broadcast{event: "disconnect"}
    IAM.delete_session(token)
    Recheck.sweep()

    assert_receive %Broadcast{event: "disconnect"}
  end

  test "a logout that was lost with the connection still closes the socket" do
    {token, caller} = log_in()
    {:ok, _socket} = open(token)
    IAM.delete_session(token)
    Fanout.Memory.drop(Fanout.control(caller.user_id))

    assert_receive %Broadcast{event: "disconnect"}
  end
end
