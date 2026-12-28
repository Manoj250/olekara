defmodule WsGateway.Bus.Murmur2Test do
  use ExUnit.Case, async: true

  alias WsGateway.Bus.Murmur2

  # Vectors come from UtilsTest.java in apache/kafka.
  for {key, want} <- [
        {"21", -973_932_308},
        {"foobar", -790_332_482},
        {"a-little-bit-long-string", -985_981_536},
        {"a-little-bit-longer-string", -1_486_304_829},
        {"lkjh234lh9fiuh90y23oiuhsafujhadof229phr9h19h89h8", -58_897_971},
        {"abc", 479_470_107}
      ] do
    test "hashes #{key} as Kafka does" do
      <<signed::signed-32>> = <<Murmur2.hash(unquote(key))::32>>
      assert signed == unquote(want)
    end
  end
end
