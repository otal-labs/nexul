import { fireEvent, render, screen } from "@testing-library/react-native";

import { PickerRow } from "@/components/PickerRow";
import { haptics } from "@/lib/haptics";

jest.mock("@/lib/haptics", () => ({ haptics: { selection: jest.fn() } }));

describe("PickerRow", () => {
  it("ticks for a new choice but not for the current one, whose tap only closes the sheet", async () => {
    const onPress = jest.fn();
    await render(
      <>
        <PickerRow label="High" selected onPress={onPress} />
        <PickerRow label="Low" selected={false} onPress={onPress} />
      </>,
    );
    await fireEvent.press(screen.getByRole("radio", { name: "High" }));
    expect(haptics.selection).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole("radio", { name: "Low" }));
    expect(haptics.selection).toHaveBeenCalledTimes(1);
    expect(onPress).toHaveBeenCalledTimes(2);
  });
});
