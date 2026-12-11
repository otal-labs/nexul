import { api } from "@/api/client";
import { liveAddress } from "@/api/events";
import { logsAddress } from "@/api/logs";

jest.mock("@/api/client", () => ({ api: { post: jest.fn() } }));

const SESSION = "ses_secret-session-token";

// Proxies and access logs keep a socket's address, so none the phone builds holds a credential: each holds a ticket
// that opens one socket, minted for that connect, and never the session token or a token parameter.
describe("socket addresses", () => {
  beforeEach(() => {
    let n = 0;
    jest.mocked(api.post).mockImplementation(() => Promise.resolve({ ticket: `wst_${++n}` }) as never);
  });

  test.each([
    ["the live events", () => liveAddress("https://nexul.example.com")],
    ["a container's logs", () => logsAddress("https://nexul.example.com", "s-1", "web app", 20)],
  ])("%s carry a fresh ticket and no credential", async (_, address) => {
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

  test("switch the scheme and keep the path and query", async () => {
    expect(await liveAddress("http://10.0.2.2:18980")()).toBe("ws://10.0.2.2:18980/ws/events?ticket=wst_1");
    expect(await logsAddress("https://nexul.example.com", "s-1", "web app", 20)()).toBe(
      "wss://nexul.example.com/ws/stacks/s-1/services/web%20app/logs?tail=20&ticket=wst_2",
    );
  });
});
