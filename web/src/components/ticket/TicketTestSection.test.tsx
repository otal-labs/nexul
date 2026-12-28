import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketTestSection } from "@/components/ticket/TicketTestSection";
import type { Ticket } from "@/models/Ticket";
import { renderWithClient } from "@/test/renderWithClient";
import { makeTicket } from "@/test/makeTicket";
import type { TestTarget } from "@nexul/client-core/ticketEvidence";

const access = vi.hoisted(() => ({ areas: ["stacks"] as string[] }));
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => (area: string) => access.areas.includes(area) }));

beforeEach(() => {
  access.areas = ["stacks"];
  held.permissions = ["tickets:write"];
});

const held = vi.hoisted(() => ({ permissions: [] as string[] }));
vi.mock("@/hooks/useActionState", () => ({
  useActionState: ({ permission }: { permission: string }) => (held.permissions.includes(permission) ? { state: "live" } : { state: "hidden" }),
}));

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn(() => "failed"),
}));

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("sonner", () => ({ toast }));

const ticket: Ticket = makeTicket({
  id: "t-1",
  body: "## Why\n\nNo login.\n\n## Acceptance criteria\n\nThe form signs you in\n\n## Out of scope\n\nSSO",
  status: "st-qa" as Ticket["status"],
  labels: null,
});

const statuses = [
  { id: "st-build", name: "Build", kind: "progress" },
  { id: "st-qa", name: "QA", kind: "testing" },
  { id: "st-shipped", name: "Shipped", kind: "done" },
];

const mockApi = (target: TestTarget) => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/statuses") return { data: statuses };
    if (url === "/api/tickets/t-1/test-target") return { data: target };
    if (url === "/api/stacks") return { data: [{ id: "s-1", name: "web" }] };
    return { data: [] };
  });
  vi.mocked(api.post).mockResolvedValue({ data: ticket });
};

const renderSection = (overrides: Partial<Ticket> = {}) =>
  renderWithClient(
    <MemoryRouter>
      <TicketTestSection ticket={{ ...ticket, ...overrides }} />
      <ContextAwareConfirmation.ConfirmationRoot />
    </MemoryRouter>,
  );

beforeEach(() => {
  vi.resetAllMocks();
});

