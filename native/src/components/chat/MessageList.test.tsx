import { act, render, screen } from "@testing-library/react-native";

import { MessageList } from "@/components/chat/MessageList";
import { useEntrance } from "@/lib/motion";
import type { Message } from "@/models/Chat";
import { useClockStore } from "@/stores/clockStore";

jest.mock("@/lib/motion", () => {
  const actual = jest.requireActual<typeof import("@/lib/motion")>("@/lib/motion");
  return { ...actual, useEntrance: jest.fn(actual.useEntrance) };
});
jest.mock("@/hooks/AuthHooks", () => ({ useFetchMe: () => ({ data: { user: { id: "me" } } }) }));
jest.mock("@/hooks/WorkspaceHooks", () => ({ useCurrentWorkspaceId: () => "ws-1" }));
jest.mock("@/hooks/PeopleHooks", () => ({ usePersonLookup: () => () => ({ user_id: "u", login: "alice", display_name: "Alice", avatar_url: "" }) }));
jest.mock("@/hooks/useTicketProjects", () => ({ useTicketProjects: () => [] }));
jest.mock("@/components/chat/MessageRow", () => {
  const { createElement } = jest.requireActual("react");
  const { Text } = jest.requireActual("react-native");
  return { MessageRow: ({ message }: { message: { body: string } }) => createElement(Text, null, message.body) };
});

const message = (id: string): Message => ({
  id,
  conversation_id: "c1",
  author_id: "alice",
  author_kind: "user",
  body: id,
  mentions: null,
  created_at: "2026-09-28T10:00:00Z",
  updated_at: "2026-09-28T10:00:00Z",
});

// A thread opens on the messages kept from last time, and the answer behind them can bring a screenful at once.
test("what the first answer adds to the kept messages stands still, and only a later arrival moves", async () => {
  const [kept, missed, live] = [message("kept"), message("missed"), message("live")];
  const moved = () => jest.mocked(useEntrance).mock.calls.length;
  const { rerender } = await render(<MessageList messages={[kept]} answered={false} />);

  await rerender(<MessageList messages={[kept, missed]} answered />);
  expect(screen.getByText("missed")).toBeTruthy();
  expect(moved()).toBe(0);

  await rerender(<MessageList messages={[kept, missed, live]} answered />);
  expect(screen.getByText("live")).toBeTruthy();
  expect(moved()).toBe(1);
});

test("a thread left open past midnight stops calling yesterday Today", async () => {
  jest.useFakeTimers({ now: new Date(2026, 8, 28, 23, 50) });
  useClockStore.getState().tick();
  await render(<MessageList messages={[{ ...message("late"), created_at: new Date(2026, 8, 28, 23, 40).toISOString() }]} answered />);
  expect(screen.getByText("Today")).toBeTruthy();

  jest.setSystemTime(new Date(2026, 8, 29, 8, 0));
  await act(async () => useClockStore.getState().tick());

  expect(screen.queryByText("Today")).toBeNull();
  expect(screen.getByText("Yesterday")).toBeTruthy();
  jest.useRealTimers();
});
