import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

// The URL builders are evaluated at module scope, so each test re-imports the module with a fresh environment (vi.resetModules + dynamic import).

// Transforming the client's module graph once here keeps the first case's budget for its own import, not a cold transform under full-suite load.
beforeAll(async () => {
  await import("@/api/client");
}, 60_000);

const load = async () => {
  vi.resetModules();
  return import("@/api/client");
};

const unstub = () => {
  vi.unstubAllEnvs();
  vi.resetModules();
};

describe("joinAPIURL", () => {
  afterEach(unstub);

  it("does not double-slash a same-origin base (VITE_API_URL=/)", async () => {
    vi.stubEnv("VITE_API_URL", "/");
    const { joinAPIURL } = await load();
    expect(joinAPIURL("/auth/github")).toBe("/auth/github");
  });

  it("keeps an absolute base intact", async () => {
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
    const { joinAPIURL } = await load();
    expect(joinAPIURL("/auth/github")).toBe("http://localhost:8080/auth/github");
  });

  it("trims a trailing slash on an absolute base", async () => {
    vi.stubEnv("VITE_API_URL", "https://api.example.com/");
    const { joinAPIURL } = await load();
    expect(joinAPIURL("/auth/github")).toBe("https://api.example.com/auth/github");
  });
});

describe("resolveWSBase", () => {
  afterEach(unstub);

  it("derives the page host for same-origin builds (no //ws/… host bug)", async () => {
    vi.stubEnv("VITE_API_URL", "/");
    const { resolveWSBase } = await load();
    expect(resolveWSBase()).toBe(`ws://${window.location.host}`);
  });

  it("swaps the scheme for an absolute API base", async () => {
    vi.stubEnv("VITE_API_URL", "https://api.example.com");
    const { resolveWSBase } = await load();
    expect(resolveWSBase()).toBe("wss://api.example.com");
  });
});

describe("the shared client", () => {
  afterEach(unstub);

  it.each(["https://outside.example/x.json", "//outside.example/x"])("keeps %s on the API base, so the session token never leaves", async (url) => {
    vi.stubEnv("VITE_API_URL", "/");
    const { api } = await load();
    expect(api.getUri({ url })).not.toMatch(/^(https?:)?\/\/outside\.example/);
    expect(api.getUri({ url }).startsWith("/")).toBe(true);
  });
});
