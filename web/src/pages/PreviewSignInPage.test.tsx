import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { PreviewSignInPage } from "@/pages/PreviewSignInPage";
import { useSessionStore } from "@/stores/sessionStore";
import { useSignInReturnStore } from "@/stores/signInReturnStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), replace: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: (e: Error) => e.message }));

const address = "/login/preview/c-1?host=x.example.com&asked=9f&to=%2Fcart%3Fstep%3D2";

const open = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[address]}>
        <Routes>
          <Route path="/login/preview/:containerId" element={<PreviewSignInPage />} />
          <Route path="/login" element={<p>sign-in page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  mocks.get.mockResolvedValue({ data: {} });
  vi.stubGlobal("location", { ...window.location, host: "nexul.example.com", replace: mocks.replace });
  useSignInReturnStore.setState({ path: null });
  useSessionStore.setState({ isLoggedIn: true, token: "ses_1" });
});

it("sends someone who is signed in to the preview, with the pass the server gave", async () => {
  mocks.post.mockResolvedValue({ data: { url: "https://x.example.com/.nexul/enter?pass=p&to=%2Fcart" } });
  open();
  await waitFor(() => expect(mocks.replace).toHaveBeenCalledExactlyOnceWith("https://x.example.com/.nexul/enter?pass=p&to=%2Fcart"));
  expect(mocks.post).toHaveBeenCalledExactlyOnceWith("/api/previews/c-1/pass", { host: "x.example.com", to: "/cart?step=2", asked: "9f" });
  expect(useSignInReturnStore.getState().path).toBeNull();
});

it("signs someone in first, and keeps the preview to come back to", async () => {
  useSessionStore.setState({ isLoggedIn: false, token: null });
  open();
  expect(await screen.findByText("sign-in page")).toBeInTheDocument();
  expect(useSignInReturnStore.getState().path).toBe(address);
  expect(mocks.post).not.toHaveBeenCalled();
});

it("says so to someone who may not read the stack", async () => {
  mocks.post.mockRejectedValue(new Error("not found"));
  open();
  expect(await screen.findByRole("heading", { name: "You can't open this preview" })).toBeInTheDocument();
  expect(mocks.replace).not.toHaveBeenCalled();
});
