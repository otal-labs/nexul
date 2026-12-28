import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WizardEnvStep } from "@/components/wizard/WizardEnvStep";
import { useProjectWizardStore } from "@/stores/projectWizardStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeStack } from "@/test/makeStack";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), post: vi.fn(), errorMessage: vi.fn(() => "") }));

vi.mock("@/api/client", async () => {
  const { withOwner } = await import("@/test/viewer");
  return { api: { get: withOwner(mocks.get), patch: mocks.patch, post: mocks.post }, errorMessage: mocks.errorMessage };
});

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const stack = makeStack({ id: "stack-1", name: "api", slug: "api", machine: "prod", build_source: { branch: "main" } });

const machines = [{ id: "m-1", name: "prod", stack_root: "/data/nexul", first_seen: "", last_seen: "", actions: ["machines:see", "machines:deploy"] }];

const renderStep = (onDone = vi.fn()) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <WizardEnvStep stackId="stack-1" envKeys={["API_KEY", "DB_URL"]} onDone={onDone} />
    </QueryClientProvider>,
  );
  return onDone;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mocks.get.mockReset();
  mocks.patch.mockReset();
  mocks.post.mockReset();
  mocks.post.mockResolvedValue({ data: { id: "d1", stack_id: "stack-1", status: "pending", kind: "build" } });
  useProjectWizardStore.getState().reset();
  useProjectWizardStore.getState().setStackId("stack-1");
  mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/machines" ? machines : stack }));
});

