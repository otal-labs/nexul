import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { api } from "@/api/client";
import { getAutoPlaysKey, getWorkspacePlaysKey, useSetAutoPlayEnabled, useSetPlayEnabled } from "@/hooks/PlayHooks";

jest.mock("@/api/client", () => ({ api: { patch: jest.fn() } }));

type Row = { id: string; workspace_id: string; play_id: string; enabled: boolean };
type Switch = () => { mutate: (change: { row: Row; enabled: boolean }) => void };

const row = (id: string, enabled: boolean): Row => ({ id, workspace_id: "w1", play_id: "p1", enabled });

// A promise the test answers when it chooses.
const later = <T,>() => {
  let resolve: (value: T) => void = () => undefined;
  let reject: (error: Error) => void = () => undefined;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
};

describe.each<[string, Switch, string[]]>([
  ["a play", useSetPlayEnabled as unknown as Switch, [getWorkspacePlaysKey, "w1"]],
  ["an auto play", useSetAutoPlayEnabled as unknown as Switch, [getAutoPlaysKey, "w1", "p1"]],
])("switching %s", (_, useSwitch, queryKey) => {
  const start = async () => {
    const reads: ReturnType<typeof later<Row[]>>[] = [];
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(queryKey, [row("a", false), row("b", false)]);
    const read = () => {
      const next = later<Row[]>();
      reads.push(next);
      return next.promise;
    };
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = await renderHook(() => ({ list: useQuery({ queryKey, queryFn: read }), set: useSwitch() }), { wrapper });
    return { reads, result, shown: () => client.getQueryData<Row[]>(queryKey)?.map((r) => r.enabled) };
  };

  test("while its list is being read keeps what the server saved", async () => {
    jest.mocked(api.patch).mockResolvedValue({});
    const { reads, result, shown } = await start();
    expect(reads).toHaveLength(1);

    await act(async () => result.current.set.mutate({ row: row("a", false), enabled: true }));
    await act(async () => reads[0]?.resolve([row("a", false), row("b", false)]));
    expect(shown()).toEqual([true, false]);

    // The dropped read may have carried someone else's change, so the list is read again.
    await waitFor(() => expect(reads).toHaveLength(2));
    await act(async () => reads[1]?.resolve([row("a", true), row("b", true)]));
    await waitFor(() => expect(shown()).toEqual([true, true]));
  });

  // A read sent when the first save settles is answered before the second one is saved, and would show it switched back.
  test.each([
    ["the same switch flipped back", row("a", true), false, [false, false]],
    ["another switch", row("b", false), true, [true, true]],
  ])("reads the list again only once %s is saved too", async (_case, next, enabled, ends) => {
    const [first, second] = [later<unknown>(), later<unknown>()];
    jest.mocked(api.patch).mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const { reads, result, shown } = await start();
    await act(async () => result.current.set.mutate({ row: row("a", false), enabled: true }));
    await act(async () => result.current.set.mutate({ row: next, enabled }));

    await act(async () => first.resolve({}));
    expect(reads).toHaveLength(1);
    expect(shown()).toEqual(ends);

    await act(async () => second.resolve({}));
    await waitFor(() => expect(reads).toHaveLength(2));
    expect(shown()).toEqual(ends);
  });

  test("puts back only its own row when the server refuses", async () => {
    const [first, second] = [later<unknown>(), later<unknown>()];
    jest.mocked(api.patch).mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const { result, shown } = await start();

    await act(async () => result.current.set.mutate({ row: row("a", false), enabled: true }));
    await act(async () => result.current.set.mutate({ row: row("b", false), enabled: true }));
    await act(async () => first.reject(new Error("refused")));

    await waitFor(() => expect(shown()).toEqual([false, true]));
  });
});
