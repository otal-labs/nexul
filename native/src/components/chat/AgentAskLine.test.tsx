import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { AgentAsk } from "@nexul/client-core/chat";

import { api } from "@/api/client";
import { AgentAskLine } from "@/components/chat/AgentAskLine";
import { getMeKey } from "@/hooks/AuthHooks";
import { getChatMessagesKey } from "@/hooks/ChatHooks";
import type { Message } from "@/models/Chat";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

const question: Message = {
  id: "m1",
  conversation_id: "c1",
  author_id: "agent",
  author_kind: "agent",
  body: "Which branch holds the fix?",
  mentions: null,
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:00:00Z",
  ask: { target_id: "me", status: "asked" },
};

const renderLine = async (ask: AgentAsk) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity, staleTime: Infinity } } });
  client.setQueryData([getMeKey], { user: { id: "me" } });
  client.setQueryData([getChatMessagesKey, "c1"], [question]);
  await render(
    <QueryClientProvider client={client}>
      <AgentAskLine messageId="m1" ask={ask} />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  jest.mocked(api.put).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (path: string) => (path.endsWith("/people") ? { people: [] } : []));
});

describe("AgentAskLine", () => {
  test("a refused answer shows why and keeps both choices", async () => {
    jest.mocked(api.put).mockRejectedValue(new Error("the question has expired"));
    await renderLine({ target_id: "me", status: "asked" });

    await userEvent.setup().press(screen.getByRole("button", { name: "Decline" }));

    expect(api.put).toHaveBeenCalledWith("/api/chat/messages/m1/ask", { accept: false });
    expect(await screen.findByText("the question has expired")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Let my Agent answer" })).toBeTruthy();
  });

  test("the member asked lets their Agent answer, and the thread takes the server's copy", async () => {
    jest.mocked(api.put).mockResolvedValue({ ...question, ask: { target_id: "me", status: "accepted" } });
    const client = await renderLine({ target_id: "me", status: "asked" });
    expect(screen.getByText("Agent question for your Agent · Waiting for you to agree")).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: "Let my Agent answer" }));

    expect(api.put).toHaveBeenCalledWith("/api/chat/messages/m1/ask", { accept: true });
    expect(client.getQueryData<Message[]>([getChatMessagesKey, "c1"])?.[0]?.ask?.status).toBe("accepted");
  });

  test("anyone else, or a decided question, reads the status with no choices", async () => {
    await renderLine({ target_id: "bob", status: "asked" });
    expect(screen.getByText("Agent question for bob's Agent · Waiting for bob to agree")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();

    await renderLine({ target_id: "me", status: "replied" });
    expect(screen.getByText("Agent question for your Agent · The Agent replied below")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
