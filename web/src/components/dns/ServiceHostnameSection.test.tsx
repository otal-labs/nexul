import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ServiceHostnameSection } from "@/components/dns/ServiceHostnameSection";
import type { Container } from "@/models/Stack";
import { resetViewer, viewer } from "@/test/viewerActions";

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  delete: vi.fn(),
  errorMessage: vi.fn(),
  toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, post: mocks.post, delete: mocks.delete },
  errorMessage: mocks.errorMessage,
}));

vi.mock("sonner", () => ({ toast: mocks.toast }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/viewerActions")).mockedActionState);

const containers: Container[] = [
  { id: "svc-api", stack_id: "stack-1", name: "api", declared: {}, status: "healthy", ports: ["8080:8080"] },
];

const renderSection = (list = containers) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ServiceHostnameSection containers={list} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

const cloudflareConnector = (configured: boolean) => [
  {
    connector: { id: "cloudflare", name: "Cloudflare", description: "", category: "infrastructure", icon: "cloudflare" },
    status: { configured },
    available: true,
  },
];

const gateway = {
  id: "gw1",
  kind: "tunnel",
  docker_network: "nexul",
  service_id: "svc-cf",
  service_name: "cloudflared-instance",
  tunnel_id: "t1",
  zone_id: "z1",
  zone: "example.com",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

describe("ServiceHostnameSection", () => {
  beforeEach(() => {
    resetViewer();
    viewer.instance = ["dns:write", "dns:delete"];
    mocks.get.mockReset();
    mocks.post.mockReset();
    mocks.delete.mockReset();
    mocks.errorMessage.mockClear();
  });

  const mockUnconnected = (instancePermissions: string[]) =>
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/auth/me") return { data: { user: { id: "u1" }, instance_permissions: instancePermissions } };
      if (url === "/api/connectors") return { data: cloudflareConnector(false) };
      return { data: [] };
    });

  it("links to Connectors when no provider is configured and the viewer can connect one", async () => {
    mockUnconnected(["connectors:write"]);
    renderSection();
    expect(await screen.findByRole("link", { name: "Connect Cloudflare" })).toHaveAttribute("href", "/settings/connectors");
  });

  it("says who to ask when no provider is configured and the viewer can't connect one", async () => {
    mockUnconnected(["connectors:read"]);
    renderSection();
    expect(await screen.findByText("Ask the instance owner to connect Cloudflare.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Connect Cloudflare" })).not.toBeInTheDocument();
  });

  it("shows a failed exposures load as an error, without claiming nothing is exposed", async () => {
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      if (url === "/api/dns/exposures") throw new Error("boom");
      return { data: [] };
    });
    renderSection();
    expect(await screen.findByText("Couldn't load DNS.")).toBeInTheDocument();
    expect(screen.queryByText(/not exposed yet/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^expose$/i })).not.toBeInTheDocument();
  });

  it("says when nothing serves a hostname: its container never ran and the stack's others do", async () => {
    const exposure = { id: "exp1", gateway_id: "gw1", hostname: "shop.example.com", service_id: "svc-shop", service: "shop", port: 8080, zone_id: "z1", zone: "example.com" };
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      return { data: url === "/api/dns/exposures" ? [exposure] : [] };
    });
    const placeholder: Container = { id: "svc-shop", stack_id: "stack-1", name: "shop", declared: {}, status: "pending" };
    const { unmount } = renderSection([placeholder]);
    expect(await screen.findByText("→ shop:8080")).toBeInTheDocument();
    expect(screen.queryByText(/nothing serves this hostname/i)).not.toBeInTheDocument();
    unmount();
    renderSection([placeholder, { ...placeholder, id: "svc-api", name: "api", status: "running", container_name: "shop-api-1" }]);
    expect(await screen.findByText(/nothing serves this hostname/i)).toBeInTheDocument();
  });

  it("says that a DNS record from before Nexul stays, or what it goes back to", async () => {
    const exposure = { gateway_id: "gw1", service_id: "svc-api", service: "api", port: 8080, zone_id: "z1", zone: "example.com" };
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      const exposures = [
        { ...exposure, id: "exp1", hostname: "made.example.com" },
        { ...exposure, id: "exp2", hostname: "kept.example.com", record_adopted: true },
        { ...exposure, id: "exp3", hostname: "changed.example.com", record_adopted: true, record_before: { type: "A", content: "192.0.2.7" } },
      ];
      return { data: url === "/api/dns/exposures" ? exposures : [] };
    });
    renderSection();
    expect(await screen.findByText("Its DNS record was there before Nexul and stays when you unexpose it.")).toBeInTheDocument();
    expect(screen.getByText("Its DNS record was there before Nexul and goes back to A 192.0.2.7 when you unexpose it.")).toBeInTheDocument();
    expect(screen.getAllByText(/was there before Nexul/)).toHaveLength(2);
  });

  it("lists existing exposures for this stack's containers, by container id, with their gateway kind", async () => {
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      if (url === "/api/dns/exposures") {
        return {
          data: [
            {
              id: "exp1",
              gateway_id: "gw1",
              hostname: "api.example.com",
              service_id: "svc-api",
              service: "api",
              port: 8080,
              zone_id: "z1",
              zone: "example.com",
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
            {
              // Not one of this stack's containers — must not show up.
              id: "exp2",
              gateway_id: "gw1",
              hostname: "other.example.com",
              service_id: "svc-other",
              service: "other",
              port: 9090,
              zone_id: "z1",
              zone: "example.com",
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
          ],
        };
      }
      return { data: [] };
    });
    mocks.delete.mockResolvedValue({ data: {} });
    renderSection();
    const user = userEvent.setup();

    expect(await screen.findByText("api.example.com")).toBeInTheDocument();
    expect(screen.queryByText("other.example.com")).not.toBeInTheDocument();
    expect(screen.getByText("tunnel")).toBeInTheDocument();
    expect(screen.getByText("→ api:8080")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /unexpose api.example.com/i }));
    await user.click(screen.getByRole("button", { name: /unexpose/i }));
    expect(mocks.delete).toHaveBeenCalledWith("/api/dns/exposures/exp1");
  });

  it("exposes a container without a client-chosen gateway", async () => {
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      if (url === "/api/dns/exposures") return { data: [] };
      if (url === "/api/dns/zones") return { data: [{ id: "z1", name: "example.com" }] };
      return { data: [] };
    });
    mocks.post.mockResolvedValue({ data: {} });
    renderSection();
    const user = userEvent.setup();

    await user.click(await screen.findByRole("button", { name: /^expose$/i }));
    await user.type(screen.getByLabelText(/hostname/i), "api.example.com");
    const zoneTrigger = screen.getByRole("combobox", { name: /zone/i });
    await user.click(zoneTrigger);
    await user.click(await screen.findByRole("option", { name: "example.com" }));
    await user.click(screen.getByRole("button", { name: /^expose$/i }));

    expect(mocks.post).toHaveBeenCalledWith(
      "/api/dns/exposures",
      expect.objectContaining({ hostname: "api.example.com", service_id: "svc-api", zone_id: "z1", zone: "example.com" }),
    );
    expect(mocks.post.mock.calls.at(-1)?.[1]).not.toHaveProperty("gateway_id");
  });

  it.each([
    ["hides", false],
    ["locks", true],
  ])("%s Expose and Unexpose from someone whose role holds no DNS action", async (_name, showLocked) => {
    viewer.instance = [];
    viewer.showLocked = showLocked;
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/connectors") return { data: cloudflareConnector(true) };
      if (url === "/api/dns/gateways") return { data: [gateway] };
      if (url === "/api/dns/exposures") {
        return { data: [{ id: "exp1", gateway_id: "gw1", hostname: "api.example.com", service_id: "svc-api", service: "api", port: 8080, zone_id: "z1", zone: "example.com", created_at: "", updated_at: "" }] };
      }
      return { data: [] };
    });
    renderSection();
    const user = userEvent.setup();
    await screen.findByText("api.example.com");

    const writes = [screen.queryByRole("button", { name: /^expose$/i }), screen.queryByRole("button", { name: /unexpose api.example.com/i })].filter(
      (control) => control !== null,
    );
    expect(writes).toHaveLength(showLocked ? 2 : 0);
    for (const control of writes) {
      await user.click(control);
      expect(control).toHaveAttribute("aria-disabled", "true");
    }
    expect(mocks.delete).not.toHaveBeenCalled();
  });
});
