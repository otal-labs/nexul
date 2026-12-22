import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { OfflineBanner } from "@/components/OfflineBanner";

const client = new QueryClient();
const renderBanner = () =>
  render(
    <QueryClientProvider client={client}>
      <OfflineBanner />
    </QueryClientProvider>,
  );

describe("OfflineBanner", () => {
  afterEach(() => onlineManager.setOnline(true));

  test("renders nothing while online", async () => {
    onlineManager.setOnline(true);
    await renderBanner();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("shows the banner when the connection drops and hides it when it returns", async () => {
    await renderBanner();

    await act(async () => onlineManager.setOnline(false));
    expect(screen.getByRole("alert")).toBeTruthy();
    expect(screen.getByText(/Offline/)).toBeTruthy();

    await act(async () => onlineManager.setOnline(true));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("says a change made offline is unsent and lost if the app closes, then sends it when the connection returns", async () => {
    const send = jest.fn(async () => undefined);
    const change = () => client.getMutationCache().build(client, { mutationFn: send }).execute(undefined);
    await renderBanner();
    await act(async () => onlineManager.setOnline(false));

    await act(async () => void change());
    expect(await screen.findByText("Offline. 1 unsent change, lost if app closes.")).toBeTruthy();
    await act(async () => void change());
    expect(await screen.findByText("Offline. 2 unsent changes, lost if app closes.")).toBeTruthy();
    expect(send).not.toHaveBeenCalled();

    await act(async () => onlineManager.setOnline(true));
    expect(send).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
