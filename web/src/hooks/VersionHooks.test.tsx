import { render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { pollServerStart, shouldPromptReload, useServerVersion } from "@/hooks/VersionHooks";
import { useServerUpdateStore } from "@/stores/serverUpdateStore";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get } }));

const version = {
  version: "v0.2.0-beta-310",
  channel: "beta",
  latest: { version: "v0.2.0-beta-331", url: "https://github.com/otal-labs/nexul/releases/tag/v0.2.0-beta-331" },
  update_available: true,
};

const Harness = ({ enabled = true }: { enabled?: boolean }) => {
  useServerVersion(enabled);
  return null;
};

describe("useServerVersion", () => {
  beforeEach(() => {
    mocks.get.mockReset();
  });

  it("does not fetch when disabled", () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Harness enabled={false} />
      </QueryClientProvider>,
    );
    expect(mocks.get).not.toHaveBeenCalled();
  });
});

describe("shouldPromptReload", () => {
  it("is false before any version has loaded", () => {
    expect(shouldPromptReload(null, "v0.2.0")).toBe(false);
  });

  it("is false when the version has not changed", () => {
    expect(shouldPromptReload("v0.2.0", "v0.2.0")).toBe(false);
  });

  it("is true when the version changed since the tab first loaded", () => {
    expect(shouldPromptReload("v0.2.0", "v0.2.1")).toBe(true);
  });
});

describe("notifyIfServerUpdated", () => {
  const upgraded = { ...version, version: "v0.2.0-beta-331", update_available: false };

  beforeEach(() => {
    vi.resetModules();
  });

  it("goes to the network past a pre-upgrade cache and flags the new version as pending", async () => {
    const { notifyIfServerUpdated, useServerVersion: freshUseServerVersion, getServerVersionKey } =
      await import("@/hooks/VersionHooks");
    const { useServerUpdateStore } = await import("@/stores/serverUpdateStore");
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: 30_000 } } });
    const FreshHarness = () => {
      freshUseServerVersion();
      return null;
    };
    mocks.get.mockResolvedValueOnce({ data: version });
    render(
      <QueryClientProvider client={client}>
        <FreshHarness />
      </QueryClientProvider>,
    );
    await vi.waitFor(() => expect(client.getQueryData([getServerVersionKey])).toEqual(version));

    mocks.get.mockResolvedValueOnce({ data: upgraded });
    await notifyIfServerUpdated(client);

    expect(client.getQueryData([getServerVersionKey])).toEqual(upgraded);
    expect(useServerUpdateStore.getState().pendingVersion).toBe("v0.2.0-beta-331");
  });
});

describe("pollServerStart", () => {
  const starting = { version: "v0.4.0", step: "Updating the database: 12 of 71 changes", done: 12, total: 71 };

  beforeEach(() => {
    mocks.get.mockReset();
    useServerUpdateStore.setState({ starting: { ...starting, done: 3 }, pendingVersion: null });
  });

  it("keeps the newest step while the server still starts", async () => {
    mocks.get.mockResolvedValueOnce({ status: 503, data: { starting } });
    await pollServerStart(new QueryClient());
    expect(useServerUpdateStore.getState().starting).toEqual(starting);
  });

  it("keeps waiting through the proxy's 502 and a refused connection", async () => {
    mocks.get.mockResolvedValueOnce({ status: 502, data: "Bad gateway" }).mockRejectedValueOnce(new Error("Network Error"));
    await pollServerStart(new QueryClient());
    await pollServerStart(new QueryClient());
    expect(useServerUpdateStore.getState().starting?.done).toBe(3);
  });

  it("hands over to the updated-version banner once the server serves", async () => {
    mocks.get.mockResolvedValueOnce({ status: 404, data: {} }).mockResolvedValue({ data: { version: "v0.4.0" } });
    await pollServerStart(new QueryClient());
    expect(useServerUpdateStore.getState().starting).toBeNull();
    expect(mocks.get).toHaveBeenLastCalledWith("/api/version");
  });
});
