import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ReviewPanel } from "@/components/codereview/ReviewPanel";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), patch: vi.fn() },
  errorMessage: vi.fn(),
}));

const review = {
  id: "r-1",
  pr_number: 42,
  repo: "acme/app",
  ticket_id: "t-1",
  doc_id: "",
  status: "approved",
  reviewer: "alice",
  created_at: "2026-08-02T12:00:00Z",
  checks: "none",
  check_runs: [],
};

const renderPanel = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ReviewPanel ticketId="t-1" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
});

describe("ReviewPanel", () => {
  it("renders nothing with zero reviews — the rail's Development empty line covers it", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    const { container } = renderPanel();
    await vi.waitFor(() => expect(api.get).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("lists linked pull requests with status and reviewer", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [review] });
    renderPanel();
    expect(await screen.findByText("acme/app#42")).toBeInTheDocument();
    expect(screen.getByText("approved")).toBeInTheDocument();
    expect(screen.getByText("by alice")).toBeInTheDocument();
  });

  it("shows no checks line for a pull request without runs", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [review] });
    renderPanel();
    await screen.findByText("acme/app#42");
    expect(screen.queryByText(/^checks/)).not.toBeInTheDocument();
  });

  it("links failing checks to the first failed run", async () => {
    const runs = [
      { id: 1, name: "build", head_sha: "a", status: "completed", conclusion: "success", html_url: "https://github.com/acme/app/runs/1" },
      { id: 2, name: "lint", head_sha: "a", status: "completed", conclusion: "failure", html_url: "https://github.com/acme/app/runs/2" },
    ];
    vi.mocked(api.get).mockResolvedValue({ data: [{ ...review, checks: "failing", check_runs: runs }] });
    renderPanel();
    const link = await screen.findByRole("link", { name: /checks failing/ });
    expect(link).toHaveAttribute("href", "https://github.com/acme/app/runs/2");
    expect(link).toHaveAttribute("title", "lint failed");
  });

  it("shows pending checks without a link", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [{ ...review, checks: "pending", check_runs: [] }] });
    renderPanel();
    expect(await screen.findByText("checks pending")).toBeInTheDocument();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("shows the shared error display on failure", async () => {
    vi.mocked(api.get).mockRejectedValue(new Error("boom"));
    renderPanel();
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByText("Couldn't load reviews.")).toBeInTheDocument();
  });
});
