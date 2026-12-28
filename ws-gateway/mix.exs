defmodule WsGateway.MixProject do
  use Mix.Project

  def project do
    [
      app: :ws_gateway,
      version: "0.1.0",
      elixir: "~> 1.20",
      elixirc_paths: elixirc_paths(Mix.env()),
      start_permanent: Mix.env() == :prod,
      deps: deps()
    ]
  end

  def application, do: [mod: {WsGateway.Application, []}, extra_applications: [:logger]]

  defp elixirc_paths(:test), do: ["lib", "test/support"]
  defp elixirc_paths(_env), do: ["lib"]

  defp deps do
    [
      {:phoenix, "1.8.19"},
      {:bandit, "1.16.0"},
      {:jason, "1.4.5"},
      {:protobuf, "0.17.1"},
      {:req, "0.7.5"},
      {:brod, "4.7.2"},
      {:redix, "1.10.0"},
      {:peep, "6.1.0"},
      {:telemetry_metrics, "1.2.0"},
      {:credo, "1.7.19", only: [:dev, :test], runtime: false}
    ]
  end
end
