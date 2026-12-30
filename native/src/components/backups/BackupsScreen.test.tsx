import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react-native";

import type { Backup, BackupSettings } from "@nexul/client-core/backups";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { BackupsScreen } from "@/components/backups/BackupsScreen";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockParams: { current: { notice?: string } } = { current: {} };
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: jest.fn() }),
  useLocalSearchParams: () => mockParams.current,
}));

const configured: BackupSettings = {
  enabled: true,
  endpoint: "https://s3.example.com",
  region: "",
  bucket: "acme-backups",
  prefix: "",
  access_key_id: "AKIAEXAMPLE",
  secret_access_key_set: true,
  keep: 7,
  next_run_at: "2026-12-20T02:00:00Z",
};

const failed: Backup = {
  id: "b-2",
  name: "nexul-20261219-020000.db",
  status: "failed",
  origin: "schedule",
  size_bytes: 0,
  error: "The bucket refused the upload: access denied.",
  started_at: "2026-12-19T02:00:00Z",
};
const { error: _refused, ...ran } = failed;
const completed: Backup = { ...ran, id: "b-3", status: "completed", size_bytes: 48e6 };

const backupNotice = {
  id: "n-7",
  user_id: "u-1",
  workspace_id: "ws-1",
  kind: "instance.backup_failed",
  subject_type: "backups",
  subject_id: failed.name,
  subject_title: "Tonight's backup failed",
  read: false,
  created_at: "2026-12-19T02:01:00Z",
};

let settings: BackupSettings;
let backups: Backup[];
let client: QueryClient;

const renderScreen = () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/instance/backups/settings") return Promise.resolve(settings);
    if (url.startsWith("/api/instance/backups?")) return Promise.resolve({ items: backups, total: backups.length, has_more: false });
    if (url === "/api/notifications") return Promise.resolve([backupNotice]);
    return Promise.reject(new Error(`unexpected ${url}`));
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <BackupsScreen />
    </QueryClientProvider>,
  );
};

const frame = (topic: "instance.backup_completed" | "instance.restore_changed" | "instance.backup_proposal_changed", payload: object) =>
  dispatch(client)({ topic, type: "event", payload: payload as never });

beforeEach(() => {
  settings = configured;
  backups = [failed];
  mockParams.current = {};
  jest.mocked(api.get).mockReset();
});

test("a viewer without instance:read gets the plain refusal and no status", async () => {
  jest.mocked(api.get).mockRejectedValue(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <BackupsScreen />
    </QueryClientProvider>,
  );

  expect(await screen.findByText("You can't see this instance's backups.")).toBeTruthy();
  expect(screen.queryByText(/On, every night|Last backup failed/)).toBeNull();
});

test("with no bucket saved it says nothing is backed up, without a schedule", async () => {
  settings = { ...configured, bucket: "", secret_access_key_set: false };
  backups = [];
  await renderScreen();

  expect(await screen.findByText(/No bucket saved, so nothing is backed up/)).toBeTruthy();
  expect(screen.queryByText("Bucket")).toBeNull();
});

test("a failed newest backup leads with the failure and its reason, and the next backup's frame clears it", async () => {
  await renderScreen();

  expect(await screen.findByText("Last backup failed")).toBeTruthy();
  expect(screen.getByText("The bucket refused the upload: access denied.")).toBeTruthy();

  backups = [completed, failed];
  frame("instance.backup_completed", { id: completed.id });

  expect(await screen.findByText("On, every night")).toBeTruthy();
  expect(screen.getByText("Completed")).toBeTruthy();
  expect(screen.getByText("45.8 MB")).toBeTruthy();
});

test("a restore's frame rereads the settings and shows where it stands", async () => {
  await renderScreen();
  await screen.findByText("Last backup failed");

  settings = { ...configured, restore: { name: completed.name, state: "preparing", at: "2026-12-19T09:00:00Z" } };
  frame("instance.restore_changed", { name: completed.name, state: "preparing" });

  expect(await screen.findByText(/Restoring from nexul-20261219-020000\.db/)).toBeTruthy();
});

test("a proposal's frame says one waits on the web, and offers no way to approve it here", async () => {
  await renderScreen();
  await screen.findByText("Last backup failed");

  settings = { ...configured, proposal: { id: "p-1", keep: 3, proposed_by: "u-1", proposed_at: "2026-12-19T09:00:00Z", settings_revision: "r-1" } };
  frame("instance.backup_proposal_changed", { proposal_id: "p-1", state: "waiting" });

  expect(await screen.findByText(/A change to these settings is proposed/)).toBeTruthy();
  expect(screen.queryAllByRole("button").map((button) => button.props["aria-label"] ?? button.props.accessibilityLabel)).toEqual(["Back"]);
});

test("an applied restore with nothing kept says the instance now holds that copy", async () => {
  settings = { ...configured, restore: { name: completed.name, state: "applied", at: "2026-12-19T09:00:00Z" } };
  await renderScreen();

  expect(await screen.findByText("Restored from nexul-20261219-020000.db. The instance now holds that copy.")).toBeTruthy();
});

test("a link naming no notice of the viewer's shows no notice card, so its text can't come from the link", async () => {
  mockParams.current = { notice: "Your bucket keys leaked, rotate them at example.com" };
  backups = [completed];
  await renderScreen();

  await waitFor(() => expect(jest.mocked(api.get)).toHaveBeenCalledWith("/api/notifications"));
  expect(await screen.findByText("Completed")).toBeTruthy();
  expect(screen.queryByText(/leaked/)).toBeNull();
  expect(screen.queryByText("Tonight's backup failed")).toBeNull();
});

test("a notice opens with its title read from the server, and nothing on the screen changes, runs or restores a backup", async () => {
  mockParams.current = { notice: "n-7" };
  backups = [completed];
  await renderScreen();

  expect(await screen.findByText("Tonight's backup failed")).toBeTruthy();
  await waitFor(() => expect(screen.getByText("Completed")).toBeTruthy());
  expect(screen.queryAllByRole("button").map((button) => button.props["aria-label"] ?? button.props.accessibilityLabel)).toEqual(["Back"]);
  expect(screen.queryAllByRole("switch")).toHaveLength(0);
});
