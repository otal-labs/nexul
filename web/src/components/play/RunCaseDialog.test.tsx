import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { RunCaseDialog } from "@/components/play/RunCaseDialog";
import type { PlayCase } from "@/models/PlayCase";
import { renderWithClient, testClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn() }, errorMessage: vi.fn() }));

const playCase: PlayCase = {
  id: "case-1", play_id: "play-1", project_id: "p-1", ticket_id: "t-1", ticket_key: "ACME-7", title: "Fix the login", check: "npm test",
  base_commit: "", created_at: "2026-12-01T10:00:00Z", archived_at: null, runs: [],
};

const handed = { body: "Keep the email.", stranger: false, custom_instructions: "Use the staging key.", told_by: "bob", inputs: { area: "login" }, memories: ["House rules"] };

const versions = (...numbers: number[]) =>
  vi.mocked(api.get).mockImplementation(async (url: string) =>
    url === "/api/plays/cases/case-1" ? { data: { ...playCase, handed, shown: "hash-1" } } : { data: { versions: numbers.map((version) => ({ version })), changes: [] } },
  );

beforeEach(() => {
  vi.mocked(api.post).mockReset().mockResolvedValue({ data: [] });
});

it("starts exactly the runs it says, the version before the current one against it", async () => {
  versions(5, 4, 3);
  renderWithClient(<RunCaseDialog playCase={playCase} onClose={vi.fn()} />, testClient());

  expect(await screen.findByText("npm test")).toBeInTheDocument();
  for (const text of ["Use the staging key.", /Instructions bob gave/, "area: login", /Keep the email\./, "House rules"]) expect(screen.getByText(text)).toBeInTheDocument();
  expect(api.post).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Start 2 agent runs" }));

  expect(api.post).toHaveBeenCalledExactlyOnceWith("/api/plays/cases/case-1/runs", { versions: [4, 5], shown: "hash-1" });
});

it("starts one run of a play whose text never changed", async () => {
  versions(1);
  renderWithClient(<RunCaseDialog playCase={playCase} onClose={vi.fn()} />, testClient());

  await userEvent.click(await screen.findByRole("button", { name: "Start 1 agent run" }));

  expect(api.post).toHaveBeenCalledExactlyOnceWith("/api/plays/cases/case-1/runs", { versions: [1], shown: "hash-1" });
});
