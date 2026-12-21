import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import type { SecretFinding } from "@nexul/client-core/secretFindings";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DismissFindingSheet } from "@/components/secrets/DismissFindingSheet";
import { SecretFindingsScreen } from "@/components/secrets/SecretFindingsScreen";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), delete: jest.fn() } }));
jest.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));
jest.mock("@/components/project/ProjectRevokedGate", () => ({ ProjectRevokedGate: ({ children }: { children: unknown }) => children }));

const mockPush = jest.fn();
const mockBack = jest.fn();
let mockParams: Record<string, string>;
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: mockPush, back: mockBack }),
  useLocalSearchParams: () => mockParams,
}));

const finding: SecretFinding = {
  id: "f-1",
  project_id: "p-1",
  owner: "acme",
  repo: "api",
  commit: "c0ffee1234567",
  path: "config/dev.env",
  line: 3,
  kind: "github_token",
  held: false,
  excerpt: "GITHUB_TOKEN=ghp_****",
  advice: "Revoke it in GitHub's developer settings.",
  found_at: "2026-12-20T10:00:00Z",
};
const dismissedFinding: SecretFinding = { ...finding, id: "f-2", line: 9, dismissed: { by_id: "u-1", by_login: "alice", reason: "A test fixture", at: "2026-12-20T11:00:00Z" } };

let open: SecretFinding[];
let client: QueryClient;

const findingsUrl = (dismissed: boolean) => `/api/projects/p-1/secret-findings?owner=acme&repo=api&dismissed=${dismissed}&limit=100`;

const serve = () =>
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/projects/p-1") return { id: "p-1", prefix: "ACME", name: "Acme App" };
    if (url === "/api/projects/p-1/secret-scans") return [{ project_id: "p-1", owner: "acme", repo: "api", enabled: true, skipped: 0, open: open.length }];
    if (url === findingsUrl(false)) return { items: open, total: open.length };
    if (url === findingsUrl(true)) return { items: [...open, dismissedFinding], total: open.length + 1 };
    throw new Error(`unexpected ${url}`);
  });

const renderWith = (ui: React.ReactElement) => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
};

beforeEach(() => {
  open = [finding];
  mockParams = { projectId: "p-1", owner: "acme", repo: "api" };
  mockPush.mockReset();
  mockBack.mockReset();
  jest.mocked(api.get).mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.delete).mockReset();
});

test("a viewer the server refuses gets the plain refusal and no finding", async () => {
  jest.mocked(api.get).mockRejectedValue(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
  await renderWith(<SecretFindingsScreen />);

  expect(await screen.findByText("You can't see this repository's secret findings.")).toBeTruthy();
  expect(screen.queryByText("config/dev.env:3")).toBeNull();
});

test("a push's frame refetches only the repository it names and brings its new finding into the open list", async () => {
  open = [];
  serve();
  await renderWith(<SecretFindingsScreen />);
  expect(await screen.findByText("No secrets found.")).toBeTruthy();
  const findingsReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === findingsUrl(false)).length;
  const before = findingsReads();

  open = [finding];
  const pushed = (repo: string) => ({ topic: "secret_scan.found", type: "event", payload: { project_id: "p-1", owner: "acme", repo, commit: "c0ffee", found: 1, held: 0 } });
  await act(async () => dispatch(client)(pushed("web")));
  expect(findingsReads()).toBe(before);

  dispatch(client)(pushed("api"));

  expect(await screen.findByText("config/dev.env:3")).toBeTruthy();
  expect(screen.getByText("GITHUB_TOKEN=ghp_****")).toBeTruthy();
});

test("Show dismissed brings a dismissed finding back with who set it aside, and Restore puts it back in the open list", async () => {
  serve();
  jest.mocked(api.delete).mockResolvedValue({ ...dismissedFinding, dismissed: undefined });
  await renderWith(<SecretFindingsScreen />);
  await screen.findByText("config/dev.env:3");
  expect(screen.queryByText("config/dev.env:9")).toBeNull();

  const user = userEvent.setup();
  await user.press(screen.getByRole("switch", { name: "Show dismissed findings" }));

  expect(await screen.findByText("config/dev.env:9")).toBeTruthy();
  expect(screen.getByText("Dismissed by alice: A test fixture")).toBeTruthy();
  await user.press(screen.getByRole("button", { name: "Restore" }));

  expect(api.delete).toHaveBeenCalledWith("/api/projects/p-1/secret-findings/f-2/dismiss");
});

describe("DismissFindingSheet", () => {
  beforeEach(() => {
    mockParams = { projectId: "p-1", id: "f-1", where: "config/dev.env:3" };
  });

  test("shows the server's refusal and stays open", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "You can't dismiss secret findings in this project." }, "POST failed: 403"));
    await renderWith(<DismissFindingSheet />);
    const user = userEvent.setup();

    await user.type(screen.getByLabelText("Why"), "A test fixture");
    await user.press(screen.getByRole("button", { name: "Dismiss" }));

    expect(await screen.findByText("You can't dismiss secret findings in this project.")).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("needs a reason, then sends it trimmed and closes", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...finding, dismissed: { by_id: "u-1", by_login: "alice", reason: "Rotated", at: "2026-12-20T11:00:00Z" } });
    await renderWith(<DismissFindingSheet />);
    const user = userEvent.setup();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeDisabled();

    await user.type(screen.getByLabelText("Why"), "  Rotated  ");
    await user.press(screen.getByRole("button", { name: "Dismiss" }));

    expect(api.post).toHaveBeenCalledWith("/api/projects/p-1/secret-findings/f-1/dismiss", { reason: "Rotated" });
    expect(mockBack).toHaveBeenCalled();
  });
});
