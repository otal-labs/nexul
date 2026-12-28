import { act, render, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { api } from "@/api/client";
import { App } from "@/App";
import { startFirstReads } from "@/lib/firstReads";
import { queryClient } from "@/lib/queryClient";
import { useSessionStore } from "@/stores/sessionStore";
import { useViewAsStore } from "@/stores/viewAsStore";

const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// Everyone is named after the token they came with, so an answer says which session asked for it.
const answers = (url: string | undefined, who: string): unknown => {
  if (url === "/api/auth/me") return { user: { id: who, name: who, timezone } };
  if (url === "/api/workspaces") return [];
  return { configured: true };
};

const shown = () => queryClient.getQueryData<{ user: { id: string } }>(["getMe"])?.user.id;

// Signing in over a stored session loads no new page, so nothing read as the account before may be left to show.
describe("a sign-in over a stored session", () => {
  beforeEach(() => {
    queryClient.clear();
    api.defaults.adapter = async (config) => ({
      data: answers(config.url, String(config.headers.Authorization)), status: 200, statusText: "OK", headers: {}, config,
    });
    useSessionStore.setState({ token: null, isLoggedIn: false });
    useSessionStore.setState({ token: "alice", isLoggedIn: true });
  });

  it("asks for nothing as the account before when single sign-on lands on the sign-in page", async () => {
    window.history.replaceState(null, "", "/login?token=bob");
    startFirstReads(queryClient);
    expect(queryClient.getQueryCache().getAll().map((query) => query.queryKey)).toEqual([["getBootstrapStatus"]]);
    render(<App />);
    await waitFor(() => expect(shown()).toBe("Bearer bob"));
  });

  it("drops what was read as the account before, and its view as a member, when a page signs someone else in", async () => {
    window.history.replaceState(null, "", "/login/owner");
    startFirstReads(queryClient);
    render(<App />);
    await waitFor(() => expect(shown()).toBe("Bearer alice"));
    useViewAsStore.getState().start({ workspaceId: "w1", workspaceName: "Acme", userId: "u-carol", name: "Carol", avatarUrl: "" });

    act(() => useSessionStore.getState().login("bob"));

    await waitFor(() => expect(shown()).toBe("Bearer bob"));
    expect(useViewAsStore.getState().target).toBeNull();
  });
});
