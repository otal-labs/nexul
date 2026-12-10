import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useEffect } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

// Counts loads of the whiteboard library across this file (modules cache): the guard that keeps it off pages that don't draw.
const board = vi.hoisted(() => ({ loads: 0 }));

vi.mock("@excalidraw/excalidraw", () => {
  board.loads += 1;
  const sceneApi = { getSceneElements: () => [{ isDeleted: false }], getAppState: () => ({}), getFiles: () => ({}) };
  return {
    Excalidraw: ({ excalidrawAPI }: { excalidrawAPI: (api: unknown) => void }) => {
      useEffect(() => excalidrawAPI(sceneApi), [excalidrawAPI]);
      return <div>whiteboard</div>;
    },
    exportToBlob: async () => new Blob(["png"], { type: "image/png" }),
    serializeAsJSON: () => '{"type":"excalidraw","elements":[]}',
  };
});

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: (error: unknown) => String(error),
}));

const drawingBody = JSON.stringify({
  type: "doc",
  content: [{ type: "image", attrs: { src: "/api/attachments/p-1", alt: "Drawing", title: "drawing:/api/attachments/s-1" } }],
});

const wrap = (ui: React.ReactNode) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => "blob:drawing");
  vi.mocked(api.post).mockReset();
  vi.mocked(api.get).mockReset();
  vi.mocked(api.get).mockImplementation(async (url: string) =>
    url === "/api/attachments/s-1" ? { data: '{"type":"excalidraw","elements":[]}' } : { data: new Blob(["png"]) },
  );
});

describe("drawings in a doc body", () => {
  it("shows a reader the PNG alone and never loads the whiteboard", async () => {
    wrap(<DocBodyView body={drawingBody} />);

    expect(await screen.findByRole("img", { name: "Drawing" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /edit drawing/i })).not.toBeInTheDocument();
    expect(board.loads).toBe(0);
  });

  it("loads the whiteboard only when an editor asks, and Save swaps in the new PNG and scene", async () => {
    const onChange = vi.fn();
    vi.mocked(api.post)
      .mockResolvedValueOnce({ data: { id: "s-2", name: "drawing.excalidraw.json", content_type: "text/plain", size: 2 } })
      .mockResolvedValueOnce({ data: { id: "p-2", name: "drawing.png", content_type: "image/png", size: 3 } });
    wrap(<RichTextEditor value={drawingBody} onChange={onChange} attachTo={{ doc_id: "d-1" }} />);

    const edit = await screen.findByRole("button", { name: /edit drawing/i });
    expect(board.loads).toBe(0);
    await userEvent.click(edit);
    expect(await screen.findByText("whiteboard")).toBeInTheDocument();
    expect(board.loads).toBe(1);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(onChange.mock.calls.at(-1)?.[0]).toContain('"src":"/api/attachments/p-2"'));
    expect(onChange.mock.calls.at(-1)?.[0]).toContain('"title":"drawing:/api/attachments/s-2"');
    expect(api.get).toHaveBeenCalledWith("/api/attachments/s-1", { responseType: "text" });
  });
  it("keeps the body and the open board when saving fails", async () => {
    const onChange = vi.fn();
    vi.mocked(api.post).mockRejectedValue(new Error("file exceeds 10485760 bytes"));
    wrap(<RichTextEditor value={drawingBody} onChange={onChange} attachTo={{ doc_id: "d-1" }} />);

    await userEvent.click(await screen.findByRole("button", { name: /edit drawing/i }));
    await userEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1));
    expect(screen.getByText("whiteboard")).toBeInTheDocument();
    expect(onChange.mock.calls.flat().join()).not.toContain("drawing:/api/attachments/s-2");
  });
});
