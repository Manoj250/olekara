defmodule WsGateway.IAM.HTTPTest do
  use ExUnit.Case, async: true

  alias WsGateway.Fault
  alias WsGateway.IAM.HTTP

  @config [url: "http://iam", key: "key", timeout: 1000, plug: {Req.Test, HTTP}]

  setup_all do
    Application.put_env(:ws_gateway, HTTP, @config)
    on_exit(fn -> Application.delete_env(:ws_gateway, HTTP) end)
  end

  defp answer(path, status \\ 200, body) do
    Req.Test.stub(HTTP, fn conn ->
      assert conn.request_path == path
      assert Plug.Conn.get_req_header(conn, "x-api-key") == ["key"]
      conn |> Plug.Conn.put_status(status) |> Req.Test.json(body)
    end)
  end

  test "verify returns the session behind a token" do
    answer("/svc/v1/sessions/verify", %{
      user_id: "u",
      session_id: "s",
      device_id: "d",
      expires_at: "2026-12-27T10:00:00Z"
    })

    assert HTTP.verify("token") ==
             {:ok, %{user_id: "u", session_id: "s", expires_at: ~U[2026-12-27 10:00:00Z]}}
  end

  test "only a bad token is the user's fault" do
    answer("/svc/v1/sessions/verify", 401, %{code: "AUTH_TOKEN_INVALID"})
    assert HTTP.verify("token") == {:error, Fault.token_invalid()}

    answer("/svc/v1/sessions/verify", 401, %{code: "AUTH_SERVICE_KEY_INVALID"})
    assert HTTP.verify("token") == {:error, Fault.iam_unavailable()}
  end

  test "a timeout means iam is unavailable" do
    Req.Test.stub(HTTP, &Req.Test.transport_error(&1, :timeout))
    assert HTTP.live_sessions(["s"]) == {:error, Fault.iam_unavailable()}
  end

  test "access and live sessions are read from the body" do
    answer("/svc/v1/access", %{answers: [%{can_read: true, can_send: false, kind: "direct"}]})
    assert HTTP.access([{"c", "u"}]) == {:ok, [%{can_read: true, can_send: false, kind: "direct"}]}

    answer("/svc/v1/sessions/live", %{session_ids: ["s"]})
    assert HTTP.live_sessions(["s", "t"]) == {:ok, ["s"]}
  end
end
