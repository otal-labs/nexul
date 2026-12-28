import { render, screen } from "@testing-library/react-native";
import { Dimensions, StyleSheet } from "react-native";

import { ReasonPopover } from "@/components/action/ReasonPopover";

const { height } = Dimensions.get("window");
const placeOf = async (y: number) => {
  await render(<ReasonPopover name="Keep change" reason="Your role can't change DNS" anchor={{ x: 16, y, width: 120, height: 44 }} onClose={() => undefined} />);
  const { top, bottom } = StyleSheet.flatten(screen.getByText("Keep change is locked").parent!.props.style);
  return { top, bottom };
};

test("the reason opens under a control high on the screen", async () => {
  expect(await placeOf(100)).toEqual({ top: 152, bottom: undefined });
});

test("the reason opens over a control by the bottom edge, where it would be cut off below", async () => {
  expect(await placeOf(height - 60)).toEqual({ top: undefined, bottom: 68 });
});
