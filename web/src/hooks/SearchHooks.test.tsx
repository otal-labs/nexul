import { screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useSearchWorkspace } from "@/hooks/SearchHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks }));

const answer = (ids: string[], meaning_later = false) => ({ data: { hits: ids.map((id) => ({ type: "ticket", id, title: id, in_body: false, updated_at: "" })), more: [], meaning_later } });

const Found = () => <p>{useSearchWorkspace("login").data?.hits.map((h) => h.id).join(" ")}</p>;

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("useSearchWorkspace", () => {
  it("shows the words' answer while the one by meaning is still on its way", async () => {
    let arrive: (value: unknown) => void = () => undefined;
    mocks.get.mockImplementation((_url: string, { params }: { params: { meaning: string } }) =>
      params.meaning === "later" ? Promise.resolve(answer(["word"], true)) : new Promise((resolve) => (arrive = resolve)),
    );
    renderWithClient(<Found />);
    expect(await screen.findByText("word")).toBeVisible();
    await waitFor(() => expect(mocks.get).toHaveBeenCalledTimes(2));
    arrive(answer(["word", "near"]));
    expect(await screen.findByText("word near")).toBeVisible();
  });

  it("asks once when nothing more can come by meaning", async () => {
    mocks.get.mockResolvedValue(answer(["word"]));
    renderWithClient(<Found />);
    expect(await screen.findByText("word")).toBeVisible();
    expect(mocks.get).toHaveBeenCalledTimes(1);
  });
});
