import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ShippedDigestCard } from "@/components/settings/ShippedDigestCard";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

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
