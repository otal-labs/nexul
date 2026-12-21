import { fireEvent, render, screen } from "@testing-library/react-native";
import { Platform } from "react-native";

import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Toggle } from "@/components/ui/toggle";
import { haptics } from "@/lib/haptics";

jest.mock("@/lib/haptics", () => ({ haptics: { warning: jest.fn() } }));

const classOf = (name: string) => String(screen.getByRole("button", { name }).props.className ?? "");

describe("Button", () => {
  it("warns in the hand when a destructive button confirms, and only then", async () => {
    const onPress = jest.fn();
    await render(
      <>
        <Button variant="destructive" onPress={onPress}>
          <Text>Delete</Text>
        </Button>
        <Button onPress={onPress}>
          <Text>Save</Text>
        </Button>
      </>,
    );
    await fireEvent.press(screen.getByRole("button", { name: "Save" }));
    expect(haptics.warning).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole("button", { name: "Delete" }));
    expect(haptics.warning).toHaveBeenCalledTimes(1);
    expect(onPress).toHaveBeenCalledTimes(2);
  });

  it.each(["default", "destructive", "secondary", "outline"] as const)("draws a disabled %s button with no fill and no lower opacity", async (variant) => {
    await render(
      <Button variant={variant} disabled>
        <Text>Save</Text>
      </Button>,
    );
    expect(classOf("Save")).not.toMatch(/(^|\s)opacity-/);
    expect(classOf("Save")).not.toMatch(/(^|\s)bg-(brand|destructive-fill|secondary|card)(\/|\s|$)/);
    expect(screen.getByText("Save").props.className).toMatch(/text-muted-foreground/);
  });

  it.each([
    ["default", /(^|\s)bg-brand(\s|$)/],
    ["destructive", /(^|\s)bg-destructive-fill(\s|$)/],
  ] as const)("keeps a busy %s button's fill and text and blocks its press", async (variant, fill) => {
    const onPress = jest.fn();
    await render(
      <Button variant={variant} aria-busy onPress={onPress}>
        <Text>Run</Text>
      </Button>,
    );
    expect(classOf("Run")).toMatch(fill);
    expect(classOf("Run")).not.toMatch(/bg-transparent/);
    expect(screen.getByText("Run").props.className).not.toMatch(/text-muted-foreground/);
    fireEvent.press(screen.getByRole("button", { name: "Run" }));
    expect(onPress).not.toHaveBeenCalled();
  });

  it("tells accessibility it is neither busy nor disabled once its action settles", async () => {
    const { rerender } = await render(
      <Button aria-busy>
        <Text>Run</Text>
      </Button>,
    );
    expect(screen.getByRole("button", { name: "Run" }).props.accessibilityState).toMatchObject({ busy: true, disabled: true });

    await rerender(
      <Button aria-busy={false}>
        <Text>Run</Text>
      </Button>,
    );
    expect(screen.getByRole("button", { name: "Run" }).props.accessibilityState).toMatchObject({ busy: false, disabled: false });
  });

  it("keeps an Android button's name while it works, saying disabled rather than busy", async () => {
    const os = jest.replaceProperty(Platform, "OS", "android");
    try {
      await render(
        <Button aria-busy>
          <Text>Run</Text>
        </Button>,
      );
      expect(screen.getByRole("button", { name: "Run" }).props.accessibilityState).toMatchObject({ busy: false, disabled: true });
    } finally {
      os.restore();
    }
  });

  // A fixed height clips the label at the largest system text size; a minimum lets the button grow.
  it.each(["default", "sm", "lg"] as const)("gives a %s button a minimum height, never a fixed one", async (size) => {
    await render(
      <Button size={size}>
        <Text>Run</Text>
      </Button>,
    );
    expect(classOf("Run")).toMatch(/(^|\s)min-h-\d+/);
    expect(classOf("Run")).not.toMatch(/(^|\s)h-\d+/);
  });

  it.each(["default", "sm", "lg"] as const)("gives a %s toggle a minimum height, never a fixed one", async (size) => {
    await render(
      <Toggle size={size} pressed={false} onPressedChange={() => undefined} aria-label="Daily">
        <Text>Daily</Text>
      </Toggle>,
    );
    const className = String(screen.getByLabelText("Daily").props.className ?? "");
    expect(className).toMatch(/(^|\s)min-h-\d+/);
    expect(className).not.toMatch(/(^|\s)(sm:)?h-\d+/);
  });
});
