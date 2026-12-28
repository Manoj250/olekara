defmodule WsGateway.Fanout.Redis.Connection do
  @moduledoc "One socket to one shard. Delivers messages itself and tells the router the rest."

  use GenServer

  alias Redix.Protocol
  alias WsGateway.Fanout.Redis

  @connect_timeout :timer.seconds(2)
  @first_delay 50
  @max_delay :timer.seconds(5)
  # A dead peer is noticed within two of these.
  @ping_interval :timer.seconds(10)

  defstruct [:node, :router, :socket, parse: &Protocol.parse/1, sent: :queue.new()] ++
              [heard?: true, delay: @first_delay]

  def start_link({node, router}),
    do: GenServer.start_link(__MODULE__, %__MODULE__{node: node, router: router})

  @spec run(pid(), String.t(), String.t()) :: :ok
  def run(connection, command, channel), do: GenServer.cast(connection, {command, channel})

  @impl GenServer
  def init(state) do
    Process.send_after(self(), :ping, @ping_interval)
    {:ok, state, {:continue, :connect}}
  end

  @impl GenServer
  def handle_continue(:connect, %{node: {host, port}} = state) do
    options = [:binary, active: :once, nodelay: true]

    case :gen_tcp.connect(String.to_charlist(host), port, options, @connect_timeout) do
      {:ok, socket} ->
        send(state.router, {:connected, state.node})
        {:noreply, %{state | socket: socket, delay: @first_delay, heard?: true}}

      {:error, _reason} ->
        {:noreply, reconnect(state)}
    end
  end

  # The router repeats every subscription once we are connected again.
  @impl GenServer
  def handle_cast(_command, %{socket: nil} = state), do: {:noreply, state}

  def handle_cast({command, channel} = sent, state) do
    write(state, [command, channel])
    {:noreply, %{state | sent: :queue.in(sent, state.sent)}}
  end

  @impl GenServer
  def handle_info(:connect, state), do: {:noreply, state, {:continue, :connect}}

  def handle_info({:tcp, socket, data}, %{socket: socket} = state) do
    :inet.setopts(socket, active: :once)
    {:noreply, read(state.parse.(data), %{state | heard?: true})}
  end

  def handle_info({closed, socket}, %{socket: socket} = state) when closed == :tcp_closed,
    do: {:noreply, reconnect(state)}

  def handle_info({:tcp_error, socket, _reason}, %{socket: socket} = state),
    do: {:noreply, reconnect(state)}

  def handle_info(:ping, state) do
    Process.send_after(self(), :ping, @ping_interval)

    cond do
      state.socket == nil ->
        {:noreply, state}

      state.heard? ->
        write(state, ["PING"])
        {:noreply, %{state | heard?: false}}

      true ->
        {:noreply, reconnect(state)}
    end
  end

  # Left over from a socket we have already replaced.
  def handle_info(_stale, state), do: {:noreply, state}

  # A failed write also closes the socket, which arrives as its own message.
  defp write(state, command), do: :gen_tcp.send(state.socket, Protocol.pack(command))

  defp read({:continuation, parse}, state), do: %{state | parse: parse}
  defp read({:ok, reply, ""}, state), do: %{handle(reply, state) | parse: &Protocol.parse/1}
  defp read({:ok, reply, rest}, state), do: read(Protocol.parse(rest), handle(reply, state))

  defp handle(["smessage", channel, payload], state) do
    Redis.tell(channel, {:fanout, channel, payload})
    state
  end

  defp handle(["ssubscribe", channel, _count], state) do
    send(state.router, {:subscribed, state.node, channel})
    %{state | sent: :queue.drop(state.sent)}
  end

  # Without a request from us it means that the slot has moved.
  defp handle(["sunsubscribe", channel, _count], state) do
    if :queue.peek(state.sent) == {:value, {"SUNSUBSCRIBE", channel}} do
      %{state | sent: :queue.drop(state.sent)}
    else
      send(state.router, {:lost, state.node, channel})
      state
    end
  end

  defp handle(%Redix.Error{}, state) do
    {{:value, {_command, channel}}, sent} = :queue.out(state.sent)
    send(state.router, {:refused, state.node, channel})
    %{state | sent: sent}
  end

  defp handle(_pong, state), do: state

  defp reconnect(state) do
    if state.socket, do: :gen_tcp.close(state.socket)
    send(state.router, {:disconnected, state.node})
    Process.send_after(self(), :connect, :rand.uniform(state.delay))

    delay = min(state.delay * 2, @max_delay)
    %{state | socket: nil, parse: &Protocol.parse/1, sent: :queue.new(), delay: delay}
  end
end
