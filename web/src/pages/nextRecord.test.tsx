import { screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocPage } from "@/pages/DocPage";
import { MemoryPage } from "@/pages/MemoryPage";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: (error: Error) => error.message }));
// Each detail holds what is being edited, as the real ones hold a title.
const Held = ({ title }: { title: string }) => {
  const [held] = useState(title);
  return <h1>{held}</h1>;
};
vi.mock("@/components/doc/DocDetail", () => ({ DocDetail: ({ doc }: { doc: { title: string } }) => <Held title={doc.title} /> }));
vi.mock("@/components/memory/MemoryDetail", () => ({ MemoryDetail: ({ memory }: { memory: { title: string } }) => <Held title={memory.title} /> }));

const titles: Record<string, string> = { "r-1": "Handbook", "r-2": "Release list" };

beforeEach(() => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    const id = url.split("/").pop() ?? "";
    return { data: id in titles ? { id, title: titles[id], project_id: "p-1" } : [] };
  });
});

describe("the next record opened in the same place, as the inbox does", () => {
  it.each([
    ["doc", (id: string) => <DocPage docId={id} />],
    ["memory", (id: string) => <MemoryPage memoryId={id} />],
  ])("a %s shows its own title, not the one opened before it", async (_, page) => {
    const at = (id: string) => <MemoryRouter>{page(id)}</MemoryRouter>;
    const { rerender } = renderWithClient(at("r-1"));
    expect(await screen.findByRole("heading", { name: "Handbook" })).toBeInTheDocument();
    rerender(at("r-2"));
    expect(await screen.findByRole("heading", { name: "Release list" })).toBeInTheDocument();
    // Read before, so the next one is there at once and nothing unmounts the detail between them.
    rerender(at("r-1"));
    await waitFor(() => expect(screen.getByRole("heading")).toHaveTextContent("Handbook"));
  });
});