describe("WizardEnvStep", () => {
  it("saves only the filled keys onto the stack's env map, leaving blanks out, then starts the first deploy", async () => {
    mocks.patch.mockResolvedValue({ data: { ...stack, env: { API_KEY: "secret" } } });
    const onDone = renderStep();
    const user = userEvent.setup();

    expect(await screen.findByLabelText("API_KEY")).toBeInTheDocument();
    expect(screen.getByLabelText("DB_URL")).toBeInTheDocument();
    await user.type(screen.getByLabelText("API_KEY"), "secret");
    await user.click(await screen.findByRole("button", { name: /save & deploy/i }));

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/stacks/stack-1",
      expect.objectContaining({ env: { API_KEY: "secret" } }),
    );
    expect(useProjectWizardStore.getState().envValues).toEqual({ API_KEY: "secret" });
    expect(mocks.post).toHaveBeenCalledWith("/api/deploys", expect.objectContaining({ stack_id: "stack-1", ref: "main" }));
  });

  it("carries the typed values into Paste, and edits made there back into the fields plus extra keys that keep being saved", async () => {
    mocks.patch.mockResolvedValue({ data: stack });
    const onDone = renderStep();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("API_KEY"), "secret");
    await user.click(screen.getByRole("radio", { name: "Paste .env" }));
    const paste = screen.getByLabelText("Environment file");
    expect(paste).toHaveValue("API_KEY=secret\nDB_URL=");

    await user.clear(paste);
    await user.click(paste);
    await user.paste("# db\nexport DB_URL='postgres://x'\nEXTRA=1\n");
    await user.click(screen.getByRole("radio", { name: "Fields" }));

    expect(screen.getByLabelText("API_KEY")).toHaveValue("");
    expect(screen.getByLabelText("DB_URL")).toHaveValue("postgres://x");
    expect(screen.getByText("Also saving: EXTRA")).toBeInTheDocument();

    await user.click(await screen.findByRole("button", { name: /save & deploy/i }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/stacks/stack-1",
      expect.objectContaining({ env: { DB_URL: "postgres://x", EXTRA: "1" } }),
    );
  });

  it("saves what the paste box holds when Save is pressed there", async () => {
    mocks.patch.mockResolvedValue({ data: stack });
    const onDone = renderStep();
    const user = userEvent.setup();

    await user.click(await screen.findByRole("radio", { name: "Paste .env" }));
    const paste = screen.getByLabelText("Environment file");
    await user.clear(paste);
    await user.click(paste);
    await user.paste("API_KEY=from-paste");
    await user.click(await screen.findByRole("button", { name: /save & deploy/i }));

    await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/stacks/stack-1",
      expect.objectContaining({ env: { API_KEY: "from-paste" } }),
    );
  });

  describe("on a revisit, with the service made in an earlier run", () => {
    beforeEach(() => {
      useProjectWizardStore.getState().reset();
      mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/machines" ? machines : { ...stack, env: { API_KEY: "kept" } } }));
    });

    it("offers Continue while nothing was changed, and moves on without saving or deploying again", async () => {
      const onDone = renderStep();
      const user = userEvent.setup();

      expect(await screen.findByLabelText("API_KEY")).toHaveValue("kept");
      expect(screen.queryByRole("button", { name: /save & deploy/i })).not.toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Continue" }));

      expect(onDone).toHaveBeenCalled();
      expect(mocks.patch).not.toHaveBeenCalled();
      expect(mocks.post).not.toHaveBeenCalled();
    });

    it("clearing a saved value takes it out of the stack", async () => {
      mocks.patch.mockResolvedValue({ data: stack });
      const onDone = renderStep();
      const user = userEvent.setup();

      await user.clear(await screen.findByLabelText("API_KEY"));
      await user.click(await screen.findByRole("button", { name: /save & deploy/i }));

      await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
      expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", expect.objectContaining({ env: {} }));
    });

    it("a value cleared in the stack's settings since this wizard saved it stays cleared when another field is edited", async () => {
      useProjectWizardStore.getState().setEnvValues({ API_KEY: "old", DB_URL: "old" });
      mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/machines" ? machines : { ...stack, env: { DB_URL: "changed there" } } }));
      mocks.patch.mockResolvedValue({ data: stack });
      const onDone = renderStep();
      const user = userEvent.setup();

      await user.click(await screen.findByRole("radio", { name: "Paste .env" }));
      const paste = screen.getByLabelText("Environment file");
      await user.type(paste, "{Enter}NEW=1");
      await user.click(await screen.findByRole("button", { name: /save & deploy/i }));

      await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
      expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", expect.objectContaining({ env: { DB_URL: "changed there", NEW: "1" } }));
    });

    it("a line taken out in Paste goes too, and an empty value the stack holds stays", async () => {
      mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/machines" ? machines : { ...stack, env: { API_KEY: "kept", DB_URL: "old", DEBUG: "" } } }));
      mocks.patch.mockResolvedValue({ data: stack });
      const onDone = renderStep();
      const user = userEvent.setup();

      await user.click(await screen.findByRole("radio", { name: "Paste .env" }));
      const paste = screen.getByLabelText("Environment file");
      await user.clear(paste);
      await user.click(paste);
      await user.paste("API_KEY=kept");
      await user.click(await screen.findByRole("button", { name: /save & deploy/i }));

      await vi.waitFor(() => expect(onDone).toHaveBeenCalled());
      expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", expect.objectContaining({ env: { API_KEY: "kept", DEBUG: "" } }));
    });

    it("offers Save & deploy once a value is changed", async () => {
      renderStep();
      const user = userEvent.setup();

      await user.type(await screen.findByLabelText("DB_URL"), "postgres://x");

      expect(await screen.findByRole("button", { name: /save & deploy/i })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
    });
  });

  it("blocks Save and leaving Paste while a line is not KEY=value, and names the line", async () => {
    const user = userEvent.setup();
    renderStep();

    await user.click(await screen.findByRole("radio", { name: "Paste .env" }));
    const paste = screen.getByLabelText("Environment file");
    await user.clear(paste);
    await user.click(paste);
    await user.paste("API_KEY=1\noops");

    expect(screen.getByText("Line 2 isn't KEY=value")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /save & deploy/i })).toBeDisabled();
    expect(screen.getByRole("radio", { name: "Fields" })).toBeDisabled();
    expect(mocks.patch).not.toHaveBeenCalled();
  });
});
