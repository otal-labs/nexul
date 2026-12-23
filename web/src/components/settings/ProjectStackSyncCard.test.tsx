import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ProjectStackSyncCard } from "@/components/settings/ProjectStackSyncCard";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const base = "/api/projects/p-1/stack-sync";
const sync = { project_id: "p-1", owner: "acme", repo: "app", path: "nexul.yml", enabled: true, commit: "", compared_at: "2026-12-01T10:00:00Z", differences: 1, error: "" };
const change = { kind: "change_stack", stack: "web", machine: "m1", fields: [{ name: "compose_path", now: "hand.yml", file: "compose.yml" }] };
const firstPlan = { digest: "d-1", repository: "acme/app", path: "nexul.yml", changes: [change], not_in_file: [{ stack: "worker", machine: "m1" }], notes: [], blocked: false };
let plan = firstPlan;

beforeEach(() => {
  plan = firstPlan;
  vi.clearAllMocks();
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === base) return { data: { sync } };
    if (url === `${base}/plan`) return { data: plan };
    return { data: [{ owner: "acme", name: "app" }] };
  });
  vi.mocked(api.post).mockResolvedValue({ data: { done: [change] } });
});

const open = async () => {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ProjectStackSyncCard projectId="p-1" />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Show differences" }));
};

it("applies exactly the plan on screen, after showing the value it replaces and what stays", async () => {
  await open();
  expect(await screen.findByText("hand.yml")).toBeInTheDocument();
  expect(screen.getByText("worker on m1")).toBeInTheDocument();
  plan = { ...plan, digest: "d-2", changes: [] };
  fireEvent.click(screen.getByRole("button", { name: "Apply 1 change" }));
  await waitFor(() => expect(api.post).toHaveBeenCalledWith(`${base}/apply`, { digest: "d-1" }));
  expect(await screen.findByText("Nothing to apply.")).toBeInTheDocument();
});

it("says what an apply deploys before a hostname works", async () => {
  plan = { ...plan, changes: [{ ...change, kind: "add_hostname", hostname: "a.example.com", starts: "Traefik is deployed on m1 first" } as typeof change] };
  await open();
  expect(await screen.findByText("Traefik is deployed on m1 first.")).toBeInTheDocument();
});

it("holds the whole plan back while one change can't be made, and says why", async () => {
  plan = { ...plan, changes: [{ ...change, blocked: "stack name already exists" } as typeof change], blocked: true };
  await open();
  expect(await screen.findByText(/stack name already exists/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Apply 1 change" })).toBeDisabled();
});
