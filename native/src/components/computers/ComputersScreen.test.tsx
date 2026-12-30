import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";
import { setStringAsync } from "expo-clipboard";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ComputersScreen } from "@/components/computers/ComputersScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Computer, ComputerEnrollment } from "@/models/Computer";
import { useClockStore } from "@/stores/clockStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(() => Promise.resolve(true)) }));

const NEVER = "0001-01-01T00:00:00Z";
const waiting: Computer = { id: "c-new", name: "", position: 0, unfinished: true, server_url: "", token_expires_at: NEVER, running: 0, runs_at_once: 1 };
const laptop: Computer = {
  id: "c-1",
  name: "alice-laptop",
  position: 1,
  server_url: "https://c-1.nexul-computer.invalid",
  token_expires_at: "2027-01-20T10:00:00Z",
  running: 0,
  runs_at_once: 1,
  runner: { connected: true, last_seen: "2026-12-21T10:00:00Z" },
  facts: { hostname: "alice-laptop", t3: { state: "answering" } },
};
const SECRET = "eyJ-one-time-code";
const enrollment = (expiresAt: string): ComputerEnrollment => ({
  computer: waiting,
  expires_at: expiresAt,
  commands: { unix: `curl -fsSL https://nexul.io/computer.sh | sudo sh -s -- ${SECRET}`, windows: `irm https://nexul.io/computer.ps1 | iex; ${SECRET}` },
  agent_prompt: `Add this computer to my Nexul: read https://nexul.example.com/api/runners/computer-steps/${SECRET} and follow its steps.`,
});
const inAnHour = () => new Date(Date.now() + 60 * 60_000).toISOString();

let computers: Computer[];
let client: QueryClient;

