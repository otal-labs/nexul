import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import { NotificationDetailPanel } from "@/components/notifications/NotificationDetailPanel";
import type { Notification } from "@/models/Notification";
import { TicketPage } from "@/pageChunks";

vi.mock("@/pages/TicketPage", () => ({
  TicketPage: ({ ticketId }: { ticketId?: string }) => (
    <h1>Ticket {ticketId}</h1>
  ),
}));

const ticketNotice: Notification = {
  id: "n1",
  user_id: "u-alice",
  workspace_id: "ws-1",
  kind: NotificationKind.TicketAssigned,
  subject_type: SubjectType.Ticket,
  subject_id: "t-1",
  subject_title: "Fix the login redirect",
  read: false,
  created_at: "",
};

describe("NotificationDetailPanel", () => {
  it("renders a ticket from the warm page chunk in the first pass, with no loading fallback", async () => {
    await TicketPage.preload();
    render(<NotificationDetailPanel selected={ticketNotice} />);

    expect(screen.getByRole("heading", { name: "Ticket t-1" })).toBeTruthy();
  });
});
