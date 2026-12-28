defmodule WsGateway.ChannelCase do
  use ExUnit.CaseTemplate

  import Phoenix.ChannelTest

  alias Olekara.Chat.V1.{AccessChanged, ControlEvent, SessionRevoked}
  alias WsGateway.{Fanout, UserSocket}
  alias WsGateway.IAM.Memory, as: IAM

  @endpoint WsGateway.Endpoint

  using do
    quote do
      import WsGateway.ChannelCase
      import Phoenix.ChannelTest

      alias WsGateway.{Fanout, Id}
      alias WsGateway.IAM.Memory, as: IAM

      @endpoint WsGateway.Endpoint
    end
  end

  def new_id do
    <<head::48, _version::4, middle::12, _variant::2, tail::62>> = :crypto.strong_rand_bytes(16)
    hex = Base.encode16(<<head::48, 7::4, middle::12, 2::2, tail::62>>, case: :lower)
    <<a::binary-8, b::binary-4, c::binary-4, d::binary-4, e::binary-12>> = hex
    Enum.join([a, b, c, d, e], "-")
  end

  def log_in(expires_in \\ 3600) do
    token = new_id()
    expires_at = DateTime.add(DateTime.utc_now(), expires_in)
    caller = %{user_id: new_id(), session_id: new_id(), expires_at: expires_at}
    IAM.put_session(token, caller)
    {token, caller}
  end

  def open(token), do: connect(UserSocket, %{}, connect_info: %{auth_token: token})

  @doc "Returns a connected user, their open chat, and its channel. Tag a test with another `kind`."
  def open_chat(context) do
    {token, caller} = log_in()
    {:ok, socket} = open(token)
    chat_id = new_id()
    kind = Map.get(context, :kind, "group")
    IAM.put_access(chat_id, caller.user_id, %{can_read: true, can_send: true, kind: kind})
    {:ok, _reply, channel} = subscribe_and_join(socket, Fanout.chat(chat_id))
    %{token: token, user_id: caller.user_id, socket: socket, chat_id: chat_id, channel: channel}
  end

  def publish(channel, event), do: Fanout.Memory.publish(channel, Protobuf.encode(event))

  def revoke(user_id, session_id) do
    event = {:session_revoked, %SessionRevoked{session_id: session_id}}
    publish(Fanout.control(user_id), %ControlEvent{event: event})
  end

  def access_changed(user_id, chat_id) do
    event = {:access_changed, %AccessChanged{chat_id: chat_id}}
    publish(Fanout.control(user_id), %ControlEvent{event: event})
  end
end
