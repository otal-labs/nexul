import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { SearchIndexSection } from "@/components/settings/SearchIndexSection";
import type { SearchIndex } from "@/models/SearchIndex";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (err: unknown) => (err as Error).message }));

const off: SearchIndex = { on: false, url: "", model: "", key_set: false, state: "off", indexed: 0, waiting: 0, refused: 0 };
const on: SearchIndex = { ...off, on: true, url: "http://localhost:11434/v1", model: "small", key_set: true, state: "filling", indexed: 412, waiting: 1088 };

const show = (index: SearchIndex) => {
  mocks.get.mockResolvedValue({ data: index });
  return renderWithClient(<SearchIndexSection />);
};

beforeEach(() => vi.clearAllMocks());

describe("SearchIndexSection", () => {
  it("says what is sent before an address is set, and saves one only after its test passes", async () => {
    const user = userEvent.setup();
    show(off);
    expect(await screen.findByText(/title and text of every ticket and doc, and what people and their agents search for, are sent to this address/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Set an address" }));
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Address"), "http://localhost:11434/v1");
    await user.type(within(dialog).getByLabelText("Model"), "small");
    mocks.post.mockRejectedValueOnce(new Error("the address could not be reached"));
    await user.click(within(dialog).getByRole("button", { name: "Test" }));
    expect(await within(dialog).findByText("the address could not be reached")).toBeVisible();
    expect(within(dialog).queryByRole("button", { name: "Save" })).toBeNull();

    mocks.post.mockResolvedValueOnce({ data: { dims: 768, took_ms: 21 } });
    await user.click(within(dialog).getByRole("button", { name: /^Test/ }));
    mocks.put.mockResolvedValue({ data: on });
    await user.click(await within(dialog).findByRole("button", { name: "Save" }));
    await waitFor(() => expect(mocks.put).toHaveBeenCalledWith("/api/instance/search-index", { url: "http://localhost:11434/v1", model: "small" }));
    expect(await screen.findByText("412 of 1,500")).toBeVisible();
  });

  it("says why the address fails and that word search goes on", async () => {
    show({ ...on, state: "failing", problem: "the address did not answer in time" });
    expect(await screen.findByText("Not answering")).toBeVisible();
    expect(screen.getByText(/The address did not answer in time\. Search finds words as before/)).toBeVisible();
  });
});
