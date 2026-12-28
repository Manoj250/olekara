defmodule WsGateway.Outbox do
  @moduledoc "Counts the event bytes a socket has yet to write, and closes it when they pile up."

  alias WsGateway.Fault

  @opaque t :: :atomics.atomics_ref()

  @spec new() :: t()
  def new, do: :atomics.new(1, [])

  @spec limit() :: pos_integer()
  def limit, do: Application.fetch_env!(:ws_gateway, __MODULE__)[:limit]

  @doc "Pushes an event that is `size` bytes before encoding."
  @spec push(Phoenix.Socket.t(), String.t(), map(), non_neg_integer()) :: :ok
  def push(%{assigns: %{outbox: outbox}, transport_pid: socket_pid} = socket, event, body, size) do
    waiting = :atomics.add_get(outbox, 1, size)

    cond do
      waiting <= limit() ->
        Phoenix.Channel.push(socket, event, body)
        # The socket reads its messages in order, so it sees this once the event is written.
        send(socket_pid, {:written, outbox, size})

      waiting - size <= limit() ->
        close(socket)

      true ->
        :closing
    end

    :ok
  end

  @spec written(t(), non_neg_integer()) :: :ok
  def written(outbox, size), do: :atomics.sub(outbox, 1, size)

  # The process is stuck writing and would read a polite request last.
  defp close(socket) do
    Fault.warn(Fault.socket_too_slow(), "closed a socket that reads too slowly",
      session_id: socket.assigns.session_id
    )

    Process.exit(socket.transport_pid, :kill)
  end
end
