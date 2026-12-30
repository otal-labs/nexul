import { fireEvent, render, screen } from "@testing-library/react-native";
import { Platform } from "react-native";

import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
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

  it("takes a disabled button's own fill away, with no lower opacity", async () => {
    await render(
      <Button disabled>
        <Text>Save</Text>
      </Button>,
    );
    expect(classOf("Save")).not.toMatch(/(^|\s)opacity-/);
    expect(classOf("Save")).not.toMatch(/(^|\s)bg-brand(\/|\s|$)/);
    expect(screen.getByText("Save").props.className).toMatch(/text-muted-foreground/);
  });

  it("keeps a busy button's fill and text and blocks its press", async () => {
    const onPress = jest.fn();
    await render(
      <Button aria-busy onPress={onPress}>
        <Text>Run</Text>
      </Button>,
    );
    expect(classOf("Run")).toMatch(/(^|\s)bg-brand(\s|$)/);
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
  it("gives a labelled button of any size a minimum height, never a fixed one", async () => {
    const sizes = ["default", "sm", "lg"] as const;
    await render(
      <>
        {sizes.map((size) => (
          <Button key={size} size={size}>
            <Text>{size}</Text>
          </Button>
        ))}
      </>,
    );
    expect(sizes.filter((size) => !/(^|\s)min-h-\d+/.test(classOf(size)) || /(^|\s)h-\d+/.test(classOf(size)))).toEqual([]);
  });
});
