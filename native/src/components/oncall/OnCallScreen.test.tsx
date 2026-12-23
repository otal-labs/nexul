import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { OnCall } from "@nexul/client-core/onCall";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { OnCallScreen } from "@/components/oncall/OnCallScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), put: jest.fn(), delete: jest.fn() } }));

const week = (from: string, to: string, rest: object) => ({ starts_at: `2027-01-${from}T00:00:00Z`, ends_at: `2027-01-${to}T00:00:00Z`, login: "bob", ...rest });

let onCall: OnCall;

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <OnCallScreen projectId="p-1" />
    </QueryClientProvider>,
  );

// The viewer is alice: bob asks her for his week, she has one she can hand over, and one she has asked bob about.
beforeEach(() => {
  onCall = {
    role_id: "r-ops",
    role: "Ops",
    on_now: "bob",
    people: ["alice", "bob"],
    weeks: [week("04", "11", { asked: "alice" }), week("11", "18", { login: "alice" }), week("18", "25", { login: "alice", asked: "bob" })],
  };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  for (const send of [api.post, api.put, api.delete]) jest.mocked(send).mockReset().mockResolvedValue(null);
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "u-1", login: "alice" } };
    if (url === "/api/projects?workspace_id=ws-1") return [{ id: "p-1", name: "Storefront", prefix: "SHOP" }];
    if (url === "/api/projects/p-1/on-call") return onCall;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("OnCallScreen", () => {
  test("a refused answer shows the server's reason and reads the weeks again", async () => {
    jest.mocked(api.put).mockImplementation(async () => {
      onCall = { ...onCall, weeks: [week("04", "11", {})] };
      throw new ApiError(409, { message: "nobody is asking you to take that week any more" }, "PUT failed: 409");
    });
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: /^Take (4 Jan|Jan 4)/ }));

    expect(await screen.findByText(/nobody is asking you/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Take/ })).toBeNull();
  });

  test.each([
    [/^Take (4 Jan|Jan 4)/, () => api.put, ["/api/projects/p-1/on-call/weeks/2027-01-04/offer", { accept: true }]],
    [/^Say no to (4 Jan|Jan 4)/, () => api.put, ["/api/projects/p-1/on-call/weeks/2027-01-04/offer", { accept: false }]],
    [/^Withdraw the request for (18 Jan|Jan 18)/, () => api.delete, ["/api/projects/p-1/on-call/weeks/2027-01-18/offer"]],
  ])("%s sends that answer for that week", async (name, send, args) => {
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name }));

    expect(send()).toHaveBeenCalledWith(...args);
  });

  test("an older server's answer, with no weeks, says who is on call and never that nobody is", async () => {
    onCall = { role_id: "r-ops", role: "Ops", on_now: "bob" };
    await renderScreen();

    expect(await screen.findByText("bob is on call.")).toBeTruthy();
    expect(screen.getByText("This server doesn't list the weeks")).toBeTruthy();
    expect(screen.queryByText("No role is on call")).toBeNull();
  });

  test("handing over a week asks the person picked, and a no later leads back to Hand over", async () => {
    await renderScreen();
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: /^Hand over (11 Jan|Jan 11)/ }));
    await user.press(screen.getByRole("button", { name: /^Ask bob to take (11 Jan|Jan 11)/ }));

    expect(api.post).toHaveBeenCalledWith("/api/projects/p-1/on-call/weeks/2027-01-11/offer", { to: "bob" });
    expect(await screen.findByRole("button", { name: /^Hand over (11 Jan|Jan 11)/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Ask bob/ })).toBeNull();
  });
});
