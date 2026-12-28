defmodule WsGateway.MetricsTest do
  # Metrics cover the whole node, so no other test may run meanwhile.
  use WsGateway.ChannelCase, async: false

  alias WsGateway.{Fault, Metrics}

  defp value(series) do
    text = IO.iodata_to_binary(Metrics.scrape())

    case Regex.run(~r/^#{Regex.escape(series)} (\S+)$/m, text) do
      [_line, value] -> value |> Float.parse() |> elem(0)
      nil -> 0
    end
  end

  defp growth(series, action) do
    before = value(series)
    action.()
    value(series) - before
  end

  # A process that ends leaves the count a moment later.
  defp settles_at?(series, wanted),
    do: Enum.any?(1..10_000, fn _try -> value(series) == wanted end)

  test "open sockets and chats are counted while they live" do
    assert settles_at?("sockets_open", 0)
    assert settles_at?("chats_open", 0)
    chat = open_chat(%{})
    assert value("sockets_open") == 1
    assert value("chats_open") == 1

    Process.unlink(chat.channel.channel_pid)
    leave(chat.channel)
    assert settles_at?("chats_open", 0)
    assert value("sockets_open") == 1
  end

  test "connects are measured by result" do
    assert growth(~s|socket_connect_duration_seconds_count{result="error"}|, fn ->
             open("no such token")
           end) == 1

    assert growth(~s|socket_connect_duration_seconds_count{result="ok"}|, fn ->
             open_chat(%{})
           end) == 1
  end

  test "joins are measured by result" do
    {token, _caller} = log_in()
    {:ok, socket} = open(token)

    assert growth(~s|channel_join_duration_seconds_count{result="error"}|, fn ->
             subscribe_and_join(socket, Fanout.chat(new_id()))
           end) == 1

    assert growth(~s|channel_join_duration_seconds_count{result="ok"}|, fn ->
             subscribe_and_join(socket, "inbox")
           end) == 1
  end

  test "frames are measured by event" do
    %{channel: channel} = open_chat(%{})

    assert growth(~s|channel_frame_duration_seconds_count{event="send"}|, fn ->
             ref = push(channel, "send", %{"msg_id" => new_id(), "payload" => "aGk="})
             assert_reply ref, :ok
           end) == 1
  end

  test "a made-up event name creates no series" do
    %{channel: channel} = open_chat(%{})
    Process.unlink(channel.channel_pid)
    monitor = Process.monitor(channel.channel_pid)
    push(channel, "made_up", %{})
    assert_receive {:DOWN, ^monitor, :process, _pid, _reason}

    refute IO.iodata_to_binary(Metrics.scrape()) =~ "made_up"
  end

  test "a refused send is counted by its code" do
    %{channel: channel} = open_chat(%{})

    assert growth(~s|errors_total{code="REQUEST_INVALID"}|, fn ->
             ref = push(channel, "send", %{})
             assert_reply ref, :error, %{code: "REQUEST_INVALID"}
           end) == 1
  end

  test "a logged fault is counted by its code" do
    assert growth(~s|errors_total{code="SOCKET_TOO_SLOW"}|, fn ->
             Fault.warn(Fault.socket_too_slow(), "closed")
           end) == 1
  end

  test "a crash of the metrics closes no socket" do
    endpoint = Process.whereis(@endpoint)
    metrics = metrics_pid()
    Process.exit(metrics, :kill)
    assert Enum.any?(1..100_000, fn _try -> metrics_pid() not in [metrics, :restarting] end)

    assert Process.whereis(@endpoint) == endpoint
    assert value("beam_processes") > 0
  end

  defp metrics_pid do
    {_id, pid, _type, _modules} =
      WsGateway.Supervisor |> Supervisor.which_children() |> List.keyfind(Metrics, 0)

    pid
  end

  test "durations are exported in seconds" do
    duration = System.convert_time_unit(1500, :millisecond, :native)

    assert_in_delta growth(~s|channel_frame_duration_seconds_sum{event="send"}|, fn ->
                      :telemetry.execute(
                        [:phoenix, :channel_handled_in],
                        %{duration: duration},
                        %{event: "send"}
                      )
                    end),
                    1.5,
                    0.001
  end
end
