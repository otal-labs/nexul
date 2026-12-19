import { render, screen, userEvent } from "@testing-library/react-native";

import { MessageRow } from "@/components/chat/MessageRow";
import type { Message } from "@/models/Chat";

jest.mock("expo-router", () => ({ router: { push: jest.fn() }, useRouter: () => ({ push: jest.fn() }) }));
jest.mock("@/hooks/WorkspaceHooks", () => ({ useCurrentWorkspaceId: () => "ws-1", useAreaAccess: () => () => true }));
jest.mock("@/hooks/PeopleHooks", () => ({
  usePersonLookup: () => (id: string) => ({ user_id: id, login: "alice", display_name: "Alice", avatar_url: "" }),
}));
jest.mock("react-native-enriched-markdown", () => {
  const { Text } = jest.requireActual("react-native");
  return { EnrichedMarkdownText: ({ markdown }: { markdown: string }) => <Text>{markdown}</Text> };
});

const page = "<p>Total: <b id=t></b></p><script>t.textContent = 42</script>";
const body = `Here is the chart:\n\n\`\`\`html-page\n${page}\n\`\`\``;

const message = (over: Partial<Message>): Message => ({
  id: "m-1",
  conversation_id: "c-1",
  author_id: "u-2",
  author_kind: "user",
  body,
  mentions: null,
  created_at: "2026-12-19T10:00:00Z",
  updated_at: "2026-12-19T10:00:00Z",
  ...over,
});

describe("a chat message's html-page fence", () => {
  // A stranger's page could load from anywhere and ask for anything, so mail and webhooks never get a Run.
  test.each([
    ["a mailed post", { via: "email" }],
    ["an external author's post", { author_kind: "external" as const }],
    ["an agent's ask of another member's agent", { author_kind: "agent" as const, via: "ask" }],
  ])("%s keeps the fence as code", async (_name, over) => {
    await render(<MessageRow message={message(over)} own={false} />);

    expect(screen.getByText(page)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Run page" })).toBeNull();
  });

  test("a member's post names its author and runs nothing until Run, its source a tap away", async () => {
    await render(<MessageRow message={message({})} own={false} />);

    expect(screen.getByText("Page from Alice")).toBeTruthy();
    expect(screen.queryByTestId("webview")).toBeNull();
    expect(screen.queryByText(page)).toBeNull();

    await userEvent.press(screen.getByRole("button", { name: "Show code" }));
    expect(screen.getByText(page)).toBeTruthy();

    await userEvent.press(screen.getByRole("button", { name: "Run page" }));
    expect(screen.getByTestId("webview").props.source.html).toContain("t.textContent = 42");
  });

  test.each([
    ["the Agent's reply", { author_kind: "agent" as const }, false, "Page from the Agent"],
    ["your own post, under your name as the web shows it", {}, true, "Page from Alice"],
  ])("%s offers its page", async (_name, over, own, label) => {
    await render(<MessageRow message={message(over)} own={own} />);

    expect(screen.getByText(label)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Run page" })).toBeTruthy();
  });
});
