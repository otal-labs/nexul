import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { OwnerLinkPage } from "@/pages/OwnerLinkPage";
import { useSessionStore } from "@/stores/sessionStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: (e: Error) => e.message }));

const open = (address: string) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[address]}>
        <Routes>
          <Route path="/login/owner" element={<OwnerLinkPage />} />
          <Route path="/" element={<p>the app</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  mocks.get.mockResolvedValue({ data: {} });
  useSessionStore.setState({ isLoggedIn: false, token: null });
});

it("uses the link up only when the button is pressed, then opens the app signed in", async () => {
  mocks.post.mockResolvedValue({ data: { token: "ses_new" } });
  open("/login/owner#nxo_made-up");
  const button = await screen.findByRole("button", { name: "Sign in" });
  expect(mocks.post).not.toHaveBeenCalled();
  await userEvent.click(button);
  expect(await screen.findByText("the app")).toBeInTheDocument();
  expect(mocks.post).toHaveBeenCalledExactlyOnceWith("/api/auth/owner-links/redeem", { token: "nxo_made-up" });
  expect(useSessionStore.getState().token).toBe("ses_new");
});

it("says why a link that was used is refused, and signs nobody in", async () => {
  mocks.post.mockRejectedValue(new Error("this sign-in link was used"));
  open("/login/owner#nxo_made-up");
  await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("this sign-in link was used");
  expect(useSessionStore.getState().isLoggedIn).toBe(false);
});

it("offers nothing to press for a link cut short", async () => {
  open("/login/owner");
  expect(await screen.findByRole("alert")).toHaveTextContent("This link isn't complete");
  expect(screen.queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
});
