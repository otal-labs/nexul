import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";
import { Linking } from "react-native";

import type { Export } from "@nexul/client-core/exports";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ExportsScreen } from "@/components/exports/ExportsScreen";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));

const counts = { tickets: 3, comments: 1, docs: 0, files: 2 };
const base = { workspace_id: "ws-1", project_id: "p-1", created_by: "u-1", counts, size: 2048, created_at: "2026-12-20T10:00:00Z", updated_at: "2026-12-20T10:01:00Z" };
const mine: Export = { ...base, id: "ex-1", state: "completed", expires_at: "2026-12-21T10:01:00Z", download_url: "/api/exports/ex-1/download" };
const theirs: Export = { ...base, id: "ex-2", project_id: "p-2", created_by: "u-2", state: "completed" };
const failed: Export = { ...base, id: "ex-3", state: "failed", error: "the project was deleted" };

let exports: () => Promise<Export[]>;

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ExportsScreen />
    </QueryClientProvider>,
  );

beforeEach(() => {
  useSessionStore.setState({ host: "https://nexul.example.com" });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.spyOn(Linking, "openURL").mockResolvedValue(true);
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/exports?workspace_id=ws-1") return exports();
    if (url === "/api/workspaces") return [{ id: "ws-1", slug: "acme", name: "Acme" }];
    if (url === "/api/projects?workspace_id=ws-1") return [{ id: "p-1", name: "Website" }, { id: "p-2", name: "Billing" }];
    throw new Error(`unexpected GET ${url}`);
  });
});

it("says so when the server refuses the list", async () => {
  exports = () => Promise.reject(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
  await renderScreen();
  expect(await screen.findByText("You can't export this workspace's projects.")).toBeOnTheScreen();
});

it("shows a failed export's reason and offers the download to its creator alone", async () => {
  exports = async () => [mine, theirs, failed];
  await renderScreen();
  expect(await screen.findByText("Failed · the project was deleted")).toBeOnTheScreen();
  expect(screen.getByText("Billing")).toBeOnTheScreen();
  const downloads = screen.getAllByRole("button", { name: "Download on the web" });
  expect(downloads).toHaveLength(1);
  await userEvent.setup().press(downloads[0]!);
  expect(Linking.openURL).toHaveBeenCalledWith("https://nexul.example.com/acme/configuration/export");
});
