import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { CIReport } from "@nexul/client-core/ticketEvidence";

import { TicketCIReportRow } from "@/components/ticket/TicketCIReportRow";

const report: CIReport = {
  id: "r-1",
  repository: "acme/app",
  commit: "a".repeat(40),
  suite: "unit",
  tests: 9,
  passed: 2,
  failed: 7,
  skipped: 0,
  pending: 0,
  other: 0,
  duration_ms: 0,
  failed_tests: [{ name: "logs in", message: "**owned** [click](https://example.com) <img src=x onerror=alert(1)>" }],
  created_at: "2026-12-10T10:00:00Z",
  stale: false,
};

describe("TicketCIReportRow", () => {
  // A failure message is any contributor's text: rendered as markdown it could pass a link or markup off as the ticket's own.
  it("shows a failed test's message as the literal text CI sent", () => {
    const { container } = render(<ul><TicketCIReportRow report={report} /></ul>);

    expect(screen.getByText("**owned** [click](https://example.com) <img src=x onerror=alert(1)>")).toBeInTheDocument();
    expect(container.querySelector("img, strong")).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.getByText("6 more failed")).toBeInTheDocument();
  });

  // A flaky mark tells a reader the red may not be the change's; one run says nothing yet.
  it("marks a flaky failed test with its rate and leaves a first failure unmarked", () => {
    const flaky = { name: "pays by card", flakiness: { runs: 4, flips: 3, flake_rate: 100, flaky: true } };
    const first = { name: "refunds", flakiness: { runs: 1, flips: 0, flake_rate: 0, flaky: false } };
    render(<ul><TicketCIReportRow report={{ ...report, failed: 2, failed_tests: [flaky, first] }} /></ul>);

    expect(screen.getByText("Flaky · 100% flips over 4 runs")).toBeInTheDocument();
    expect(screen.queryByText(/over 1 runs/)).toBeNull();
  });

  // The link's text is fixed, so its host is what tells a reader where it goes.
  it("names the run link's host beside it", () => {
    render(<ul><TicketCIReportRow report={{ ...report, failed_tests: [], run_url: "https://github.com.evil.example/acme/app/actions/runs/1" }} /></ul>);

    expect(screen.getByRole("link", { name: "Open the run" })).toHaveAttribute("href", "https://github.com.evil.example/acme/app/actions/runs/1");
    expect(screen.getByText("github.com.evil.example")).toBeInTheDocument();
  });
});
