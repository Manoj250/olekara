defmodule WsGateway.Ops do
  @moduledoc "Health and metrics, on a port of their own. See contracts/api/ops.yaml."

  @behaviour Plug

  import Plug.Conn

  alias WsGateway.{Fault, Metrics}

  def child_spec(options) do
    {key, listener} = Keyword.pop!(options, :key)
    Bandit.child_spec([plug: {__MODULE__, key}, startup_log: false] ++ listener)
  end

  @impl Plug
  def init(key), do: digest(key)

  @impl Plug
  def call(%{method: "GET", path_info: ["healthz"]} = conn, _want), do: send_resp(conn, 200, "")

  def call(%{method: "GET", path_info: ["metrics"]} = conn, want) do
    got = conn |> get_req_header("x-api-key") |> Enum.join() |> digest()

    if :crypto.hash_equals(got, want) do
      conn
      |> put_resp_content_type("text/plain; version=0.0.4")
      |> send_resp(200, Metrics.scrape())
    else
      refuse(conn, 401, Fault.service_key_invalid())
    end
  end

  def call(conn, _want), do: refuse(conn, 404, Fault.route_not_found())

  # Hashing first gives both sides one length, which hash_equals needs.
  defp digest(key), do: :crypto.hash(:sha256, key)

  defp refuse(conn, status, fault) do
    conn
    |> put_resp_content_type("application/json")
    |> send_resp(status, fault |> Fault.refuse() |> Jason.encode!())
  end
end
