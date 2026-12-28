defmodule WsGateway.RedisCluster do
  @moduledoc "Follows https://redis.io/docs/latest/develop/pubsub/#sharded-pubsub"

  use GenServer

  alias Redix.Cluster
  alias Redix.Protocol

  @slots 16_384
  @host "127.0.0.1"

  def start_link(shards), do: GenServer.start_link(__MODULE__, shards)

  def nodes(cluster), do: for(port <- GenServer.call(cluster, :ports), do: {@host, port})
  def publish(cluster, channel, payload), do: GenServer.call(cluster, {:publish, channel, payload})
  def disconnect(cluster), do: GenServer.call(cluster, :disconnect)

  @doc "Hands the channel's slot to the next shard."
  def move(cluster, channel), do: GenServer.call(cluster, {:move, channel})

  @doc "Stops confirming subscriptions until release/1."
  def hold(cluster), do: GenServer.call(cluster, :hold)
  def release(cluster), do: GenServer.call(cluster, :release)
  def await_held(cluster), do: await(cluster, &(&1.held not in [nil, []]))

  def await_subscribers(cluster, channel, count),
    do: await(cluster, &(length(subscribers(&1, channel)) == count))

  defp await(cluster, reached?) do
    if not reached?.(:sys.get_state(cluster)), do: await(cluster, reached?)
  end

  @impl GenServer
  def init(shards) do
    ports = for index <- 0..(shards - 1), do: listen(index)
    owners = for slot <- 0..(@slots - 1), into: %{}, do: {slot, div(slot * shards, @slots)}
    {:ok, %{ports: ports, owners: owners, sockets: %{}, subscriptions: [], held: nil}}
  end

  defp listen(index) do
    {:ok, listener} = :gen_tcp.listen(0, [:binary, active: true, ip: {127, 0, 0, 1}])
    cluster = self()
    spawn_link(fn -> accept(listener, index, cluster) end)
    {:ok, port} = :inet.port(listener)
    port
  end

  defp accept(listener, index, cluster) do
    with {:ok, socket} <- :gen_tcp.accept(listener) do
      send(cluster, {:accepted, socket, index})
      :ok = :gen_tcp.controlling_process(socket, cluster)
      accept(listener, index, cluster)
    end
  end

  @impl GenServer
  def handle_call(:ports, _from, state), do: {:reply, state.ports, state}

  def handle_call({:publish, channel, payload}, _from, state) do
    receivers = subscribers(state, channel)
    for socket <- receivers, do: reply(socket, ["smessage", channel, payload])
    {:reply, length(receivers), state}
  end

  def handle_call(:disconnect, _from, state) do
    for {socket, _index} <- state.sockets, do: :gen_tcp.close(socket)
    {:reply, :ok, %{state | sockets: %{}, subscriptions: []}}
  end

  def handle_call({:move, channel}, _from, state) do
    for socket <- subscribers(state, channel), do: reply(socket, ["sunsubscribe", channel, 0])
    slot = Cluster.hash_slot(channel)
    owners = Map.update!(state.owners, slot, &rem(&1 + 1, length(state.ports)))
    {:reply, :ok, drop(%{state | owners: owners}, &(elem(&1, 0) == channel))}
  end

  def handle_call(:hold, _from, state), do: {:reply, :ok, %{state | held: []}}

  def handle_call(:release, _from, state) do
    for {socket, channel} <- state.held, do: reply(socket, ["ssubscribe", channel, 1])
    {:reply, :ok, %{state | held: nil}}
  end

  @impl GenServer
  def handle_info({:accepted, socket, index}, state),
    do: {:noreply, put_in(state.sockets[socket], index)}

  def handle_info({:tcp, socket, data}, state),
    do: {:noreply, commands(Protocol.parse(data), socket, state)}

  def handle_info({:tcp_closed, socket}, state),
    do: {:noreply, drop(state, &(elem(&1, 1) == socket))}

  defp commands({:ok, command, ""}, socket, state), do: run(command, socket, state)

  defp commands({:ok, command, rest}, socket, state),
    do: commands(Protocol.parse(rest), socket, run(command, socket, state))

  defp run(["CLUSTER", "SLOTS"], socket, state) do
    ranges =
      0..(@slots - 1)
      |> Enum.chunk_by(&state.owners[&1])
      |> Enum.map(fn slots ->
        port = Enum.at(state.ports, state.owners[hd(slots)])
        [hd(slots), List.last(slots), [@host, port, "id"]]
      end)

    reply(socket, ranges)
    state
  end

  defp run(["PING"], socket, state) do
    reply(socket, ["pong", ""])
    state
  end

  defp run(["SUNSUBSCRIBE", channel], socket, state) do
    reply(socket, ["sunsubscribe", channel, 0])
    drop(state, &(&1 == {channel, socket}))
  end

  defp run(["SSUBSCRIBE", channel], socket, state) do
    slot = Cluster.hash_slot(channel)
    owner = state.owners[slot]

    cond do
      owner != state.sockets[socket] ->
        :gen_tcp.send(socket, "-MOVED #{slot} #{@host}:#{Enum.at(state.ports, owner)}\r\n")
        state

      state.held ->
        update_in(state.held, &[{socket, channel} | &1])

      true ->
        reply(socket, ["ssubscribe", channel, 1])
        update_in(state.subscriptions, &Enum.uniq([{channel, socket} | &1]))
    end
  end

  defp subscribers(state, channel),
    do: for({^channel, socket} <- state.subscriptions, do: socket)

  defp drop(state, gone?), do: update_in(state.subscriptions, &Enum.reject(&1, gone?))

  defp reply(socket, value), do: :gen_tcp.send(socket, encode(value))

  defp encode(number) when is_integer(number), do: ":#{number}\r\n"
  defp encode(text) when is_binary(text), do: ["$#{byte_size(text)}\r\n", text, "\r\n"]
  defp encode(items), do: ["*#{length(items)}\r\n" | Enum.map(items, &encode/1)]
end
