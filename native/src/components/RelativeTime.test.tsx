import { act, render, screen } from "@testing-library/react-native";
import { Text } from "react-native";

import { TimeAgo } from "@/components/RelativeTime";
import { useClockStore } from "@/stores/clockStore";

test("an age in a sentence reads just now under a minute, then follows the clock", async () => {
  const at = Date.parse("2026-12-28T10:00:00Z");
  useClockStore.setState({ now: at + 20_000 });
  await render(
    <Text>
      last <TimeAgo iso="2026-12-28T10:00:00Z" />
    </Text>,
  );
  expect(screen.getByText("last just now")).toBeTruthy();

  await act(async () => useClockStore.setState({ now: at + 5 * 60_000 }));

  expect(screen.getByText("last 5m ago")).toBeTruthy();
});
