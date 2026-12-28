import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "@/App";
import { startFirstReads } from "@/lib/firstReads";
import { queryClient } from "@/lib/queryClient";
import { useSessionStore } from "@/stores/sessionStore";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get },
  errorMessage: vi.fn(() => "Something went wrong"),
  joinAPIURL: (path: string) => `http://localhost:8080${path}`,
}));

describe("App", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    mocks.get.mockResolvedValue({ data: { configured: true } });
    // App owns a module-scoped QueryClient with a 30s staleTime; clearing it keeps one test's cached bootstrap answer from serving the next.
    queryClient.clear();
    useSessionStore.setState({ token: null, isLoggedIn: false });
  });

  const asked = () => mocks.get.mock.calls.map(([url]) => url as string);

  // Each of these used to wait for the answer before it, a round trip apiece on a cold start.
  it("asks for the account and its workspaces beside the bootstrap status, before anything renders", () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    startFirstReads(queryClient);
    expect(asked().sort()).toEqual(["/api/auth/bootstrap-status", "/api/auth/me", "/api/workspaces"]);
  });

  it("asks for no account when nobody is signed in, and for nothing twice once the app renders", async () => {
    startFirstReads(queryClient);
    expect(asked()).toEqual(["/api/auth/bootstrap-status"]);
    render(<App />);
    await screen.findByRole("link", { name: "Sign in" });
    expect(asked().filter((url) => url === "/api/auth/bootstrap-status")).toHaveLength(1);
  });

  it("renders the home page through the router", async () => {
    render(<App />);
    expect(
      await screen.findByRole("heading", { name: "Docs, tickets, chat, and deploys in one place." }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Sign in" })).toBeInTheDocument();
  });

  it("shows the setup code screen instead of the router when unconfigured", async () => {
    mocks.get.mockResolvedValue({ data: { configured: false, setup_open: true } });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /enter the setup code/i })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Sign in" })).not.toBeInTheDocument();
  });
});
