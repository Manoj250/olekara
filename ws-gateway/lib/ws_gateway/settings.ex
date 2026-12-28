defmodule WsGateway.Settings do
  @moduledoc "Reads settings from the environment. A bad one stops the start, named but not shown."

  @units %{"ms" => 1, "s" => 1000, "m" => 60_000, "h" => 3_600_000}

  @spec number(String.t(), pos_integer()) :: pos_integer()
  def number(name, default) do
    case name |> System.get_env("#{default}") |> Integer.parse() do
      {number, ""} when number > 0 -> number
      _invalid -> raise ArgumentError, "#{name} must be a positive number"
    end
  end

  @doc "Takes one amount and unit, such as 500ms or 10s, and returns milliseconds."
  @spec duration(String.t(), String.t()) :: pos_integer()
  def duration(name, default) do
    case name |> System.get_env(default) |> Integer.parse() do
      {amount, unit} when amount > 0 and is_map_key(@units, unit) -> amount * @units[unit]
      _invalid -> raise ArgumentError, "#{name} must be a duration such as 10s"
    end
  end

  @spec text(String.t()) :: String.t()
  def text(name) do
    case System.get_env(name, "") do
      "" -> raise ArgumentError, "#{name} is required"
      value -> value
    end
  end

  @doc "Takes `host:port`, or `:port` for every interface, and returns listener options."
  @spec address(String.t(), String.t()) :: [ip: :any | :inet.ip_address(), port: 0..65_535]
  def address(name, default) do
    with %URI{host: host, port: port} when is_integer(port) <-
           URI.parse("//" <> System.get_env(name, default)),
         {:ok, ip} <- ip(host) do
      [ip: ip, port: port]
    else
      _invalid -> raise ArgumentError, "#{name} must be an address such as :9090"
    end
  end

  defp ip(nil), do: {:ok, :any}
  defp ip(host), do: host |> to_charlist() |> :inet.parse_strict_address()

  @spec nodes(String.t()) :: [{String.t(), :inet.port_number()}]
  def nodes(name) do
    for address <- list(name) do
      [host, port] = String.split(address, ":")
      {host, String.to_integer(port)}
    end
  end

  @spec list(String.t()) :: [String.t()]
  def list(name), do: name |> text() |> String.split(",")
end
