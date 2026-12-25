import { screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { SidebarChatRailLink } from "@/components/sidebar/SidebarChatRailLink";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient, testClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: String }));

it.each([
  ["a channel it leads to", { "c-1": 2 }, "Chat, unread messages"],
  ["a ticket's thread, which the chat never lists", { "c-1": 0, "c-9": 2 }, "Chat"],
])("marks chat for unread messages in %s: %j", async (_where, unread, name) => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  const conversations = [{ id: "c-1", workspace_id: "ws-1", kind: "channel", name: "general", created_by: "u-1", created_at: "", updated_at: "" }];
  vi.mocked(api.get).mockImplementation(async (url: string) => ({ data: url === "/api/chat/unread" ? unread : conversations }));
  const client = testClient();
  renderWithClient(<MemoryRouter><SidebarChatRailLink /></MemoryRouter>, client);
  await waitFor(() => expect(client.getQueryData(["getChatUnread", "ws-1"])).toEqual(unread));
  await waitFor(() => expect(client.isFetching()).toBe(0));
  expect(screen.getByRole("link")).toHaveAccessibleName(name);
});
