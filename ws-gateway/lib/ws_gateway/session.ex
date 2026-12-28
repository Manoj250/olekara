defmodule WsGateway.Session do
  @moduledoc "Closes one socket when its login ends, whatever the client has joined."

  use GenServer, restart: :temporary

  alias Olekara.Chat.V1.{ControlEvent, SessionRevoked}
  alias Phoenix.Socket.{Broadcast, Message}
  alias WsGateway.{Fanout, Fault, Live, Recheck}

  @spec start(WsGateway.IAM.caller(), pid(), module()) :: :ok | {:error, Fault.t()}
  def start(caller, socket_pid, serializer) do
    child = {__MODULE__, {caller, socket_pid, serializer}}

    case DynamicSupervisor.start_child(__MODULE__.Supervisor, child) do
      {:ok, _pid} -> :ok
      {:error, _reason} -> {:error, Fault.fanout_unavailable()}
    end
  end

  def start_link(arguments), do: GenServer.start_link(__MODULE__, arguments)

  @impl GenServer
  def init({caller, socket_pid, serializer}) do
    Process.monitor(socket_pid)
    left = DateTime.diff(caller.expires_at, DateTime.utc_now(), :millisecond)
    Process.send_after(self(), :ended, max(left, 0))

    with :ok <- Fanout.subscribe(Fanout.control(caller.user_id)) do
      Live.put_session(caller.session_id)
      {:ok, %{id: caller.session_id, socket_pid: socket_pid, serializer: serializer}}
    end
  end

  @impl GenServer
  def handle_info({:fanout, _channel, payload}, state) do
    case ControlEvent.decode(payload) do
      %{event: {:session_revoked, %SessionRevoked{session_id: id}}} when id == state.id ->
        close(state)

      _other ->
        {:noreply, state}
    end
  end

  def handle_info({:gap, _channel}, state) do
    Recheck.soon()
    {:noreply, state}
  end

  def handle_info(:ended, state), do: close(state)
  def handle_info({:DOWN, _ref, :process, _pid, _reason}, state), do: {:stop, :normal, state}

  # A crash must not leave a socket that no logout can reach.
  @impl GenServer
  def terminate(:normal, _state), do: :ok
  def terminate(_crash, state), do: disconnect(state)

  defp close(state) do
    message = %Message{
      topic: "inbox",
      event: "session_ended",
      payload: %{code: Fault.token_invalid().code}
    }

    send(state.socket_pid, state.serializer.encode!(message))
    disconnect(state)
    {:stop, :normal, state}
  end

  defp disconnect(state), do: send(state.socket_pid, %Broadcast{event: "disconnect"})
end
