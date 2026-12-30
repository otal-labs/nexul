import { render, screen } from "@testing-library/react-native";

import { StyleSheet } from "react-native";

import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";

jest.mock("@/hooks/WorkspaceHooks", () => ({ useAreaAccess: () => () => true , areaAccessNow: () => () => true }));

test("with maxLines it keeps that many source lines and clamps each rendered line, so one long line can't run the full height", async () => {
  const long = "x ".repeat(2000).trim();
  await render(<DiscordMarkdown text={`${long}\nsecond\nthird`} maxLines={2} />);

  expect(screen.getByText(long).props.numberOfLines).toBe(2);
  expect(screen.getByText("second").props.numberOfLines).toBe(2);
  expect(screen.queryByText("third")).toBeNull();
});

test("a bullet and a quote's edge sit on the side their own line is written from", async () => {
  await render(<DiscordMarkdown text={"- `npm` عنصر\n- item\n> **اقتباس**"} />);
  const row = (word: string) => StyleSheet.flatten(screen.getByText(word, { exact: false }).parent?.props.style);

  expect(row("عنصر")).toMatchObject({ direction: "rtl" });
  expect(row("item")?.direction).toBeUndefined();
  expect(StyleSheet.flatten(screen.getByText("اقتباس").parent?.parent?.props.style)).toMatchObject({ direction: "rtl" });
});
