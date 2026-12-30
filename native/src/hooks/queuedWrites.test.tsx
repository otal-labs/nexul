import { QueryClient, QueryClientProvider, notifyManager, onlineManager } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { api } from "@/api/client";
import { usePostMessage } from "@/hooks/ChatHooks";
import { useSetTicketPriority, useUpdateTicketStatus } from "@/hooks/TicketChangeHooks";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn() } }));

notifyManager.setScheduler((callback) => callback());

const client = new QueryClient();
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;

let answers: ((answer: unknown) => void)[];
const hold = () => new Promise<never>((resolve) => answers.push(resolve as (answer: unknown) => void));

beforeEach(() => {
  answers = [];
  jest.mocked(api.post).mockReset().mockImplementation(hold);
  jest.mocked(api.patch).mockReset().mockImplementation(hold);
});
afterEach(() => {
  onlineManager.setOnline(true);
  client.clear();
});

test("messages written offline are sent one after the other, and another thread's doesn't wait for them", async () => {
  const { result } = await renderHook(() => ({ here: usePostMessage("c1"), there: usePostMessage("c2") }), { wrapper });
  await act(async () => onlineManager.setOnline(false));
  await act(async () => result.current.here.mutate({ body: "first" }));
  await act(async () => result.current.here.mutate({ body: "second" }));
  await act(async () => result.current.there.mutate({ body: "elsewhere" }));
  const sent = () => jest.mocked(api.post).mock.calls.map(([, body]) => (body as { body: string }).body);
  expect(sent()).toEqual([]);

  await act(async () => onlineManager.setOnline(true));
  expect(sent()).toEqual(["first", "elsewhere"]);

  await act(async () => answers[0]?.({ id: "m1", conversation_id: "c1", body: "first" }));
  expect(sent()).toEqual(["first", "elsewhere", "second"]);
});

test("changes to a ticket are sent in the order they were made, the next one also after a refusal", async () => {
  jest.mocked(api.patch).mockRejectedValueOnce(new Error("refused"));
  const { result } = await renderHook(() => ({ move: useUpdateTicketStatus(), again: useUpdateTicketStatus(), rank: useSetTicketPriority() }), { wrapper });
  await act(async () => onlineManager.setOnline(false));
  await act(async () => result.current.move.mutate({ id: "t-1", status: "review" }));
  await act(async () => result.current.again.mutate({ id: "t-1", status: "done" }));
  await act(async () => result.current.rank.mutate({ id: "t-1", priority: "high" }));
  const sent = () => jest.mocked(api.patch).mock.calls.map(([, body]) => body);

  await act(async () => onlineManager.setOnline(true));
  expect(sent()).toEqual([{ status: "review" }, { status: "done" }]);

  await act(async () => answers[0]?.({ id: "t-1", project_id: "p-1", status: "done", updated_at: "2026-12-30T10:00:00Z" }));
  expect(sent()).toEqual([{ status: "review" }, { status: "done" }, { priority: "high" }]);
});
