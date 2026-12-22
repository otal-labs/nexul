import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ProjectDocsMirrorCard } from "@/components/settings/ProjectDocsMirrorCard";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const mirror = { repository: "acme/app", path: "docs/nexul", enabled: true, branch: "nexul-docs", pushed_docs: 0 };
let stored = mirror;

beforeEach(() => {
  vi.clearAllMocks();
  stored = mirror;
  vi.mocked(api.get).mockImplementation(async (url) => (url === "/api/docs/mirror" ? { data: { mirror: stored } } : { data: [{ owner: "acme", name: "app" }, { owner: "acme", name: "handbook" }] }));
  vi.mocked(api.put).mockImplementation(async (_url, body) => ({ data: { mirror: { ...stored, ...(body as object) } } }));
});

it("keeps a typed folder when someone else picks another repository, and saves both", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ProjectDocsMirrorCard projectId="p-1" />
    </QueryClientProvider>,
  );
  await waitFor(() => expect(screen.getByRole("combobox", { name: "Repository" })).toHaveTextContent("acme/app"));
  fireEvent.change(screen.getByLabelText("Folder"), { target: { value: "handbook/docs" } });
  stored = { ...mirror, repository: "acme/handbook" };
  await act(() => client.invalidateQueries());
  await waitFor(() => expect(screen.getByRole("combobox", { name: "Repository" })).toHaveTextContent("acme/handbook"));

  expect(screen.getByLabelText("Folder")).toHaveValue("handbook/docs");
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(api.put).toHaveBeenCalledWith("/api/docs/mirror", { project_id: "p-1", repository: "acme/handbook", path: "handbook/docs", enabled: true }));
});
