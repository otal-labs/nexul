import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { ScheduledMessage } from "@nexul/client-core/chat";

import { api } from "@/api/client";
import { ScheduledMessagesSheet } from "@/components/chat/ScheduledMessagesSheet";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: jest.fn() }),
  useLocalSearchParams: () => ({ conversationId: "c1" }),
}));

const weekly: ScheduledMessage = {
  id: "sm-1",
  conversation_id: "c1",
  author_id: "me",
  body: "Standup notes",
  starts_at: "2026-11-02T09:00:00.000Z",
  send_at: "2099-11-23T09:00:00.000Z",
  repeats: "weekly",
  timezone: "Europe/London",
  created_at: "2026-11-01T00:00:00Z",
  updated_at: "2026-11-01T00:00:00Z",
};

test("a second press made on purpose sends again, since the list it names is refreshed before the button is free", async () => {
  let stored = weekly;
  const sent = jest.fn();
  jest.mocked(api.get).mockImplementation(async () => [stored]);
  jest.mocked(api.post).mockImplementation(async (_url, body) => {
    if ((body as { expected_updated_at: string }).expected_updated_at !== stored.updated_at) throw new Error("just sent or changed");
    stored = { ...stored, updated_at: new Date(Date.parse(stored.updated_at) + 1000).toISOString() };
    sent();
    return { id: `m-${stored.updated_at}`, conversation_id: "c1" };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
  await render(
    <QueryClientProvider client={client}>
      <ScheduledMessagesSheet />
    </QueryClientProvider>,
  );
  const user = userEvent.setup();
  await user.press(await screen.findByRole("button", { name: "Send now" }));
  await waitFor(() => expect(sent).toHaveBeenCalledTimes(1));
  await waitFor(() => expect(screen.getByRole("button", { name: "Send now" })).toBeEnabled());

  await user.press(screen.getByRole("button", { name: "Send now" }));
  await waitFor(() => expect(sent).toHaveBeenCalledTimes(2));
  expect(screen.queryByText("just sent or changed")).toBeNull();
});
