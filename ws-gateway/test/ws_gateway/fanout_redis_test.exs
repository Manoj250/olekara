defmodule WsGateway.FanoutRedisTest do
  use ExUnit.Case

  alias WsGateway.Fanout.Redis
  alias WsGateway.RedisCluster

  # One on each shard, and two that share a shard.
  @channels ["chat:a", "chat:b", "chat:c", "chat:d", "chat:e"]

  setup do
    cluster = start_supervised!({RedisCluster, 3})
    start_supervised!({Redis, nodes: Enum.take(RedisCluster.nodes(cluster), 1)})
    %{cluster: cluster}
  end

  defp subscriber(channel) do
    test = self()

    start_supervised!(
      {Task,
       fn ->
         :ok = Redis.subscribe(channel)
         send(test, {:ready, self()})
         relay(test)
       end},
      id: make_ref()
    )

    receive do: ({:ready, pid} -> pid)
  end

  defp relay(test) do
    receive do: (message -> send(test, {self(), message}))
    relay(test)
  end

  defp stop(pid) do
    ref = Process.monitor(pid)
    Process.exit(pid, :shutdown)
    assert_receive {:DOWN, ^ref, _, _, _}
  end

  test "a message reaches its subscriber from whichever shard owns the channel", context do
    for channel <- @channels do
      :ok = Redis.subscribe(channel)
      assert RedisCluster.publish(context.cluster, channel, "\0" <> channel) == 1
      payload = "\0" <> channel
      assert_receive {:fanout, ^channel, ^payload}
    end
  end

  test "subscribing waits until Redis has confirmed", %{cluster: cluster} do
    RedisCluster.hold(cluster)
    task = Task.async(fn -> Redis.subscribe("chat:a") end)
    RedisCluster.await_held(cluster)
    assert Task.yield(task, 0) == nil
    RedisCluster.release(cluster)
    assert Task.await(task) == :ok
  end

  test "local processes share one subscription until the last one ends", %{cluster: cluster} do
    first = subscriber("chat:a")
    second = subscriber("chat:a")
    assert RedisCluster.publish(cluster, "chat:a", "hi") == 1
    assert_receive {^first, {:fanout, "chat:a", "hi"}}
    assert_receive {^second, {:fanout, "chat:a", "hi"}}

    stop(first)
    assert RedisCluster.publish(cluster, "chat:a", "still here") == 1
    assert_receive {^second, {:fanout, "chat:a", "still here"}}

    stop(second)
    RedisCluster.await_subscribers(cluster, "chat:a", 0)
  end

  test "a lost connection comes back and announces a gap on every channel", context do
    for channel <- @channels, do: :ok = Redis.subscribe(channel)
    refute_received {:gap, _channel}
    RedisCluster.disconnect(context.cluster)

    for channel <- @channels do
      assert_receive {:gap, ^channel}, 5000
      assert RedisCluster.publish(context.cluster, channel, "back") == 1
      assert_receive {:fanout, ^channel, "back"}
    end
  end

  test "a channel follows its slot to another shard and announces a gap", %{cluster: cluster} do
    :ok = Redis.subscribe("chat:a")
    RedisCluster.move(cluster, "chat:a")

    assert_receive {:gap, "chat:a"}, 5000
    assert RedisCluster.publish(cluster, "chat:a", "moved") == 1
    assert_receive {:fanout, "chat:a", "moved"}
  end

  test "a stale slot map is refreshed on the first refusal, without a gap", %{cluster: cluster} do
    RedisCluster.move(cluster, "chat:a")
    assert Redis.subscribe("chat:a") == :ok
    assert RedisCluster.publish(cluster, "chat:a", "hi") == 1
    assert_receive {:fanout, "chat:a", "hi"}
    refute_received {:gap, _channel}
  end

  test "an unreachable cluster stops the pod from starting" do
    stop_supervised!(Redis)
    Process.flag(:trap_exit, true)
    assert {:error, _reason} = Redis.start_link(nodes: [{"127.0.0.1", 1}])
  end
end
