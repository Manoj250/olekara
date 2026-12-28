defmodule WsGateway.OpsTest do
  use ExUnit.Case, async: true

  import Plug.Test

  alias WsGateway.Ops

  @key "a metrics key"

  defp get(path, headers \\ []) do
    conn =
      Enum.reduce(headers, conn(:get, path), fn {k, v}, c -> Plug.Conn.put_req_header(c, k, v) end)

    Ops.call(conn, Ops.init(@key))
  end

  test "anyone may ask for health" do
    assert get("/healthz").status == 200
  end

  test "metrics need the key" do
    for headers <- [[], [{"x-api-key", "guess"}], [{"x-api-key", ""}]] do
      response = get("/metrics", headers)
      assert response.status == 401
      assert Jason.decode!(response.resp_body)["code"] == "AUTH_SERVICE_KEY_INVALID"
    end

    response = get("/metrics", [{"x-api-key", @key}])
    assert response.status == 200

    assert Plug.Conn.get_resp_header(response, "content-type") == [
             "text/plain; version=0.0.4; charset=utf-8"
           ]

    assert response.resp_body =~ "sockets_open"
  end

  test "nothing else is served" do
    response = get("/socket")
    assert response.status == 404
    assert Jason.decode!(response.resp_body)["code"] == "ROUTE_NOT_FOUND"
  end
end
