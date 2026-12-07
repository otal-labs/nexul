import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BookingPageSection } from "@/components/you/BookingPageSection";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock("@/api/client", () => ({
  api: { get: mocks.get, patch: mocks.patch, post: vi.fn(), delete: vi.fn() },
  errorMessage: (e: { response?: { data?: { message?: string } } }) => e.response?.data?.message ?? "Something went wrong",
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const page = {
  user_id: "u-1", workspace_id: "", slug: "alice", enabled: false, timezone: "Europe/London",
  hours: [{ day: 1, start: "09:00", end: "17:00" }], duration_minutes: 30, buffer_minutes: 0, notice_minutes: 240,
  link: "", email: "", url: "https://nexul.example.com/book/alice", email_ready: false,
};

const renderSection = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <BookingPageSection />
      </MemoryRouter>
    </QueryClientProvider>,
  );

describe("BookingPageSection", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    mocks.patch.mockReset();
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/booking-page") return { data: page };
      if (url === "/api/workspaces") return { data: [{ id: "ws-1", name: "Acme", slug: "acme" }] };
      return { data: {} };
    });
  });

  it("warns that nobody gets an invite while the instance has no email", async () => {
    renderSection();
    expect(await screen.findByText("Email isn't set up")).toBeInTheDocument();
    expect(screen.getByText("nexul.example.com/book/")).toBeInTheDocument();
  });

  it("shows the server's refusal, such as a taken address", async () => {
    mocks.patch.mockRejectedValue(Object.assign(new Error("conflict"), { response: { status: 409, data: { message: "the address alice is taken; pick another slug" } } }));
    renderSection();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("switch", { name: "Online" }));
    await user.click(screen.getAllByRole("button", { name: "Save" })[0]!);
    expect(await screen.findByText("the address alice is taken; pick another slug")).toBeInTheDocument();
  });

  it("saves a day switched on as a stretch of hours", async () => {
    mocks.patch.mockImplementation(async (_url: string, patch: object) => ({ data: { ...page, ...patch } }));
    renderSection();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("switch", { name: "Take calls on Tuesday" }));
    await user.click(screen.getAllByRole("button", { name: "Save" })[1]!);
    expect(mocks.patch).toHaveBeenCalledWith("/api/booking-page", {
      timezone: "Europe/London", duration_minutes: 30, buffer_minutes: 0, notice_minutes: 240,
      hours: [{ day: 1, start: "09:00", end: "17:00" }, { day: 2, start: "09:00", end: "17:00" }],
    });
  });
});
