import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { SimilarTickets } from "@/components/ticket/SimilarTickets";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn() },
  errorMessage: vi.fn(),
}));

const TitleHarness = () => {
  const [title, setTitle] = useState("");
  return (
    <>
      <input aria-label="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
      <SimilarTickets projectId="p-web" title={title} />
    </>
  );
};

const similarRequests = () => vi.mocked(api.get).mock.calls.filter(([, config]) => (config as { params?: { similar_to?: string } })?.params?.similar_to);

describe("SimilarTickets", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.startsWith("/api/projects")) return { data: [{ id: "p-web", name: "Web", prefix: "WEB", position: 0 }] };
      return { data: { items: [{ id: "t-7", project_id: "p-web", number: 7, title: "Login times out on 3G", status: "done" }], total: 1 } };
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.mocked(api.get).mockReset();
  });

  it("sends one request for a typed title, not one per key, and links each match in a new tab", async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TitleHarness />
      </QueryClientProvider>,
    );
    const input = screen.getByLabelText("Title");
    for (const typed of ["L", "Lo", "Log", "Logi", "Login", "Login t", "Login ti", "Login times"]) fireEvent.change(input, { target: { value: typed } });
    await act(() => vi.advanceTimersByTimeAsync(300));

    const link = await screen.findByRole("link", { name: /WEB-7/ });
    expect(similarRequests()).toHaveLength(1);
    expect(similarRequests()[0]?.[1]).toEqual({ params: { project_id: "p-web", similar_to: "Login times", limit: 5 } });
    expect(link.getAttribute("target")).toBe("_blank");
  });
});
