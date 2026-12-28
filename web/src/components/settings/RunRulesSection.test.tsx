import { fireEvent, screen, waitFor } from "@testing-library/react";
import { toast } from "sonner";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { RunRulesSection } from "@/components/settings/RunRulesSection";
import { RunRuleTryLine } from "@/components/settings/RunRuleTryLine";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: (e: Error) => e.message }));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const rule = { id: "r-1", kind: "command", pattern: "git push * master", workspace_id: "ws-1", project_id: "p-1", created_by: "u-1", created_at: "2026-12-01T10:00:00Z" };
let rules: (typeof rule)[] = [];

beforeEach(() => {
  vi.clearAllMocks();
  rules = [];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockImplementation(async (url) => ({ data: url === "/api/plays/rules" ? rules : [{ id: "p-1", name: "Shop" }] }));
  vi.mocked(api.delete).mockResolvedValue({ data: undefined });
});

it("says what a first rule takes on before there is one", async () => {
  renderWithClient(<RunRulesSection />);
  expect(await screen.findByText("No rules, so nothing is checked.")).toBeInTheDocument();
  expect(screen.getByText("Not a sandbox")).toBeInTheDocument();
  expect(screen.getByText(/runs on Codex and other agents don't start/)).toBeInTheDocument();
});

it("removes a rule only after a second press", async () => {
  rules = [rule];
  renderWithClient(<RunRulesSection />);
  expect(await screen.findByText("Command · Shop")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Remove git push * master" }));
  expect(api.delete).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/plays/rules/r-1"));
});

it("says why a rule could not be removed, and keeps it", async () => {
  rules = [rule];
  vi.mocked(api.delete).mockRejectedValue(new Error("plays:rules required"));
  renderWithClient(<RunRulesSection />);
  fireEvent.click(await screen.findByRole("button", { name: "Remove git push * master" }));
  fireEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(toast.error).toHaveBeenCalledWith("plays:rules required"));
  expect(screen.getByText("Command · Shop")).toBeInTheDocument();
});

it("tries a command against the saved rules and the one being written", async () => {
  vi.mocked(api.post).mockResolvedValue({ data: { refused_by: rule } });
  renderWithClient(<RunRuleTryLine input={{ project_id: "", command: "git push origin master", rule: { kind: "command", pattern: "git push * master" } }} />);
  expect(await screen.findByText("Refused")).toBeInTheDocument();
  expect(api.post).toHaveBeenCalledWith("/api/plays/rules/try", {
    workspace_id: "ws-1",
    project_id: "",
    command: "git push origin master",
    rule: { kind: "command", pattern: "git push * master" },
  });
});

it("says when a refusal takes the file being there", async () => {
  vi.mocked(api.post).mockResolvedValue({ data: { refused_by: { id: "", kind: "path", pattern: "build" }, only_if_there: true } });
  renderWithClient(<RunRuleTryLine input={{ project_id: "", command: "npm run build" }} />);
  expect(await screen.findByText("Refused where that file exists")).toBeInTheDocument();
});

it("shows why a rule being written can't be tried", async () => {
  vi.mocked(api.post).mockRejectedValue(new Error("a command rule starts with the command's name"));
  renderWithClient(<RunRuleTryLine input={{ project_id: "", command: "ls", rule: { kind: "command", pattern: "*" } }} />);
  expect(await screen.findByText(/starts with the command's name/)).toBeInTheDocument();
});
