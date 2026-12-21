import { fireEvent, render, screen } from "@testing-library/react-native";

import { OptionRow } from "@/components/docs/clarification/ClarificationOptions";
import { RadioGroup } from "@/components/ui/radio-group";
import { haptics } from "@/lib/haptics";

jest.mock("@/lib/haptics", () => ({ haptics: { selection: jest.fn(), toggle: jest.fn() } }));

beforeEach(() => jest.clearAllMocks());

describe("OptionRow", () => {
  it("ticks for a new radio choice, not for the one already chosen", async () => {
    await render(
      <RadioGroup value="Yes" onValueChange={() => {}}>
        <OptionRow option={{ label: "Yes" }} first checked multi={false} onPress={() => {}} />
        <OptionRow option={{ label: "No" }} first={false} checked={false} multi={false} onPress={() => {}} />
      </RadioGroup>,
    );
    await fireEvent.press(screen.getByRole("radio", { name: "Yes" }));
    expect(haptics.selection).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole("radio", { name: "No" }));
    expect(haptics.selection).toHaveBeenCalledTimes(1);
    expect(haptics.toggle).not.toHaveBeenCalled();
  });

  it("taps lightly for a checkbox either way, since unticking is a change too", async () => {
    const onPress = jest.fn();
    await render(<OptionRow option={{ label: "Logs" }} first checked multi onPress={onPress} />);
    await fireEvent.press(screen.getByRole("checkbox", { name: "Logs" }));
    expect(haptics.toggle).toHaveBeenCalledTimes(1);
    expect(haptics.selection).not.toHaveBeenCalled();
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});
