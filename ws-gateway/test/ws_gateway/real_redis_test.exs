defmodule WsGateway.RealRedisTest do
  use ExUnit.Case

  alias WsGateway.Fanout.Redis
  alias WsGateway.Settings

  @moduletag :real_redis

  # One on each shard, and two that share a shard.
  @channels ["chat:a", "chat:b", "chat:c", "chat:d", "chat:e"]

  setup do
    nodes = Settings.nodes("TEST_REDIS_NODES")
    start_supervised!({Redis, nodes: Enum.take(nodes, 1)})

    connections =
      for {host, port} <- nodes,
          do: start_supervised!({Redix, host: host, port: port}, id: {host, port})

    %{connections: connections}
  end

  # Every node but the owner of the channel refuses.
  defp publish(connections, channel, payload) do
    answers = for conn <- connections, do: Redix.command(conn, ["SPUBLISH", channel, payload])
    [receivers] = for {:ok, receivers} <- answers, do: receivers
    receivers
  end

  test "a message reaches its subscriber from every shard, before and after a lost connection",
       context do
    for channel <- @channels do
      :ok = Redis.subscribe(channel)
      payload = "\0" <> channel
      assert publish(context.connections, channel, payload) == 1
      assert_receive {:fanout, ^channel, ^payload}
    end

    for conn <- context.connections, do: Redix.command!(conn, ~w(CLIENT KILL TYPE pubsub))

    for channel <- @channels do
      assert_receive {:gap, ^channel}, 5000
      assert publish(context.connections, channel, "back") == 1
      assert_receive {:fanout, ^channel, "back"}
    end
  end
end
