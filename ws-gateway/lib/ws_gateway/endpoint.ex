defmodule WsGateway.Endpoint do
  use Phoenix.Endpoint, otp_app: :ws_gateway

  # A 64 KiB payload is 87,384 base64 characters; the rest is room for the envelope.
  @max_frame 96 * 1024

  socket "/socket", WsGateway.UserSocket,
    websocket: [max_frame_size: @max_frame],
    longpoll: false,
    auth_token: true

  plug :not_found

  defp not_found(conn, _options), do: send_resp(conn, 404, "")
end
