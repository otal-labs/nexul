import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { CalendarFeedSheet } from "@/components/calendar/CalendarFeedSheet";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn(), delete: jest.fn() } }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(() => Promise.resolve(true)) }));

let on: boolean;

const renderSheet = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <CalendarFeedSheet />
    </QueryClientProvider>,
  );

beforeEach(() => {
  on = false;
  useSessionStore.setState({ host: "https://nexul.example.com" });
  jest.mocked(api.put).mockReset();
  jest.mocked(api.delete).mockReset().mockResolvedValue(undefined);
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/calendar-feed") return on ? { on, created_at: "2026-12-01T10:00:00Z" } : { on };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("CalendarFeedSheet", () => {
  test("a refused link shows the server's reason and no address", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(403, { message: "a calendar feed address is handed only to a person signed in to Nexul" }, "PUT failed: 403"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Make a link" }));

    expect(await screen.findByText(/handed only to a person signed in/)).toBeTruthy();
    expect(screen.queryByText(/Copy this link now/)).toBeNull();
  });

  test("reset asks first and shows the new address once; turning off hides it and offers a new link", async () => {
    on = true;
    jest.mocked(api.put).mockResolvedValue({ on: true, created_at: "2026-12-21T10:00:00Z", url: "/api/calendar-feeds/s3cret.ics" });
    await renderSheet();
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Reset link" }));
    expect(api.put).not.toHaveBeenCalled();
    await user.press(screen.getByRole("button", { name: "Reset link" }));

    expect(await screen.findByText("https://nexul.example.com/api/calendar-feeds/s3cret.ics")).toBeTruthy();
    expect(api.put).toHaveBeenCalledWith("/api/calendar-feed");

    await user.press(screen.getByRole("button", { name: "Turn off" }));
    await user.press(screen.getByRole("button", { name: "Turn off" }));

    expect(await screen.findByRole("button", { name: "Make a link" })).toBeTruthy();
    expect(api.delete).toHaveBeenCalledWith("/api/calendar-feed");
    expect(screen.queryByText(/s3cret/)).toBeNull();
  });
});
