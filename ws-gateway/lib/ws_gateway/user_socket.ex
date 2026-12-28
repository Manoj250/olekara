defmodule WsGateway.UserSocket do
  use Phoenix.Socket

  alias WsGateway.{ChatChannel, Fault, IAM, InboxChannel, Outbox, Session}

  channel "inbox", InboxChannel
  channel "chat:*", ChatChannel

  @impl Phoenix.Socket
  def connect(_params, socket, %{auth_token: token}) when is_binary(token) do
    with {:ok, caller} <- IAM.verify(token),
         :ok <- Session.start(caller, self(), socket.serializer) do
      identity = [user_id: caller.user_id, session_id: caller.session_id]
      {:ok, assign(socket, [outbox: Outbox.new()] ++ identity)}
    else
      {:error, fault} -> {:error, Fault.refuse(fault)}
    end
  end

  def connect(_params, _socket, _info), do: {:error, Fault.refuse(Fault.token_invalid())}

  @impl Phoenix.Socket
  def id(socket), do: "session:" <> socket.assigns.session_id

  defoverridable handle_info: 2

  @impl Phoenix.Socket.Transport
  def handle_info({:written, outbox, size}, state) do
    Outbox.written(outbox, size)
    {:ok, state}
  end

  def handle_info(message, state), do: super(message, state)
end