const renderScreen = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ComputersScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  computers = [laptop];
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/pairing/computers") return { computers };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("ComputersScreen", () => {
  test("a refused command shows the server's reason and no command, and Add a computer stays to try again", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "only you can add a computer" }, "POST failed: 403"));
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Add a computer" }));

    expect(await screen.findByText(/only you can add a computer/)).toBeTruthy();
    expect(screen.queryByLabelText("Install command")).toBeNull();
    expect(screen.getByRole("button", { name: "Add a computer" })).toBeTruthy();
  });

  test("Add a computer shows the command and the agent line, each copyable, and Done leaves no trace of the code", async () => {
    jest.mocked(api.post).mockResolvedValue(enrollment(inAnHour()));
    const user = userEvent.setup();
    await renderScreen();

    expect(await screen.findByText("alice-laptop")).toBeTruthy();
    await user.press(screen.getByRole("button", { name: "Add a computer" }));

    expect(api.post).toHaveBeenCalledWith("/api/pairing/computers/enrollments", {});
    expect(await screen.findByLabelText("Install command")).toBeTruthy();
    const line = screen.getByLabelText("Line for an agent on the computer");
    expect(line).toHaveTextContent(/^Add this computer to my Nexul: read /);
    await user.press(screen.getAllByRole("button", { name: "Copy" })[1]!);
    expect(setStringAsync).toHaveBeenCalledWith(enrollment(inAnHour()).agent_prompt);

    // The code lives in the screen's mutation alone: never in a cached read.
    expect(JSON.stringify(client.getQueryCache().getAll().map((q) => q.state.data))).not.toContain(SECRET);
    await user.press(screen.getByRole("button", { name: "Done" }));
    expect(screen.queryByLabelText("Install command")).toBeNull();
    expect(JSON.stringify(client.getMutationCache().getAll().map((m) => m.state.data))).not.toContain(SECRET);
  });

  test("the checks follow the computer frames: a connected runner turns the first one green", async () => {
    computers = [laptop, waiting];
    jest.mocked(api.post).mockResolvedValue(enrollment(inAnHour()));
    await renderScreen();
    await userEvent.setup().press(await screen.findByRole("button", { name: "Add a computer" }));
    expect(await screen.findByText("0 of 3 passed")).toBeTruthy();

    computers = [laptop, { ...waiting, runner: { connected: true, last_seen: "2026-12-21T10:00:00Z" }, facts: { hostname: "bob-desktop", t3: { state: "installing" } } }];
    await act(async () => dispatch(client)({ topic: "runner.connected", type: "event", payload: {} }));

    expect(await screen.findByText("1 of 3 passed")).toBeTruthy();
    expect(screen.getByLabelText("Computer connected: Connected, bob-desktop")).toBeTruthy();
  });

  test("a command that expired unused offers a new one for the same computer", async () => {
    computers = [laptop, waiting];
    jest.mocked(api.post).mockResolvedValue(enrollment(new Date(Date.now() - 60_000).toISOString()));
    const user = userEvent.setup();
    await renderScreen();
    await user.press(await screen.findByRole("button", { name: "Add a computer" }));

    expect(await screen.findByText("This command expired before the computer used it.")).toBeTruthy();
    expect(screen.queryByLabelText("Line for an agent on the computer")).toBeNull();
    await user.press(screen.getByRole("button", { name: "Make a new command" }));

    expect(api.post).toHaveBeenLastCalledWith("/api/pairing/computers/enrollments", { id: "c-new" });
  });

  test("a computer whose app connected after its command expired keeps its checks and is offered no new command", async () => {
    computers = [laptop, { ...waiting, runner: { connected: true, last_seen: "2026-12-21T10:00:00Z" }, facts: { hostname: "bob-desktop", t3: { state: "installing" } } }];
    jest.mocked(api.post).mockResolvedValue(enrollment(new Date(Date.now() - 60_000).toISOString()));
    await renderScreen();
    await userEvent.setup().press(await screen.findByRole("button", { name: "Add a computer" }));

    expect(await screen.findByLabelText("Computer connected: Connected, bob-desktop")).toBeTruthy();
    expect(screen.queryByText("This command expired before the computer used it.")).toBeNull();
    expect(screen.queryByRole("button", { name: "Make a new command" })).toBeNull();
  });

  test.each([
    ["a tunnel computer still on its tunnel session", { server_url: "https://t3.example.com", token_expires_at: "2027-01-20T10:00:00Z" }, "Paired: Pairing, Pairing through the computer's connection", "2 of 3 passed"],
    ["a refused pairing", { pair_error: "T3 Code refused the pairing" }, "Paired: Failed, T3 Code refused the pairing", "Needs a fix"],
  ])("%s is not Paired, and the checks say so", async (_case, fields, paired, summary) => {
    computers = [laptop, { ...waiting, runner: { connected: true, last_seen: "2026-12-21T10:00:00Z" }, facts: { hostname: "bob-desktop", t3: { state: "answering" } }, ...fields }];
    jest.mocked(api.post).mockResolvedValue(enrollment(inAnHour()));
    await renderScreen();
    await userEvent.setup().press(await screen.findByRole("button", { name: "Add a computer" }));

    expect(await screen.findByLabelText(paired)).toBeTruthy();
    expect(screen.getByText(summary)).toBeTruthy();
    expect(screen.queryByText(/^Paired\. Pick its providers/)).toBeNull();
  });

  test("a computer still waiting for its app stays out of the list", async () => {
    computers = [waiting];
    await renderScreen();
    expect(await screen.findByText("No computers yet")).toBeTruthy();
  });

  test("a new command that fails keeps the expired one's panel, with the reason under it, and a way to try again", async () => {
    computers = [laptop, waiting];
    jest.mocked(api.post).mockResolvedValueOnce(enrollment(new Date(Date.now() - 60_000).toISOString()));
    const user = userEvent.setup();
    await renderScreen();
    await user.press(await screen.findByRole("button", { name: "Add a computer" }));
    jest.mocked(api.post).mockRejectedValueOnce(new ApiError(409, { message: "this computer already has its app" }, "POST failed: 409"));

    await user.press(await screen.findByRole("button", { name: "Make a new command" }));

    expect(await screen.findByText(/this computer already has its app/)).toBeTruthy();
    expect(screen.getByLabelText("Install command")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Make a new command" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add a computer" })).toBeNull();
  });
});

test("how long ago an offline computer was seen moves with the clock", async () => {
  const now = jest.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-30T10:05:00Z"));
  useClockStore.getState().tick();
  computers = [{ ...laptop, runner: { connected: false, last_seen: "2026-12-30T10:00:00Z" } }];
  await renderScreen();
  expect(await screen.findByText("Offline · seen 5m ago")).toBeTruthy();

  now.mockReturnValue(Date.parse("2026-12-30T12:05:00Z"));
  await act(async () => useClockStore.getState().tick());

  expect(screen.getByText("Offline · seen 2h ago")).toBeTruthy();
  now.mockRestore();
});
