import type { QueryClient } from "@tanstack/react-query";
import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BookingManagePage } from "@/pages/BookingManagePage";
import { BookingPage } from "@/pages/BookingPage";
import { renderWithClient, testClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("@/api/client", () => ({
  api: { get: mocks.get, post: mocks.post, patch: vi.fn(), delete: vi.fn() },
  errorMessage: (e: { response?: { data?: { message?: string } } }) => e.response?.data?.message ?? "Something went wrong",
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const page = {
  slug: "alice",
  name: "Alice Smith",
  timezone: "Europe/London",
  duration_minutes: 30,
  slots: ["2026-11-02T09:00:00Z", "2026-11-02T09:30:00Z", "2026-11-03T10:00:00Z"],
  challenge: { token: "salt.1999999999.sig", bits: 1 },
  email_invites: true,
};

const notFound = Object.assign(new Error("not found"), { response: { status: 404, data: { message: "not found" } } });

const renderAt = (path: string, client?: QueryClient) =>
  renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/book/:slug" element={<BookingPage />} />
        <Route path="/book/:slug/manage/:id" element={<BookingManagePage />} />
      </Routes>
    </MemoryRouter>,
    client,
  );

describe("BookingPage", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    mocks.post.mockReset();
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/booking-pages/alice") return { data: page };
      if (url === "/api/booking-pages/gone") throw notFound;
      return { data: {} };
    });
  });

  it("says the page isn't open when the server finds none, and offers nothing to book", async () => {
    renderAt("/book/gone");
    expect(await screen.findByRole("heading", { name: "This booking page isn't open" })).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Times" })).not.toBeInTheDocument();
  });

  it("leaves only the word that it's closed when the owner switches it off under a visitor", async () => {
    const client = testClient();
    renderAt("/book/alice", client);
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    expect(await screen.findByRole("button", { name: "Book call" })).toBeInTheDocument();
    mocks.get.mockRejectedValue(notFound);
    await act(() => client.invalidateQueries());
    expect(await screen.findByRole("heading", { name: "This booking page isn't open" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Book call" })).not.toBeInTheDocument();
  });

  it("shows a refusal from the server under the form and keeps what was typed", async () => {
    mocks.post.mockRejectedValue(Object.assign(new Error("conflict"), { response: { status: 409, data: { message: "that time is no longer free; pick another" } } }));
    renderAt("/book/alice");
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.type(screen.getByLabelText("Name"), "Bob Jones");
    await user.type(screen.getByLabelText("Email"), "bob@example.com");
    await user.click(await screen.findByRole("button", { name: "Book call" }));
    expect(await screen.findByText("that time is no longer free; pick another")).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveValue("Bob Jones");
  });

  it("refuses an email that isn't one before sending", async () => {
    renderAt("/book/alice");
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.type(screen.getByLabelText("Name"), "Bob Jones");
    await user.type(screen.getByLabelText("Email"), "bob");
    await user.click(await screen.findByRole("button", { name: "Book call" }));
    expect(await screen.findByText("An email address such as alice@example.com")).toBeInTheDocument();
    expect(mocks.post).not.toHaveBeenCalled();
  });

  it("books the picked time with the solved challenge and links the call's own page", async () => {
    mocks.post.mockResolvedValue({ data: { id: "b-1", token: "tok", starts_at: page.slots[1], ends_at: "2026-11-02T10:00:00Z", link: "https://meet.example.com/alice" } });
    renderAt("/book/alice");
    const user = userEvent.setup();
    expect(await screen.findByRole("heading", { name: "Book a call with Alice Smith" })).toBeInTheDocument();
    expect(within(screen.getByRole("group", { name: "Days" })).getAllByRole("button")).toHaveLength(2);
    await user.click(within(screen.getByRole("group", { name: "Times" })).getAllByRole("button")[1]!);
    await user.type(screen.getByLabelText("Name"), "Bob Jones");
    await user.type(screen.getByLabelText("Company"), "Acme");
    await user.type(screen.getByLabelText("Email"), "bob@example.com");
    await user.click(await screen.findByRole("button", { name: "Book call" }));

    expect(await screen.findByRole("heading", { name: "You're booked" })).toBeInTheDocument();
    const [url, body] = mocks.post.mock.calls[0]!;
    expect(url).toBe("/api/booking-pages/alice/bookings");
    expect(body).toMatchObject({ starts_at: page.slots[1], name: "Bob Jones", company: "Acme", email: "bob@example.com", website: "", challenge: page.challenge.token });
    expect(body.nonce).toMatch(/^\d+$/);
    expect(screen.getByText(/on its way to bob@example.com/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Change or cancel" })).toHaveAttribute("href", "/book/alice/manage/b-1#tok");
    expect(screen.getByRole("link", { name: "Join link" })).toHaveAttribute("href", "https://meet.example.com/alice");
  });

  it("gives a visitor no mail goes to the link to copy, which a reload loses", async () => {
    mocks.get.mockResolvedValue({ data: { ...page, email_invites: false } });
    mocks.post.mockResolvedValue({ data: { id: "b-1", token: "tok", starts_at: page.slots[0], ends_at: "2026-11-02T09:30:00Z" } });
    renderAt("/book/alice");
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.type(screen.getByLabelText("Name"), "Bob Jones");
    await user.type(screen.getByLabelText("Email"), "bob@example.com");
    await user.click(await screen.findByRole("button", { name: "Book call" }));

    await user.click(await screen.findByRole("button", { name: "Copy link" }));
    expect(await navigator.clipboard.readText()).toBe(`${window.location.origin}/book/alice/manage/b-1#tok`);
  });

  it("waits for the bot check when the page has one and sends its token", async () => {
    let pass: (token: string) => void = () => undefined;
    const turnstile = {
      render: vi.fn((_box: HTMLElement, options: { callback: (token: string) => void }) => {
        pass = options.callback;
        return "w-1";
      }),
      remove: vi.fn(),
    };
    Object.assign(window, { turnstile });
    mocks.get.mockResolvedValue({ data: { ...page, turnstile_site_key: "site-key" } });
    mocks.post.mockResolvedValue({ data: { id: "b-1", token: "tok", starts_at: page.slots[0], ends_at: "2026-11-02T09:30:00Z" } });
    renderAt("/book/alice");
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.type(screen.getByLabelText("Name"), "Bob Jones");
    await user.type(screen.getByLabelText("Email"), "bob@example.com");
    expect(turnstile.render).toHaveBeenCalledWith(expect.any(HTMLElement), expect.objectContaining({ sitekey: "site-key" }));
    expect(screen.getByRole("button", { name: "Book call" })).toBeDisabled();

    act(() => pass("cf-token"));
    await user.click(screen.getByRole("button", { name: "Book call" }));
    expect(await screen.findByRole("heading", { name: "You're booked" })).toBeInTheDocument();
    expect(mocks.post.mock.calls[0]![1]).toMatchObject({ turnstile: "cf-token" });
    Reflect.deleteProperty(window, "turnstile");
  });
});

describe("BookingManagePage", () => {
  const view = {
    id: "b-1", slug: "alice", name: "Alice Smith", visitor_name: "Bob Jones", starts_at: "2099-11-02T09:00:00Z",
    ends_at: "2099-11-02T09:30:00Z", timezone: "Europe/London", duration_minutes: 30, link: "", cancelled: false,
    slots: ["2099-11-02T10:00:00Z"],
  };

  beforeEach(() => {
    mocks.get.mockReset();
    mocks.post.mockReset();
    mocks.get.mockResolvedValue({ data: {} });
  });

  it("says the link opens nothing without its token, and asks the server nothing", async () => {
    renderAt("/book/alice/manage/b-1");
    expect(await screen.findByRole("heading", { name: "This link doesn't open a booking" })).toBeInTheDocument();
    expect(mocks.post).not.toHaveBeenCalled();
  });

  it("says the same for a token the server refuses", async () => {
    mocks.post.mockRejectedValue(notFound);
    renderAt("/book/alice/manage/b-1#wrong");
    expect(await screen.findByRole("heading", { name: "This link doesn't open a booking" })).toBeInTheDocument();
  });

  it("offers no change to a call that is over, only a new one", async () => {
    mocks.post.mockResolvedValue({ data: { ...view, starts_at: "2026-11-02T09:00:00Z", ends_at: "2026-11-02T09:30:00Z", link: "https://meet.example.com/alice" } });
    renderAt("/book/alice/manage/b-1#tok");
    expect(await screen.findByRole("heading", { name: "Your call with Alice Smith is over" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Book another time" })).toHaveAttribute("href", "/book/alice");
    for (const name of ["Cancel call", "Pick another time"]) expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Join link" })).not.toBeInTheDocument();
  });

  it("drops a failed cancel's error once the call is moved", async () => {
    mocks.post.mockImplementation(async (url: string, body: { starts_at?: string }) => {
      if (url.endsWith("/cancel")) throw Object.assign(new Error("conflict"), { response: { status: 409, data: { message: "try again" } } });
      return { data: url.endsWith("/reschedule") ? { ...view, starts_at: body.starts_at, ends_at: "2099-11-02T10:30:00Z" } : view };
    });
    renderAt("/book/alice/manage/b-1#tok");
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Cancel call" }));
    await user.click(screen.getByRole("button", { name: "Yes, cancel it" }));
    expect(await screen.findByText("Couldn't change the call")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Pick another time" }));
    await user.click(within(screen.getByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.click(screen.getByRole("button", { name: "Move call" }));
    expect(await screen.findByRole("button", { name: "Pick another time" })).toBeInTheDocument();
    expect(screen.queryByText("Couldn't change the call")).not.toBeInTheDocument();
  });

  it("moves the call to a picked time, and cancels it only once confirmed", async () => {
    mocks.post.mockImplementation(async (url: string, body: { starts_at?: string }) => {
      if (url.endsWith("/reschedule")) return { data: { ...view, starts_at: body.starts_at, ends_at: "2099-11-02T10:30:00Z" } };
      if (url.endsWith("/cancel")) return { data: { ...view, cancelled: true, slots: [] } };
      return { data: view };
    });
    renderAt("/book/alice/manage/b-1#tok");
    const user = userEvent.setup();
    expect(await screen.findByRole("heading", { name: "Your call with Alice Smith" })).toBeInTheDocument();
    expect(mocks.post).toHaveBeenCalledWith("/api/bookings/b-1/view", { token: "tok" });

    await user.click(screen.getByRole("button", { name: "Pick another time" }));
    expect(screen.getByRole("button", { name: "Move call" })).toBeDisabled();
    await user.click(within(screen.getByRole("group", { name: "Times" })).getAllByRole("button")[0]!);
    await user.click(screen.getByRole("button", { name: "Move call" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/bookings/b-1/reschedule", { token: "tok", starts_at: "2099-11-02T10:00:00Z" });

    await user.click(await screen.findByRole("button", { name: "Cancel call" }));
    expect(mocks.post).not.toHaveBeenCalledWith("/api/bookings/b-1/cancel", expect.anything());
    await user.click(screen.getByRole("button", { name: "Yes, cancel it" }));
    expect(await screen.findByRole("heading", { name: "This call is cancelled" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Book another time" })).toHaveAttribute("href", "/book/alice");
  });
});
