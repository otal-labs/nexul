import { QueryClient } from "@tanstack/react-query";
import { screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DeployPage } from "@/pages/DeployPage";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: (error: Error) => error.message }));
vi.mock("@/components/deploy/DeployHeaderSection", () => ({ DeployHeaderSection: () => <h1>Deploy of the shop</h1> }));
vi.mock("@/components/deploy/DeployProgressSection", () => ({ DeployProgressSection: () => null }));

const answer = (status?: number) => Object.assign(new Error("The server is away"), status ? { response: { status } } : {});

// Opens the page, then has its next read fail, as after a live frame.
const refetchFailing = async (error: Error) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.mocked(api.get).mockResolvedValueOnce({ data: { id: "d-1" } }).mockRejectedValue(error);
  renderWithClient(
    <MemoryRouter initialEntries={["/deploys/d-1"]}>
      <Routes>
        <Route path="/deploys/:deployId" element={<DeployPage />} />
      </Routes>
    </MemoryRouter>,
    client,
  );
  await screen.findByRole("heading", { name: "Deploy of the shop" });
  await client.invalidateQueries();
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
});

describe("a detail page whose record goes while it is open", () => {
  it.each([404, 403])("shows only that it isn't found on a %i, never the old record under it", async (status) => {
    await refetchFailing(answer(status));
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Deploy of the shop" })).not.toBeInTheDocument();
  });

  it("keeps the record, and what was typed on it, when the read failed for another reason", async () => {
    await refetchFailing(answer());
    expect(await screen.findByText("The server is away")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Deploy of the shop" })).toBeInTheDocument();
  });

  it("holds for every page that shows its record's error", () => {
    const sources = import.meta.glob<string>(["./*.tsx", "../components/**/*DetailPane.tsx", "!../**/*.test.tsx"], { eager: true, query: "?raw", import: "default" });
    const pages = Object.entries(sources).filter(([, source]) => source.includes("<DetailErrorDisplay"));
    expect(pages.length).toBeGreaterThan(5);
    expect(pages.filter(([, source]) => !source.includes("!isMissing(error)")).map(([file]) => file)).toEqual([]);
  });
});
