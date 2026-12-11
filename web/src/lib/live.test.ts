// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { collabAddress } from "@/lib/collab/url";
import { liveAddress, logsAddress, socketPathAddress } from "@/lib/live";
import { stackLogSource } from "@/models/ContainerLog";

const SESSION = "ses_secret-session-token";

vi.mock("@/api/client", () => ({
  api: { post: vi.fn() },
  resolveWSBase: () => "ws://localhost:8080",
}));

const originalWS = import.meta.env.VITE_WS_URL;

afterEach(() => {
  vi.stubEnv("VITE_WS_URL", originalWS);
});

const tickets = () => {
  let n = 0;
  vi.mocked(api.post).mockImplementation(() => Promise.resolve({ data: { ticket: `wst_${++n}` } }));
};

// Proxies and access logs keep a socket's address, so none the client builds holds a credential: each holds a ticket
// that opens one socket, minted for that connect, and never the session token or a token parameter.
describe("socket addresses", () => {
  it.each([
    ["the live events", () => liveAddress()],
    ["a container's logs", () => logsAddress(stackLogSource("s-1", "web app").path, 20)],
    ["a terminal", () => socketPathAddress("/pairing/terminals/t-1")],
    ["a doc's live room", () => collabAddress("doc-1", "edit")],
  ])("%s carry a fresh ticket and no credential", async (_, address) => {
    vi.stubEnv("VITE_WS_URL", undefined);
    tickets();
    const open = address();
    const [first, second] = [new URL(await open()), new URL(await open())];

    for (const url of [first, second]) {
      expect(url.href).not.toContain(SESSION);
      expect(url.searchParams.has("token")).toBe(false);
    }
    expect(first.searchParams.get("ticket")).toBe("wst_1");
    expect(second.searchParams.get("ticket")).toBe("wst_2");
    expect(api.post).toHaveBeenCalledWith("/api/auth/socket-tickets");
  });

  it("keep their path and query, and a configured socket host", async () => {
    tickets();
    vi.stubEnv("VITE_WS_URL", undefined);
    expect(await logsAddress(stackLogSource("s-1", "web app").path, 20)()).toBe(
      "ws://localhost:8080/ws/stacks/s-1/services/web%20app/logs?tail=20&ticket=wst_1",
    );
    vi.stubEnv("VITE_WS_URL", "ws://example.com/ws/events");
    expect(await liveAddress()()).toBe("ws://example.com/ws/events?ticket=wst_2");
  });
});
