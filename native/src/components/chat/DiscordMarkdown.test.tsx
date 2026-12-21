import { render, screen } from "@testing-library/react-native";

import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";

jest.mock("@/hooks/WorkspaceHooks", () => ({ useAreaAccess: () => () => true }));

test("with maxLines it keeps that many source lines and clamps each rendered line, so one long line can't run the full height", async () => {
  const long = "x ".repeat(2000).trim();
  await render(<DiscordMarkdown text={`${long}\nsecond\nthird`} maxLines={2} />);

  expect(screen.getByText(long).props.numberOfLines).toBe(2);
  expect(screen.getByText("second").props.numberOfLines).toBe(2);
  expect(screen.queryByText("third")).toBeNull();
});
