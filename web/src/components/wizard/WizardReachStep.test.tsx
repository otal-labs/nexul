import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WizardReachStep } from "@/components/wizard/WizardReachStep";
import { useProjectWizardStore } from "@/stores/projectWizardStore";
import { pickOption } from "@/test/pickOption";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), errorMessage: vi.fn(() => "") }));

vi.mock("@/api/client", async () => ({
  api: { get: (await import("@/test/deployPages")).pagedDeploys(mocks.get), post: mocks.post },
  errorMessage: mocks.errorMessage,
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));

const zones = [{ id: "z1", name: "example.com", status: "active" }];
const services = [
  { id: "c1", stack_id: "stack-1", name: "web", declared: { ports: ["80"] }, status: "running" },
];
const gateways = [
  { id: "g1", kind: "tunnel", docker_network: "api_default", zone_id: "z1", zone: "example.com", created_at: "", updated_at: "" },
];

const renderStep = (onDone = vi.fn(), onSkip = vi.fn(), onBack = vi.fn()) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <WizardReachStep stackId="stack-1" onDone={onDone} onBack={onBack} onSkip={onSkip} />
    </QueryClientProvider>,
  );
  return { onDone, onSkip, onBack };
};

beforeEach(() => {
  mocks.get.mockReset();
  mocks.post.mockReset();
  useProjectWizardStore.getState().reset();
  useProjectWizardStore.getState().setCandidate({
    kind: "compose",
    path: "docker-compose.yml",
    name: "api",
    services: [],
    reachable: { service: "web", port: 80 },
  });
  mocks.get.mockImplementation(async (url: string) => {
    if (url === "/api/dns/zones") return { data: zones };
    if (url === "/api/stacks/stack-1/services") return { data: services };
    if (url === "/api/dns/gateways") return { data: gateways };
    if (url === "/api/stacks/stack-1/deploys") return { data: [{ id: "d1", status: "healthy", created_at: "", log: "" }] };
    return { data: [] };
  });
});

describe("WizardReachStep", () => {
  it("exposes the reachable service through the gateway the server picked", async () => {
    mocks.post.mockResolvedValue({
      data: { id: "exp1", gateway_id: "g1", hostname: "app.example.com", service: "web", port: 80, zone_id: "z1", zone: "example.com", created_at: "", updated_at: "" },
    });
    const { onDone } = renderStep();
    const user = userEvent.setup();

    expect(await screen.findByText(/deploy is healthy/i)).toBeInTheDocument();
    await user.type(screen.getByLabelText("Subdomain"), "app");
    await pickOption(user, "Zone", "example.com");
    expect(screen.getByText("app.example.com")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Expose" }));

    const progress = await screen.findByRole("list", { name: "Exposure progress" });
    await vi.waitFor(() =>
      expect(within(progress).getAllByRole("status").map((row) => row.dataset.state)).toEqual(Array(4).fill("ok")),
    );
    expect(onDone).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: /continue/i }));
    expect(onDone).toHaveBeenCalled();
    expect(mocks.post).toHaveBeenCalledWith("/api/dns/exposures", {
      hostname: "app.example.com",
      service_id: "c1",
      port: 80,
      zone_id: "z1",
      zone: "example.com",
    });
    expect(useProjectWizardStore.getState().exposureHostname).toMatch(/tunnel gateway/);
  });

  it("holds every stage pending while the server works, on a busy button", async () => {
    mocks.post.mockReturnValue(new Promise(() => undefined));
    renderStep();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("Subdomain"), "app");
    await pickOption(user, "Zone", "example.com");
    await user.click(screen.getByRole("button", { name: "Expose" }));

    const progress = await screen.findByRole("list", { name: "Exposure progress" });
    expect(within(progress).getAllByRole("status").map((row) => row.dataset.state)).toEqual(Array(4).fill("pending"));
    expect(screen.getByRole("button", { name: "Expose" })).toHaveAttribute("aria-busy", "true");
  });

  it("shows the server's message and lets the owner retry when the exposure fails", async () => {
    mocks.post.mockRejectedValue(new Error("gateway unreachable"));
    mocks.errorMessage.mockReturnValue("gateway unreachable");
    const { onDone } = renderStep();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("Subdomain"), "app");
    await pickOption(user, "Zone", "example.com");
    await user.click(screen.getByRole("button", { name: "Expose" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("gateway unreachable");
    expect(screen.queryByRole("button", { name: /continue/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Expose" })).toBeEnabled();
    expect(onDone).not.toHaveBeenCalled();
  });

  it("skips the reach step without creating an exposure", async () => {
    const { onSkip } = renderStep();
    const user = userEvent.setup();

    await screen.findByLabelText("Subdomain");
    await user.click(screen.getByRole("button", { name: /skip for now/i }));
    expect(onSkip).toHaveBeenCalled();
    expect(mocks.post).not.toHaveBeenCalled();
  });

  it("goes back from the form", async () => {
    const { onBack } = renderStep();
    const user = userEvent.setup();

    await screen.findByLabelText("Subdomain");
    await user.click(screen.getByRole("button", { name: "Back" }));
    expect(onBack).toHaveBeenCalled();
  });

  it("ends in Back and a primary Skip for now when the zones cannot be loaded", async () => {
    mocks.errorMessage.mockReturnValue("invalid: cloudflare: Invalid request headers");
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/dns/zones") throw new Error("invalid: cloudflare: Invalid request headers");
      if (url === "/api/stacks/stack-1/services") return { data: services };
      return { data: [] };
    });
    const { onSkip, onBack } = renderStep();
    const user = userEvent.setup();

    expect(await screen.findByRole("alert")).toHaveTextContent("invalid: cloudflare: Invalid request headers");
    await user.click(screen.getByRole("button", { name: "Back" }));
    await user.click(screen.getByRole("button", { name: "Skip for now" }));
    expect(onBack).toHaveBeenCalled();
    expect(onSkip).toHaveBeenCalled();
  });

  it("says no domains are connected when there are no zones, and leaves Skip for now as the way on", async () => {
    mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/stacks/stack-1/services" ? services : [] }));
    const { onSkip } = renderStep();
    const user = userEvent.setup();

    expect(await screen.findByText("No domains connected yet.")).toBeInTheDocument();
    expect(screen.queryByLabelText("Subdomain")).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Skip for now" })).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Skip for now" }));
    expect(onSkip).toHaveBeenCalled();
  });
});
