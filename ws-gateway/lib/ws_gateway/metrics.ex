defmodule WsGateway.Metrics do
  @moduledoc "What operators can see of this pod, in the Prometheus text format."

  import Telemetry.Metrics

  alias WsGateway.Live

  defmodule Buckets do
    @moduledoc "The Go services' boundaries, in microseconds, because Peep adds up whole numbers."
    use Peep.Buckets.Custom,
      buckets: [
        5_000,
        10_000,
        25_000,
        50_000,
        100_000,
        250_000,
        500_000,
        1_000_000,
        2_500_000,
        5_000_000,
        10_000_000
      ]
  end

  def child_spec(_options), do: Peep.child_spec(name: __MODULE__, metrics: metrics())

  @spec scrape() :: iodata()
  def scrape do
    :telemetry.execute([:ws_gateway, :scrape], Map.merge(Live.counts(), runtime()))
    __MODULE__ |> Peep.get_all_metrics() |> Peep.Prometheus.export()
  end

  defp runtime do
    %{
      memory: :erlang.memory(:total),
      processes: :erlang.system_info(:process_count),
      run_queue: :erlang.statistics(:total_run_queue_lengths)
    }
  end

  # Every label has few values. An event no channel handles crashes it before it is measured.
  defp metrics do
    [
      counter("errors_total", event_name: [:ws_gateway, :fault], tags: [:code]),
      duration("socket_connect_duration_seconds", :socket_connected, :result),
      duration("channel_join_duration_seconds", :channel_joined, :result),
      duration("channel_frame_duration_seconds", :channel_handled_in, :event),
      gauge("sockets_open", :sockets),
      gauge("chats_open", :chats),
      gauge("beam_memory_bytes", :memory),
      gauge("beam_processes", :processes),
      gauge("beam_run_queue", :run_queue)
    ]
  end

  defp gauge(name, measurement),
    do: last_value(name, event_name: [:ws_gateway, :scrape], measurement: measurement)

  defp duration(name, event, tag) do
    distribution(name,
      event_name: [:phoenix, event],
      measurement: :duration,
      tags: [tag],
      unit: {:native, :microsecond},
      reporter_options: [peep_bucket_calculator: Buckets, peep_export_conversion_factor: 1.0e-6]
    )
  end
end
