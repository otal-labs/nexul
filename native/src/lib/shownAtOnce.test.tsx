import { QueryClient, QueryClientProvider, notifyManager, useMutation, useQuery } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { shownAtOnce } from "@/lib/shownAtOnce";

notifyManager.setScheduler((callback) => callback());

const client = new QueryClient();
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;

test("a refused change leaves another one the server took standing", async () => {
  const server = { a: false, b: false };
  const settle: Record<string, { accept: () => void; refuse: () => void }> = {};
  const save = (id: "a" | "b") =>
    new Promise<void>((resolve, reject) => {
      settle[id] = { accept: () => { server[id] = true; resolve(); }, refuse: () => reject(new Error("refused")) };
    });
  const useMark = () => useMutation({ ...shownAtOnce<typeof server, "a" | "b">(client, ["marks"], (now, id) => ({ ...now, [id]: true })), mutationFn: save });
  const { result } = await renderHook(() => ({ marks: useQuery({ queryKey: ["marks"], queryFn: async () => ({ ...server }) }).data, first: useMark(), second: useMark() }), { wrapper });
  await act(async () => undefined);

  await act(async () => result.current.first.mutate("a"));
  await act(async () => result.current.second.mutate("b"));
  expect(result.current.marks).toEqual({ a: true, b: true });
  await act(async () => settle["b"]?.accept());
  await act(async () => settle["a"]?.refuse());

  expect(result.current.marks).toEqual({ a: false, b: true });
});
