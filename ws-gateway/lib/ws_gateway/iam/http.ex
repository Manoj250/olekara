defmodule WsGateway.IAM.HTTP do
  @behaviour WsGateway.IAM

  alias WsGateway.Fault

  @impl WsGateway.IAM
  def verify(token) do
    with {:ok, body} <- post("/svc/v1/sessions/verify", %{token: token}),
         {:ok, expires_at, _offset} <- DateTime.from_iso8601(body["expires_at"]) do
      {:ok, %{user_id: body["user_id"], session_id: body["session_id"], expires_at: expires_at}}
    end
  end

  @impl WsGateway.IAM
  def access(checks) do
    body = %{checks: for({chat_id, user_id} <- checks, do: %{chat_id: chat_id, user_id: user_id})}

    with {:ok, %{"answers" => answers}} <- post("/svc/v1/access", body) do
      {:ok, Enum.map(answers, &access_of/1)}
    end
  end

  defp access_of(%{"can_read" => true} = answer),
    do: %{can_read: true, can_send: answer["can_send"], kind: answer["kind"]}

  defp access_of(_no_access), do: %{can_read: false, can_send: false}

  @impl WsGateway.IAM
  def live_sessions(session_ids) do
    with {:ok, body} <- post("/svc/v1/sessions/live", %{session_ids: session_ids}),
         do: {:ok, body["session_ids"]}
  end

  defp post(path, body) do
    config = Application.fetch_env!(:ws_gateway, __MODULE__)

    [
      base_url: config[:url],
      headers: [{"x-api-key", config[:key]}],
      receive_timeout: config[:timeout],
      retry: false
    ]
    |> Keyword.merge(Keyword.take(config, [:plug]))
    |> Req.post(url: path, json: body)
    |> answer()
  end

  defp answer({:ok, %{status: 200, body: body}}), do: {:ok, body}

  defp answer({:ok, %{status: 401, body: %{"code" => "AUTH_TOKEN_INVALID"}}}),
    do: {:error, Fault.token_invalid()}

  defp answer(_other), do: {:error, Fault.iam_unavailable()}
end
