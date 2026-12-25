import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WizardServiceStep } from "@/components/wizard/WizardServiceStep";
import { useProjectWizardStore } from "@/stores/projectWizardStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { pickOption } from "@/test/pickOption";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), errorMessage: vi.fn(() => "") }));

vi.mock("@/api/client", async () => {
  const { withOwner } = await import("@/test/viewer");
  return { api: { get: withOwner(mocks.get), post: mocks.post, patch: mocks.patch }, errorMessage: mocks.errorMessage };
});

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const machines = [{ id: "m-1", name: "prod", stack_root: "/data/nexul", first_seen: "", last_seen: "", actions: ["machines:see", "machines:deploy"] }];

const repository = { id: 1, owner: "oscar", name: "api", full_name: "oscar/api", default_branch: "main", html_url: "", provider: "github" };

const attachStack = {
  id: "stack-9",
  project_id: "p-1",
  name: "api",
  slug: "api",
  machine: "prod",
  strategy: "compose",
  managed: false,
  created_at: "",
  updated_at: "",
};

const renderStep = (onDone = vi.fn()) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <WizardServiceStep onDone={onDone} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return onDone;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mocks.get.mockReset();
  mocks.post.mockReset();
  mocks.patch.mockReset();
  mocks.get.mockResolvedValue({ data: machines });
  useProjectWizardStore.getState().reset();
});