describe("TicketTestSection", () => {
  it("explains when pass and fail open, without offering them, outside a testing-stage column", async () => {
    mockApi({ url: "" });
    renderSection({ status: "st-build" as Ticket["status"] });
    expect(await screen.findByText("Pass and Fail show in a testing column.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pass" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Fail" })).not.toBeInTheDocument();
  });

  it("offers a shared environment with its label and the acceptance criteria", async () => {
    mockApi({ url: "https://qa.example.com", kind: "shared", branch: "dev" });
    renderSection();
    expect(await screen.findByRole("link", { name: "https://qa.example.com" })).toHaveAttribute("href", "https://qa.example.com");
    expect(screen.getByText("Shared, may include other changes.")).toBeInTheDocument();
    expect(await screen.findByText("The form signs you in")).toBeInTheDocument();
    expect(screen.queryByText("SSO")).not.toBeInTheDocument();
  });

  it("names the branch of a preview and the commit its deploy runs", async () => {
    mockApi({ url: "https://login.example.com", kind: "preview", branch: "feature/login", deploy_id: "d-2", commit: "ccc3333cccc" });
    renderSection();
    expect(await screen.findByText("feature/login")).toBeInTheDocument();
    expect(screen.getByText("runs ccc3333")).toBeInTheDocument();
    expect(screen.queryByText("Shared, may include other changes.")).not.toBeInTheDocument();
  });

  it("says there is no test environment and points at the stack's deploy branches", async () => {
    mockApi({ url: "" });
    renderSection({ body: "" });
    expect(await screen.findByText(/No test environment yet/)).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "web" })).toHaveAttribute("href", "/acme/stacks/s-1/settings/branches");
    expect(screen.getByText(/No Acceptance criteria section/)).toBeInTheDocument();
  });

  it("offers Pass and Fail only to someone who can write tickets, which the server needs for both", async () => {
    mockApi({ url: "" });
    held.permissions = ["tickets:read"];
    renderSection();
    expect(await screen.findByText("The form signs you in")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pass" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Fail" })).not.toBeInTheDocument();
  });

  it("passes the ticket", async () => {
    mockApi({ url: "" });
    renderSection();
    await userEvent.click(await screen.findByRole("button", { name: "Pass" }));
    expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/test/pass");
    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith("Passed and moved to done"));
  });

  it("fails the ticket with the bug template's sections", async () => {
    mockApi({ url: "" });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Fail" }));
    await user.click(await screen.findByRole("button", { name: "Send back" }));
    expect(await screen.findByText("Say what went wrong")).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();

    await user.type(screen.getByLabelText("Steps to reproduce"), "Open /login");
    await user.type(screen.getByLabelText("Expected result"), "A form");
    await user.type(screen.getByLabelText("Actual result"), "Blank page");
    await user.click(screen.getByRole("button", { name: "Send back" }));

    await vi.waitFor(() =>
      expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/test/fail", {
        steps: "Open /login",
        expected: "A form",
        actual: "Blank page",
        screenshots: [],
        traces: [],
      }),
    );
  });

  it("attaches a screenshot and a trace to the ticket and sends each id in its own list", async () => {
    mockApi({ url: "" });
    vi.mocked(api.post).mockImplementation(async (url: string, body?: unknown) => {
      const name = body instanceof FormData ? (body.get("file") as File).name : "";
      if (url === "/api/attachments") return { data: { id: name === "trace.zip" ? "att-2" : "att-1", name } };
      return { data: ticket };
    });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Fail" }));
    await user.upload(await screen.findByLabelText("Add screenshot"), new File(["x"], "shot.png", { type: "image/png" }));
    expect(await screen.findByText("shot.png")).toBeInTheDocument();
    const form = vi.mocked(api.post).mock.calls[0]?.[1] as FormData;
    expect(form.get("ticket_id")).toBe("t-1");
    await user.upload(screen.getByLabelText("Add trace.zip"), new File(["PK"], "trace.zip", { type: "application/zip" }));
    expect(await screen.findByText("trace.zip")).toBeInTheDocument();

    await user.type(screen.getByLabelText("Actual result"), "Blank page");
    await user.click(screen.getByRole("button", { name: "Send back" }));
    await vi.waitFor(() =>
      expect(api.post).toHaveBeenCalledWith(
        "/api/tickets/t-1/test/fail",
        expect.objectContaining({ screenshots: ["att-1"], traces: ["att-2"] }),
      ),
    );
  });

  it("holds the report back while a file uploads, so it never goes out without it", async () => {
    mockApi({ url: "" });
    let uploaded = () => {};
    vi.mocked(api.post).mockImplementation(async (url: string) => {
      if (url !== "/api/attachments") return { data: ticket };
      return new Promise((resolve) => (uploaded = () => resolve({ data: { id: "att-2", name: "trace.zip" } })));
    });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Fail" }));
    await user.type(await screen.findByLabelText("Actual result"), "Blank page");
    await user.upload(screen.getByLabelText("Add trace.zip"), new File(["PK"], "trace.zip", { type: "application/zip" }));

    expect(screen.getByRole("button", { name: "Send back" })).toBeDisabled();
    uploaded();
    expect(await screen.findByText("trace.zip")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Send back" }));

    await vi.waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/test/fail", expect.objectContaining({ traces: ["att-2"] })));
  });

  it("uploads the files after one that is refused, and sends the report with them", async () => {
    mockApi({ url: "" });
    vi.mocked(api.post).mockImplementation(async (url: string, body?: unknown) => {
      if (url !== "/api/attachments") return { data: ticket };
      const { name } = (body as FormData).get("file") as File;
      if (name === "big.png") throw new Error("file is too large");
      return { data: { id: name, name } };
    });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Fail" }));
    await user.type(await screen.findByLabelText("Actual result"), "Blank page");
    await user.upload(screen.getByLabelText("Add screenshot"), ["one.png", "big.png", "three.png"].map((name) => new File(["x"], name, { type: "image/png" })));
    expect(await screen.findByText("three.png")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Send back" }));

    await vi.waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/test/fail", expect.objectContaining({ screenshots: ["one.png", "three.png"] })));
  });

  it("names the stack without linking to it when the viewer can't read stacks", async () => {
    access.areas = [];
    mockApi({ url: "" });
    renderSection({ body: "" });
    expect(await screen.findByText(/No test environment yet/)).toBeInTheDocument();
    expect(await screen.findByText(/No Acceptance criteria section/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "web" })).not.toBeInTheDocument();
  });
});
