import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import type { IntakeForm } from "@nexul/client-core/intakeForm";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { IntakeFormSection } from "@/components/project/IntakeFormSection";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(async () => true) }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

notifyManager.setScheduler((callback) => callback());

const off: IntakeForm = { project_id: "p-1", title: "Report a problem", public: false };
let form: IntakeForm;
let me: MyWorkspaceInfo;

const renderSection = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <IntakeFormSection projectId="p-1" />
    </QueryClientProvider>,
  );
  await screen.findByRole("switch", { name: "Take reports" });
  return client;
};

beforeEach(() => {
  form = off;
  me = { role_name: "Owner", permissions: ["tickets:read", "tickets:publish"], show_locked_actions: true };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.put).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "u-1" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/projects/p-1/intake-form") return form;
    if (url === "/api/docs/publishing") return { proxy_untrusted: false };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("IntakeFormSection", () => {
  test("a refused switch goes back off and says why", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(403, { message: "publishing needs your own signed-in session" }, "PUT failed: 403"));
    await renderSection();
    const toggle = screen.getByRole("switch", { name: "Take reports" });
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent.press(toggle));

    expect(await screen.findByText("publishing needs your own signed-in session")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Take reports" })).not.toBeChecked();
    expect(screen.queryByText("Address")).toBeNull();
  });

  test("a role that can't publish sees the form and why it can't change it, with nothing editable", async () => {
    me = { ...me, permissions: ["tickets:read"] };
    form = { ...off, public: true, url: "/pub/intake/abc123" };
    await renderSection();

    expect(await screen.findByText("Your role can't publish the intake form")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Take reports" })).toBeDisabled();
    expect(screen.getByLabelText("Intake form title").props.editable).toBe(false);
    expect(api.get).not.toHaveBeenCalledWith("/api/docs/publishing");
    expect(screen.getByText("/pub/intake/abc123")).toBeTruthy();
  });

  test("an emptied title comes back and says it needs one", async () => {
    await renderSection();
    const title = screen.getByLabelText("Intake form title");

    await act(async () => fireEvent(title, "endEditing", { nativeEvent: { text: " " } }));

    expect(screen.getByText("Give the form a title")).toBeTruthy();
    // The field keeps what was typed, so only a new one shows the saved title.
    expect(screen.getByLabelText("Intake form title")).not.toBe(title);
    expect(screen.getByLabelText("Intake form title").props.defaultValue).toBe("Report a problem");
    expect(api.put).not.toHaveBeenCalled();
  });

  test("switching it on shows the address the answer brings, and a frame from the web turns it back off", async () => {
    jest.mocked(api.put).mockResolvedValue({ ...off, public: true, url: "/pub/intake/abc123" });
    const client = await renderSection();
    const toggle = screen.getByRole("switch", { name: "Take reports" });
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent.press(toggle));

    expect(api.put).toHaveBeenCalledWith("/api/projects/p-1/intake-form", { title: "Report a problem", public: true });
    expect(await screen.findByText("/pub/intake/abc123")).toBeTruthy();

    form = off;
    await act(async () =>
      dispatch(client)({ topic: "ticket.intake_form_changed", type: "event", payload: { workspace_id: "ws-1", project_id: "p-1", public: false, actor_id: "u-2" } }),
    );
    await waitFor(() => expect(screen.queryByText("/pub/intake/abc123")).toBeNull());
  });
});
