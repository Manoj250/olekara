defmodule WsGateway.SettingsTest do
  # Alone, because the environment is shared.
  use ExUnit.Case

  alias WsGateway.Settings

  @name "WS_GATEWAY_TEST_SETTING"

  setup do
    on_exit(fn -> System.delete_env(@name) end)
  end

  test "a setting that is not given keeps its default" do
    assert Settings.number(@name, 50) == 50
    assert Settings.duration(@name, "10s") == 10_000
  end

  test "a given setting wins" do
    System.put_env(@name, "7")
    assert Settings.number(@name, 50) == 7

    for {text, milliseconds} <- [{"500ms", 500}, {"3s", 3000}, {"2m", 120_000}, {"1h", 3_600_000}] do
      System.put_env(@name, text)
      assert Settings.duration(@name, "10s") == milliseconds
    end
  end

  test "an address may name one interface or all of them" do
    assert Settings.address(@name, ":9090") == [ip: :any, port: 9090]

    for {text, ip} <- [{"127.0.0.1:80", {127, 0, 0, 1}}, {"[::1]:80", {0, 0, 0, 0, 0, 0, 0, 1}}] do
      System.put_env(@name, text)
      assert Settings.address(@name, ":9090") == [ip: ip, port: 80]
    end
  end

  test "a required setting may be neither missing nor empty" do
    assert_raise ArgumentError, "#{@name} is required", fn -> Settings.text(@name) end
    System.put_env(@name, "")
    assert_raise ArgumentError, "#{@name} is required", fn -> Settings.text(@name) end
  end

  test "a bad setting is named, but its value is not repeated" do
    for bad <- ["hunter2", "0", "-5", "10 s", "10", ""] do
      System.put_env(@name, bad)
      error = assert_raise ArgumentError, fn -> Settings.duration(@name, "10s") end
      assert error.message == "#{@name} must be a duration such as 10s"
    end

    for bad <- ["hunter2", "0", "-5", "5x", ""] do
      System.put_env(@name, bad)
      error = assert_raise ArgumentError, fn -> Settings.number(@name, 50) end
      assert error.message == "#{@name} must be a positive number"
    end

    for bad <- ["hunter2", "9090", "somewhere:80", ":port", ""] do
      System.put_env(@name, bad)
      error = assert_raise ArgumentError, fn -> Settings.address(@name, ":9090") end
      assert error.message == "#{@name} must be an address such as :9090"
    end
  end
end
