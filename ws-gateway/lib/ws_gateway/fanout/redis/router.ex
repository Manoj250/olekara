defmodule WsGateway.Fanout.Redis.Router do
  @moduledoc "Knows which shard owns each channel, and keeps every channel subscribed there."

  use GenServer

  alias WsGateway.Fanout.Redis
  alias WsGateway.Fanout.Redis.{Connection, Slots}

  @subscribe_timeout :timer.seconds(5)
  # Long enough to gather one failover's events, short enough not to be noticed.
  @refresh_delay 100

  defstruct [:seeds, :refresh, slots: [], connections: %{}, channels: %{}, subscribers: %{}]

  def start_link(options), do: GenServer.start_link(__MODULE__, options, name: __MODULE__)

  @spec subscribe(String.t()) :: :ok | {:error, :timeout}
  def subscribe(channel) do
    GenServer.call(__MODULE__, {:subscribe, channel}, @subscribe_timeout)
  catch
    :exit, {:timeout, _call} -> {:error, :timeout}
  end

  @impl GenServer
  def init(options) do
    seeds = Keyword.fetch!(options, :nodes)

    case Slots.fetch(seeds) do
      {:ok, slots} -> {:ok, use_slots(%__MODULE__{seeds: seeds}, slots)}
      :error -> {:stop, :redis_unreachable}
    end
  end

  @impl GenServer
  def handle_call({:subscribe, channel}, {pid, _tag} = from, state) do
    state = put_in(state.subscribers[Process.monitor(pid)], channel)

    case state.channels[channel] do
      nil ->
        node = Slots.owner(state.slots, channel)
        entry = %{node: node, live?: false, lost?: false, waiting: [from], count: 1}
        {:noreply, state |> put_entry(channel, entry) |> request(channel)}

      %{live?: true} = entry ->
        {:reply, :ok, put_entry(state, channel, %{entry | count: entry.count + 1})}

      entry ->
        entry = %{entry | count: entry.count + 1, waiting: [from | entry.waiting]}
        {:noreply, put_entry(state, channel, entry)}
    end
  end

  @impl GenServer
  def handle_info({:connected, node}, state) do
    state = put_in(state.connections[node].up?, true)
    {:noreply, Enum.reduce(on_node(state, node), state, &request(&2, &1))}
  end

  def handle_info({:disconnected, node}, state) do
    state = put_in(state.connections[node].up?, false)
    {:noreply, state |> on_node(node) |> Enum.reduce(state, &lose(&2, &1)) |> refresh_soon()}
  end

  def handle_info({event, node, channel}, state) when event in [:subscribed, :lost, :refused] do
    case state.channels[channel] do
      %{node: ^node} -> {:noreply, handle_event(event, channel, state)}
      _moved_or_unwanted -> {:noreply, state}
    end
  end

  def handle_info(:refresh, state) do
    nodes = Enum.uniq(Map.keys(state.connections) ++ state.seeds)
    {:noreply, %{state | refresh: Task.async(fn -> Slots.fetch(nodes) end)}}
  end

  def handle_info({ref, answer}, %{refresh: %Task{ref: ref}} = state) do
    Process.demonitor(ref, [:flush])
    state = %{state | refresh: nil}

    case answer do
      {:ok, slots} -> {:noreply, use_slots(state, slots)}
      :error -> {:noreply, refresh_soon(state)}
    end
  end

  def handle_info({:DOWN, ref, :process, _pid, _reason}, state) do
    {channel, state} = pop_in(state.subscribers[ref])
    {:noreply, leave(state, channel, state.channels[channel])}
  end

  defp leave(state, channel, %{count: 1, node: node}) do
    with %{up?: true, pid: pid} <- state.connections[node],
         do: Connection.run(pid, "SUNSUBSCRIBE", channel)

    %{state | channels: Map.delete(state.channels, channel)}
  end

  defp leave(state, channel, entry),
    do: put_entry(state, channel, %{entry | count: entry.count - 1})

  defp handle_event(:subscribed, channel, state) do
    entry = state.channels[channel]
    for from <- entry.waiting, do: GenServer.reply(from, :ok)
    if entry.lost?, do: Redis.tell(channel, {:gap, channel})
    put_entry(state, channel, %{entry | live?: true, lost?: false, waiting: []})
  end

  defp handle_event(:lost, channel, state), do: state |> lose(channel) |> refresh_soon()
  defp handle_event(:refused, _channel, state), do: refresh_soon(state)

  defp use_slots(state, slots) do
    nodes = slots |> Enum.map(&elem(&1, 2)) |> Enum.uniq()
    {kept, gone} = Map.split(state.connections, nodes)
    for {_node, %{pid: pid}} <- gone, do: GenServer.stop(pid)

    connections =
      for node <- nodes -- Map.keys(kept), into: kept do
        {:ok, pid} = Connection.start_link({node, self()})
        {node, %{pid: pid, up?: false}}
      end

    state = %{state | slots: slots, connections: connections}
    state.channels |> Map.keys() |> Enum.reduce(state, &assign(&2, &1))
  end

  defp assign(state, channel) do
    owner = Slots.owner(state.slots, channel)

    case state.channels[channel] do
      %{node: ^owner, live?: true} -> state
      %{node: ^owner} -> request(state, channel)
      _moved -> state |> lose(channel) |> put_owner(channel, owner) |> request(channel)
    end
  end

  # A channel that was never live has lost nothing.
  defp lose(state, channel) do
    entry = state.channels[channel]
    put_entry(state, channel, %{entry | live?: false, lost?: entry.lost? or entry.live?})
  end

  defp request(state, channel) do
    case state.connections[state.channels[channel].node] do
      %{up?: true, pid: pid} ->
        Connection.run(pid, "SSUBSCRIBE", channel)
        state

      %{up?: false} ->
        state

      nil ->
        refresh_soon(state)
    end
  end

  defp refresh_soon(%{refresh: nil} = state) do
    delay = @refresh_delay + :rand.uniform(@refresh_delay)
    %{state | refresh: Process.send_after(self(), :refresh, delay)}
  end

  defp refresh_soon(state), do: state

  defp on_node(state, node), do: for({channel, %{node: ^node}} <- state.channels, do: channel)
  defp put_owner(state, channel, node), do: put_in(state.channels[channel].node, node)
  defp put_entry(state, channel, entry), do: put_in(state.channels[channel], entry)
end
