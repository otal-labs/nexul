import { QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { useFetchMessages } from "@/hooks/ChatHooks";
import { reactionFollower, useReactToMessage } from "@/hooks/ReactionHooks";
import type { Message } from "@/models/Chat";
import { followFrame, seeded } from "@/test/followFrame";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), put: vi.fn() }, errorMessage: () => "offline" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

it("a refused removal leaves the chips in the order they had", async () => {
  const reactions = [{ emoji: "👍", user_ids: ["u-1"] }, { emoji: "🎉", user_ids: ["u-2"] }];
  const posted = { id: "m-1", conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: "ship it", mentions: null, created_at: "", updated_at: "", reactions };
  vi.mocked(api.get).mockResolvedValue({ data: [posted] });
  vi.mocked(api.put).mockRejectedValue(new Error("offline"));
  const client = seeded([]);
  const { result } = renderHook(() => ({ thread: useFetchMessages("c-1"), react: useReactToMessage("c-1") }), {
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  });
  await waitFor(() => expect(result.current.thread.data).toBeDefined());
  await act(() => result.current.react.mutateAsync({ messageId: "m-1", userId: "u-1", emoji: "👍", reacted: false }).catch(() => undefined));
  await waitFor(() => expect(client.getQueryData<Message[]>(["getChatMessages", "c-1", undefined])?.[0]?.reactions).toEqual(reactions));
});

describe("the reaction follower", () => {
  it("adds and removes someone's reaction on the cached message", async () => {
    const posted = { id: "m-1", conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: "ship it", mentions: null, created_at: "", updated_at: "" };
    const client = seeded([[["getChatMessages", "c-1", undefined], [posted]]]);
    const react = (reacted: boolean) =>
      followFrame(reactionFollower, "chat.message.reactions_changed", { conversation_id: "c-1", message_id: "m-1", user_id: "u-2", emoji: "🚀", reacted }, client);
    await react(true);
    expect(client.getQueryData<Message[]>(["getChatMessages", "c-1", undefined])?.[0]?.reactions).toEqual([{ emoji: "🚀", user_ids: ["u-2"] }]);
    await react(false);
    expect(client.getQueryData<Message[]>(["getChatMessages", "c-1", undefined])?.[0]?.reactions ?? []).toEqual([]);
  });
});
