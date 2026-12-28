defmodule WsGateway.Fault do
  require Logger

  @enforce_keys [:code, :retryable]
  defstruct [:code, :retryable]

  @type t :: %__MODULE__{code: String.t(), retryable: boolean()}

  @codes [
    token_invalid: {"AUTH_TOKEN_INVALID", false},
    service_key_invalid: {"AUTH_SERVICE_KEY_INVALID", false},
    route_not_found: {"ROUTE_NOT_FOUND", false},
    request_invalid: {"REQUEST_INVALID", false},
    chat_not_found: {"CHAT_NOT_FOUND", false},
    send_forbidden: {"CHAT_SEND_FORBIDDEN", false},
    request_limited: {"REQUEST_LIMITED", true},
    socket_too_slow: {"SOCKET_TOO_SLOW", true},
    iam_unavailable: {"IAM_UNAVAILABLE", true},
    bus_unavailable: {"BUS_UNAVAILABLE", true},
    fanout_unavailable: {"FANOUT_UNAVAILABLE", true}
  ]

  for {name, {code, retryable}} <- @codes do
    def unquote(name)(), do: %__MODULE__{code: unquote(code), retryable: unquote(retryable)}
  end

  @doc "Counts a fault and returns the body that tells the client."
  @spec refuse(t()) :: map()
  def refuse(%__MODULE__{code: code, retryable: retryable}) do
    count(code)
    %{code: code, retryable: retryable}
  end

  @doc "Counts and logs a fault that no client is told about."
  @spec warn(t(), String.t(), Logger.metadata()) :: :ok
  def warn(%__MODULE__{code: code}, message, metadata \\ []) do
    count(code)
    Logger.warning(message, [code: code, component: "ws-gateway"] ++ metadata)
  end

  defp count(code), do: :telemetry.execute([:ws_gateway, :fault], %{}, %{code: code})
end
