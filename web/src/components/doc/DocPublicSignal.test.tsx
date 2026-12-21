import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocPublicSignal } from "@/components/doc/DocPublicSignal";
import type { Doc } from "@/models/Doc";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() } }));

const doc = { id: "doc-1", project_id: "p-1", folder_id: "f-1", title: "Runbook", archived: false } as Doc;
const published = { id: "f-1", project_id: "p-1", name: "Help", public: { site: "acme-help", url: "", indexable: false, published_by: "u-1", published_at: "2026-12-01T00:00:00Z" } };

const renderSignal = (d: Doc) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DocPublicSignal doc={d} />
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.mocked(api.get).mockReset().mockResolvedValue({ data: [published] });
});

describe("DocPublicSignal", () => {
  it("leaves an archived doc in a published folder unmarked, since its public page answers as missing", async () => {
    renderSignal({ ...doc, archived: true });

    await waitFor(() => expect(api.get).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(screen.queryByText("Public")).toBeNull();
  });

  it("links a live doc in a published folder to its page", async () => {
    renderSignal(doc);

    expect((await screen.findByText("Public")).closest("a")).toHaveAttribute("href", "/pub/acme-help/doc-1");
  });
});
