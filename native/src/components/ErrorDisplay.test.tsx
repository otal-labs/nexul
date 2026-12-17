import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { REQUEST_TIMEOUT_MS } from "@nexul/client-core/requestTimeout";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { queryClient } from "@/lib/queryClient";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/lib/onlineStatus", () => ({ networkOnlineListener: jest.fn() }));

const notFoundError = new ApiError(404, { message: "get doc x: not found", code: "not_found" }, "GET failed: 404");

describe("ErrorDisplay", () => {
  test("shows the not-found message instead of the raw one on a 404", async () => {
    await render(<ErrorDisplay error={notFoundError} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText("This doc doesn't exist or was deleted.")).toBeTruthy();
    expect(screen.queryByText(/not found/)).toBeNull();
  });

  test("treats a 403 as not found, so a refused deep link reads like a missing one", async () => {
    const forbidden = new ApiError(403, { message: "tickets:read permission required", code: "forbidden" }, "GET failed: 403");
    await render(<ErrorDisplay error={forbidden} notFound="This ticket doesn't exist or was deleted." />);
    expect(screen.getByText("This ticket doesn't exist or was deleted.")).toBeTruthy();
    expect(screen.queryByText(/permission required/)).toBeNull();
  });

  test("keeps the server message for a 404 when the screen gave no not-found text", async () => {
    await render(<ErrorDisplay error={notFoundError} />);
    expect(screen.getByText("get doc x: not found")).toBeTruthy();
  });

  test("keeps the server message for any other refusal", async () => {
    const error = new ApiError(409, { message: "the doc changed since you opened it", code: "CONFLICT" }, "GET failed: 409");
    await render(<ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText("the doc changed since you opened it")).toBeTruthy();
  });

  test("a 500 says nothing happened and gives its reference, never the server's own words", async () => {
    const error = new ApiError(500, { message: "internal error", code: "INTERNAL", request_id: "r-1" }, "GET failed: 500");
    await render(<ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText(/didn't happen.*reference: r-1/)).toBeTruthy();
  });
});

describe("a request the server never answers", () => {
  const mockFetch = jest.fn(() => new Promise<Response>(() => {}));
  beforeEach(() => {
    globalThis.fetch = mockFetch;
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    jest.useFakeTimers();
  });
  afterEach(() => jest.useRealTimers());

  const MeScreen = () => {
    const me = useQuery({ queryKey: ["me"], queryFn: () => api.get("/api/auth/me") });
    return me.error ? <ErrorDisplay error={me.error} /> : null;
  };

  test("ends in the error panel once the deadline passes, after one attempt", async () => {
    await render(
      // No garbage collection, so the unmount after the test leaves no five-minute timer running.
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { ...queryClient.getDefaultOptions().queries, gcTime: Infinity } } })}>
        <MeScreen />
      </QueryClientProvider>,
    );

    await act(() => jest.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS - 1));
    expect(screen.queryByRole("alert")).toBeNull();
    await act(() => jest.advanceTimersByTimeAsync(101));

    expect(screen.getByText("The server didn't answer in time. Try again.")).toBeTruthy();
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });
});
