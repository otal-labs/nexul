import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ShippedDigestCard } from "@/components/settings/ShippedDigestCard";
import { getShippedDigestKey } from "@/hooks/ShippedHooks";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));
notifyManager.setScheduler((callback) => callback());

test("a switch the server refuses goes back off and says why", async () => {
  const replies: Record<string, unknown> = { "/api/notifications/shipped-digest": { on: false }, "/api/workspaces": [] };
  jest.mocked(api.get).mockImplementation((url: string) => Promise.resolve(replies[url] ?? { roles: [] }));
  jest.mocked(api.put).mockRejectedValue(new Error("The server is restarting"));
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ShippedDigestCard />
    </QueryClientProvider>,
  );

  fireEvent(await screen.findByLabelText("Weekly digest"), "valueChange", true);

  expect(await screen.findByText("The server is restarting")).toBeTruthy();
  expect(api.put).toHaveBeenCalledWith("/api/notifications/shipped-digest", { on: true });
  expect(screen.getByLabelText("Weekly digest").props.value).toBe(false);
});

test("a flip made while the card refetches is not undone by the older read", async () => {
  let read!: (value: unknown) => void;
  jest.mocked(api.get).mockImplementation((url: string) =>
    url === "/api/notifications/shipped-digest" ? new Promise((resolve) => (read = resolve)) : Promise.resolve(url === "/api/workspaces" ? [] : { roles: [] }),
  );
  jest.mocked(api.put).mockImplementation(() => new Promise(() => {}));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([getShippedDigestKey], { on: false });
  await render(
    <QueryClientProvider client={client}>
      <ShippedDigestCard />
    </QueryClientProvider>,
  );

  await act(async () => fireEvent(screen.getByLabelText("Weekly digest"), "valueChange", true));
  await act(async () => read({ on: false }));

  expect(screen.getByLabelText("Weekly digest").props.value).toBe(true);
});
