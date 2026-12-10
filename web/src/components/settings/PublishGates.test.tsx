import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { FeedbackBoardSection } from "@/components/feedback/FeedbackBoardSection";
import { MemoryReviewBar } from "@/components/memory/MemoryReviewBar";
import { PlayTracesSection } from "@/components/settings/PlayTracesSection";
import { ProjectIntakeFormCard } from "@/components/settings/ProjectIntakeFormCard";
import { StatusPageSection } from "@/components/status/StatusPageSection";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { asReader, asViewer, settle } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "error" }));

const rest = (url: string) => {
  if (url === "/api/projects/p-1/feedback-board") return { board: null, requests: [] };
  if (url === "/api/docs/publishing") return { proxy_untrusted: false };
  if (url === "/api/projects/p-1/intake-form") return { public: false, title: "", url: "" };
  if (url === "/api/projects/p-1/status-page") return { page: null, incidents: [] };
  if (url === "/api/instance/play-traces") return { enabled: false, available: true, sent: 0, dropped: { queue_full: 0, unreachable: 0, switched_off: 0 } };
  if (url === "/api/memories/review") return { review_required: false };
  return [];
};

// Every read and write a project and the instance have, and none of the acts that open something to strangers or send
// data out: publishing a board, a form, a status page or a memory, and the instance's own settings.
const everyWrite = ["tickets:read", "tickets:write", "stacks:read", "stacks:write", "memories:read", "memories:write", "docs:read", "docs:write", "projects:read", "projects:write"];

const owner = asViewer(
  { role_name: "Owner", roles: [{ id: "role-owner", name: "Owner", is_owner: true }], permissions: [] },
  rest,
  { instance_permissions: ["instance:write"], instance_owner: true },
);

// hidden: the whole row is left out for someone who may not turn it, not only its switch.
const surfaces: { name: string; ui: React.ReactElement; control: string; hidden?: boolean }[] = [
  { name: "a public feedback board", ui: <FeedbackBoardSection projectId="p-1" />, control: "Public" },
  { name: "the intake form", ui: <ProjectIntakeFormCard projectId="p-1" />, control: "Take reports" },
  { name: "a status page", ui: <StatusPageSection projectId="p-1" />, control: "Public" },
  { name: "play traces", ui: <PlayTracesSection />, control: "Send play runs as traces" },
  { name: "memory review", ui: <MemoryReviewBar projectId="p-1" memories={[]} />, control: "Review memory changes", hidden: true },
];

const renderSurface = (ui: React.ReactElement) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  mocks.get.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedProjectId: "p-1" });
});

describe("a switch that opens something to strangers or sends data out", () => {
  it.each(surfaces)("on $name is the Owner's to turn", async ({ ui, control }) => {
    mocks.get.mockImplementation(owner);
    renderSurface(ui);
    await waitFor(() => expect(screen.getByRole("switch", { name: control })).toBeEnabled());
  });

  it.each(surfaces)("on $name stays off limits to a member holding every write", async ({ ui, control, hidden }) => {
    mocks.get.mockImplementation(asReader({ permissions: everyWrite }, rest));
    renderSurface(ui);
    await settle();
    await settle();
    if (hidden) expect(screen.queryByText(control)).toBeNull();
    const found = screen.queryByRole("switch", { name: control });
    if (found) expect(found).toBeDisabled();
  });
});
