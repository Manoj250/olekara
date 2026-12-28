defmodule WsGateway.UserSocketTest do
  use WsGateway.ChannelCase, async: true

  alias Phoenix.Socket.{Broadcast, Message}

  test "a connection needs a valid token" do
    assert {:error, %{code: "AUTH_TOKEN_INVALID"}} = open("wrong")
    assert {:error, %{code: "AUTH_TOKEN_INVALID"}} = connect(WsGateway.UserSocket, %{})
  end

  test "identity comes from the token, never from the client" do
    {token, caller} = log_in()
    info = [connect_info: %{auth_token: token}]
    {:ok, socket} = connect(WsGateway.UserSocket, %{"user_id" => new_id()}, info)
    assert socket.assigns.user_id == caller.user_id
  end

  test "logging out closes that device's socket" do
    {token, caller} = log_in()
    {:ok, _socket} = open(token)
    revoke(caller.user_id, caller.session_id)

    assert_receive %Message{event: "session_ended", payload: %{code: "AUTH_TOKEN_INVALID"}}
    assert_receive %Broadcast{event: "disconnect"}
  end

  test "logging out another device changes nothing here" do
    {token, caller} = log_in()
    {:ok, _socket} = open(token)
    revoke(caller.user_id, new_id())

    refute_receive %Broadcast{event: "disconnect"}, 50
  end

  test "a socket does not outlive its session" do
    {token, _caller} = log_in(0)
    {:ok, _socket} = open(token)

    assert_receive %Broadcast{event: "disconnect"}
  end

  test "a socket closes when the process that guards it crashes" do
    {token, caller} = log_in()
    {:ok, _socket} = open(token)
    Fanout.Memory.publish(Fanout.control(caller.user_id), "not protobuf")

    assert_receive %Broadcast{event: "disconnect"}
  end

  test "a plain web request gets a 404 and not a crash" do
    for path <- ["/", "/metrics", "/socket"] do
      assert @endpoint.call(Plug.Test.conn(:get, path), []).status == 404
    end
  end
end
