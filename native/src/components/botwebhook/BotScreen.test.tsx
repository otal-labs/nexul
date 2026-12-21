import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import type { Botwebhook } from "@nexul/client-core/botwebhook";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { BotScreen } from "@/components/botwebhook/BotScreen";
import { BotsScreen } from "@/components/botwebhook/BotsScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn(), delete: jest.fn() } }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(async () => true) }));

const mockRouter = { push: jest.fn(), back: jest.fn(), setParams: jest.fn() };
let mockParams: Record<string, string> = {};
jest.mock("expo-router", () => ({
  useLocalSearchParams: () => mockParams,
  useRouter: () => mockRouter,
  Stack: { Screen: () => null },
}));

const mailBot: Botwebhook = {
  id: "b-1",
  conversation_id: "c-1",
  name: "Vendor mail",
  created_by: "u-1",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
  post_count: 0,
  kind: "email",
  address: "nexul+c-abc123@example.com",
  senders: ["@example.com"],
};

let bots: Botwebhook[] = [];

const renderScreen = async (ui: React.ReactElement) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
  await render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
  return client;
};

beforeEach(() => {
  bots = [mailBot];
  mockParams = { conversationId: "c-1", botId: "b-1" };
  Object.values(mockRouter).forEach((fn) => fn.mockReset());
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useSessionStore.setState({ host: "https://nexul.example.com" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.delete).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") {
      return { role_name: "Admin", permissions: ["botwebhook:read", "botwebhook:write", "botwebhook:delete"], show_locked_actions: false } satisfies MyWorkspaceInfo;
    }
    if (url === "/api/workspaces/ws-1/people") return { people: [{ user_id: "u-1", login: "alice", display_name: "Alice" }] };
    if (url === "/api/chat/conversations?workspace_id=ws-1") return [{ id: "c-1", kind: "channel", name: "alerts" }];
    if (url === "/api/conversations/c-1/botwebhooks") return bots;
    if (url === "/api/conversations/c-1/botwebhooks?deleted=true") return [];
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("BotScreen", () => {
  test("a refused create shows the server's reason and stays on the new bot", async () => {
    mockParams = { conversationId: "c-1" };
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "Another bot here is called Vendor mail." }, "POST failed: 409"));
    await renderScreen(<BotScreen />);
    const user = userEvent.setup();

    await user.type(screen.getByLabelText("Name"), "Vendor mail");
    await user.type(screen.getByLabelText("Takes mail from"), "alice@example.com, @example.org");
    await user.press(screen.getByRole("button", { name: "Create bot" }));

    expect(await screen.findByText("Another bot here is called Vendor mail.")).toBeTruthy();
    expect(api.post).toHaveBeenCalledWith("/api/conversations/c-1/botwebhooks", {
      name: "Vendor mail",
      kind: "email",
      senders: ["alice@example.com", "@example.org"],
      avatar: "",
    });
    expect(mockRouter.setParams).not.toHaveBeenCalled();
  });

  test("Regenerate asks first, then says the old address no longer works", async () => {
    jest.mocked(api.patch).mockResolvedValue({ ...mailBot, address: "nexul+c-def456@example.com" });
    await renderScreen(<BotScreen />);
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Regenerate address" }));
    expect(api.patch).not.toHaveBeenCalled();
    expect(screen.getByText(/Mail to the old address is dropped/)).toBeTruthy();

    await user.press(screen.getByRole("button", { name: "Regenerate address" }));
    expect(api.patch).toHaveBeenCalledWith("/api/botwebhooks/b-1", { regenerate: true });
    expect(await screen.findByText("New address. The old one no longer works.")).toBeTruthy();
  });

  test("a refused delete keeps the bot and says why; Keep it backs out", async () => {
    jest.mocked(api.delete).mockRejectedValue(new ApiError(403, { message: "Your role can't delete bots" }, "DELETE failed: 403"));
    await renderScreen(<BotScreen />);
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Delete bot" }));
    await user.press(screen.getByRole("button", { name: "Delete bot" }));

    expect(await screen.findByText(/Your role can't delete bots/)).toBeTruthy();
    expect(mockRouter.back).not.toHaveBeenCalled();
    await user.press(screen.getByRole("button", { name: "Keep it" }));
    expect(screen.getByText("nexul+c-abc123@example.com")).toBeTruthy();
  });
});

describe("BotsScreen", () => {
  test("a bot made elsewhere shows on its frame", async () => {
    mockParams = { id: "c-1" };
    const client = await renderScreen(<BotsScreen />);
    expect(await screen.findByText("Vendor mail")).toBeTruthy();

    bots = [...bots, { ...mailBot, id: "b-2", name: "CI", kind: "webhook", url: "/hooks/bots/xyz" }];
    await act(async () =>
      dispatch(client)({ topic: "botwebhook.created", type: "event", payload: { botwebhook_id: "b-2", conversation_id: "c-1", workspace_id: "ws-1", name: "CI" } }),
    );

    expect(await screen.findByText("CI")).toBeTruthy();
    expect(screen.getByText("2 of 10")).toBeTruthy();
  });
});