describe("WizardServiceStep", () => {
  it("creates a compose stack with its declared services and starts the first deploy in one call", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setRepository(repository);
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [], env_keys: [] });
    useProjectWizardStore.getState().setCandidate({
      kind: "compose",
      path: "docker-compose.yml",
      name: "api",
      services: [{ name: "web", image: "nginx", ports: [80], expose: [], env_keys: ["API_KEY"] }],
      reachable: { service: "web", port: 80 },
    });
    mocks.post.mockResolvedValue({
      data: { id: "stack-1", name: "api", slug: "api", machine: "prod", strategy: "compose", managed: true, deploy: { id: "d1", stack_id: "stack-1", status: "pending", kind: "deploy" } },
    });
    const onDone = renderStep();
    const user = userEvent.setup();

    expect(await screen.findByText(/reachable: web:80/i)).toBeInTheDocument();
    await pickOption(user, "Machine", "prod");
    await user.click(screen.getByRole("button", { name: /create & deploy/i }));

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.post).toHaveBeenCalledWith(
      "/api/stacks",
      expect.objectContaining({
        project_id: "p-1",
        name: "api",
        machine: "prod",
        strategy: "compose",
        compose_path: "docker-compose.yml",
        link_repository: true,
        deploy: true,
        declared: { web: { image: "nginx", ports: ["80"], env_keys: ["API_KEY"] } },
        build_source: expect.objectContaining({ repo_owner: "oscar", repo_name: "api", branch: "main" }),
      }),
    );
    expect(useProjectWizardStore.getState().stackId).toBe("stack-1");
  });

  it("holds the first deploy back when an env step follows", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setRepository(repository);
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [], env_keys: ["API_KEY"] });
    useProjectWizardStore.getState().setCandidate({ kind: "compose", path: "docker-compose.yml", name: "api", services: [] });
    mocks.post.mockResolvedValue({ data: { id: "stack-3", name: "api", slug: "api", machine: "prod", strategy: "compose", managed: true } });
    const onDone = renderStep();
    const user = userEvent.setup();

    await pickOption(user, "Machine", "prod");
    expect(screen.queryByRole("button", { name: /create & deploy/i })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^create$/i }));

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.post).toHaveBeenCalledWith("/api/stacks", expect.objectContaining({ deploy: false }));
  });

  it("keys a Dockerfile candidate's declared entry by the stack's own slug", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setCandidate({ kind: "dockerfile", path: "Dockerfile", name: "worker", services: [] });
    mocks.post.mockResolvedValue({ data: { id: "stack-2", name: "worker", slug: "worker", machine: "prod", strategy: "run", managed: true } });
    renderStep();
    const user = userEvent.setup();

    await pickOption(user, "Machine", "prod");
    await user.click(screen.getByRole("button", { name: /create & deploy/i }));

    await vi.waitFor(() =>
      expect(mocks.post).toHaveBeenCalledWith(
        "/api/stacks",
        expect.objectContaining({ strategy: "run", declared: { worker: {} }, docker_network: "worker_default" }),
      ),
    );
  });

  it("attach mode: PATCHes the existing stack with the build source and starts the deploy when no env keys", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setAttachStackId("stack-9");
    useProjectWizardStore.getState().setRepository(repository);
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [], env_keys: [] });
    useProjectWizardStore.getState().setCandidate({ kind: "compose", path: "docker-compose.yml", name: "api", services: [] });
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/stacks/stack-9") return { data: attachStack };
      if (url === "/api/machines") return { data: machines };
      return { data: [] };
    });
    mocks.patch.mockResolvedValue({ data: { ...attachStack, build_source: { repo_owner: "oscar", repo_name: "api", branch: "main", compose_path: "docker-compose.yml" }, compose_path: "docker-compose.yml" } });
    mocks.post.mockResolvedValue({ data: { id: "d-1" } });
    const onDone = renderStep();
    const user = userEvent.setup();

    const attachButton = await screen.findByRole("button", { name: /^attach$/i });
    expect(screen.getByText("api", { selector: "span.font-medium" })).toBeInTheDocument();
    expect(screen.getByText("prod", { selector: "span.font-mono" })).toBeInTheDocument();
    await user.click(attachButton);

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/stacks/stack-9",
      expect.objectContaining({
        id: "stack-9",
        strategy: "compose",
        compose_path: "docker-compose.yml",
        build_source: expect.objectContaining({ repo_owner: "oscar", repo_name: "api", branch: "main" }),
      }),
    );
    expect(mocks.post).toHaveBeenCalledWith("/api/deploys", expect.objectContaining({ stack_id: "stack-9", ref: "main" }));
    expect(useProjectWizardStore.getState().stackId).toBe("stack-9");
  });

  it("attach mode: a Dockerfile candidate turns the adopted compose stack into a run stack with a network", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setAttachStackId("stack-9");
    useProjectWizardStore.getState().setRepository(repository);
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [], env_keys: [] });
    useProjectWizardStore.getState().setCandidate({ kind: "dockerfile", path: "Dockerfile", name: "api", services: [] });
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/stacks/stack-9") return { data: attachStack };
      if (url === "/api/machines") return { data: machines };
      return { data: [] };
    });
    mocks.patch.mockResolvedValue({ data: attachStack });
    mocks.post.mockResolvedValue({ data: { id: "d-1" } });
    const onDone = renderStep();
    const user = userEvent.setup();

    await user.click(await screen.findByRole("button", { name: /^attach$/i }));

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/stacks/stack-9",
      expect.objectContaining({
        strategy: "run",
        docker_network: "api_default",
        build_source: expect.objectContaining({ dockerfile: "Dockerfile" }),
      }),
    );
  });

  it("attach mode: says why a stack that has deployed can't become the other kind, and what to do", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setAttachStackId("stack-9");
    useProjectWizardStore.getState().setRepository(repository);
    const compose = { kind: "compose" as const, path: "docker-compose.yml", name: "api", services: [] };
    const dockerfile = { kind: "dockerfile" as const, path: "Dockerfile", name: "api", services: [] };
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [dockerfile, compose], env_keys: [] });
    useProjectWizardStore.getState().setCandidate(dockerfile);
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/stacks/stack-9") return { data: { ...attachStack, strategy_fixed: true } };
      if (url === "/api/machines") return { data: machines };
      return { data: [] };
    });
    renderStep();
    const user = userEvent.setup();

    expect(await screen.findByText("api has deployed as a compose stack")).toBeInTheDocument();
    expect(screen.getByText(/make a new stack from this repository, move the hostnames to it, then delete api/i)).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /^attach$/i })).toBeDisabled();

    await user.click(screen.getByRole("radio", { name: /compose/i }));
    expect(screen.queryByText("api has deployed as a compose stack")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^attach$/i })).toBeEnabled();
  });

  it("attach mode: holds the deploy back when an env step follows", async () => {
    useProjectWizardStore.getState().setProjectId("p-1", "API");
    useProjectWizardStore.getState().setAttachStackId("stack-9");
    useProjectWizardStore.getState().setRepository(repository);
    useProjectWizardStore.getState().setScanResult({ default_branch: "main", candidates: [], env_keys: ["API_KEY"] });
    useProjectWizardStore.getState().setCandidate({ kind: "compose", path: "docker-compose.yml", name: "api", services: [] });
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/stacks/stack-9") return { data: attachStack };
      return { data: [] };
    });
    mocks.patch.mockResolvedValue({ data: attachStack });
    const onDone = renderStep();
    const user = userEvent.setup();

    const attachButton = await screen.findByRole("button", { name: /^attach$/i });
    await user.click(attachButton);

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalled();
    expect(mocks.post).not.toHaveBeenCalledWith("/api/deploys", expect.anything());
  });

  it("shows how a repository without a Dockerfile would be built, and keeps only what was changed", async () => {
    const store = useProjectWizardStore.getState();
    store.setProjectId("p-1", "API");
    store.setRepository(repository);
    store.setScanResult({ default_branch: "main", candidates: [], env_keys: ["NPM_TOKEN"] });
    store.setCandidate({ kind: "railpack", path: "", name: "api", services: [{ name: "api", ports: [3000], expose: [], env_keys: [] }] });
    const plan = { version: "0.46.1", language: "node", build_command: "npm run build", port: 3000, problem: "Railpack found no command that starts the app." };
    mocks.post.mockImplementation(async (url: string) => {
      if (url === "/api/repositories/scan") return { data: { default_branch: "main", env_keys: [], candidates: [{ kind: "railpack", path: "", name: "api", services: [], plan }] } };
      return { data: { ...attachStack, id: "stack-1", strategy: "run", managed: true } };
    });
    const onDone = renderStep();
    const user = userEvent.setup();
    expect(mocks.post).not.toHaveBeenCalled();

    await pickOption(user, "Machine", "prod");
    expect(await screen.findByText(/found no command that starts the app/i)).toBeInTheDocument();
    expect(mocks.post.mock.calls[0]?.[1]).toMatchObject({ owner: repository.owner, name: "api", machine: "prod" });
    expect(screen.getByLabelText("Build command")).toHaveAttribute("placeholder", "npm run build");
    await user.clear(screen.getByLabelText("Port"));
    await user.click(screen.getByRole("button", { name: /^create$/i }));
    expect(await screen.findByText("A port is 1 to 65535")).toBeInTheDocument();
    expect(mocks.post).toHaveBeenCalledTimes(1);

    await user.type(screen.getByLabelText("Port"), "4000");
    await user.type(screen.getByLabelText("Start command"), "node server.js");
    await user.type(screen.getByLabelText("Variables the build may read"), "NPM_TOKEN");
    await user.click(screen.getByRole("button", { name: /^create$/i }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    const sent = mocks.post.mock.calls[1]?.[1];
    expect(sent.strategy).toBe("run");
    expect(sent.build_source).toEqual({ repo_owner: repository.owner, repo_name: "api", branch: "main", railpack: { start_command: "node server.js", port: 4000, variables: ["NPM_TOKEN"] } });
  });
});
