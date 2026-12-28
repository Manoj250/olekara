defmodule WsGateway.Phone do
  @moduledoc "A WebSocket client on a real connection, which reads only when told to."

  @text 0x81
  @receive_timeout 5000

  @spec connect(:inet.port_number(), String.t()) :: :gen_tcp.socket()
  def connect(port, token) do
    {:ok, phone} = :gen_tcp.connect(~c"127.0.0.1", port, [:binary, active: false])
    bearer = "base64url.bearer.phx." <> Base.url_encode64(token, padding: false)

    :ok =
      :gen_tcp.send(phone, [
        "GET /socket/websocket?vsn=2.0.0 HTTP/1.1\r\nHost: localhost\r\n",
        "Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n",
        "Sec-WebSocket-Key: #{Base.encode64(:crypto.strong_rand_bytes(16))}\r\n",
        "Sec-WebSocket-Protocol: phoenix, #{bearer}\r\n\r\n"
      ])

    "HTTP/1.1 101" <> _headers = read_headers(phone, "")
    phone
  end

  def join(phone, topic) do
    push(phone, ["1", "1", topic, "phx_join", %{}])
    [_join_ref, _ref, ^topic, "phx_reply", %{"status" => "ok"}] = read(phone)
    :ok
  end

  # Clients must mask; a zero mask leaves the text as it is.
  defp push(phone, frame) do
    text = Jason.encode!(frame)
    size = byte_size(text)
    true = size < 126
    :ok = :gen_tcp.send(phone, [<<@text, 1::1, size::7, 0::32>>, text])
  end

  @spec read(:gen_tcp.socket()) :: list()
  def read(phone) do
    <<@text, short>> = bytes(phone, 2)

    size =
      case short do
        126 -> phone |> bytes(2) |> :binary.decode_unsigned()
        127 -> phone |> bytes(8) |> :binary.decode_unsigned()
        size -> size
      end

    phone |> bytes(size) |> Jason.decode!()
  end

  defp read_headers(phone, read) do
    if String.ends_with?(read, "\r\n\r\n"),
      do: read,
      else: read_headers(phone, read <> bytes(phone, 1))
  end

  defp bytes(phone, count) do
    {:ok, bytes} = :gen_tcp.recv(phone, count, @receive_timeout)
    bytes
  end
end
