import { QueryClient } from "@tanstack/react-query";
import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { TicketCreatedLine } from "@/components/ticket/TicketCreatedLine";
import { TicketStatus, type Ticket, type TicketReporter } from "@/models/Ticket";
import { renderWithClient } from "@/test/renderWithClient";
import { makeTicket } from "@/test/makeTicket";

vi.mock("@/api/client", () => ({ api: { get: vi.fn().mockResolvedValue({ data: [] }) } }));

const ticket: Ticket = makeTicket({
  title: "Write migrations",
  status: TicketStatus.InProgress,
  reporter: { kind: "user", login: "onik97" },
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
});

describe("TicketCreatedLine", () => {
  it.each<[string, TicketReporter, RegExp]>([
    ["a person by login", { kind: "user", login: "onik97" }, / by onik97$/],
    ["Nexul with the person it filed from", { kind: "user:mcp", login: "lena" }, / by Nexul · from lena$/],
    ["Nexul with the automation's name", { kind: "automation", automation_id: "a-1", automation_name: "Triage" }, / by Nexul · Triage$/],
  ])("names %s as the reporter", (_, reporter, line) => {
    renderWithClient(<TicketCreatedLine ticket={{ ...ticket, reporter }} />, new QueryClient());
    expect(screen.getByText(line)).toBeInTheDocument();
  });
});
