import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";

import { ProjectIntakeFormCard } from "@/components/settings/ProjectIntakeFormCard";
import { intakeFormFollower } from "@/hooks/IntakeFormHooks";
import { followFrame } from "@/test/followFrame";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put }, errorMessage: () => "error" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

it("turns the form on from a press made with the caret still in its title, and keeps the title typed", async () => {
  mocks.get.mockImplementation(async (url: string) => ({ data: url.endsWith("intake-form") ? { public: false, title: "Report a problem", url: "" } : { proxy_untrusted: false } }));
  // The title's own save, sent as the field loses the caret, is still out while the switch is pressed.
  mocks.put.mockReturnValue(new Promise(() => {}));
  renderWithClient(<ProjectIntakeFormCard projectId="p-1" />);
  const title = await screen.findByLabelText("Title");
  await waitFor(() => expect(title).toBeEnabled());
  await userEvent.clear(title);
  await userEvent.type(title, "Ask Acme");

  await userEvent.click(screen.getByRole("switch"));

  expect(mocks.put.mock.calls.map(([, body]) => body)).toEqual([
    { title: "Ask Acme", public: false },
    { title: "Ask Acme", public: true },
  ]);
});

it("shows a teammate's newer title after the title and the switch were saved together", async () => {
  let form = { public: false, title: "Report a problem", url: "" };
  mocks.get.mockImplementation(async (url: string) => ({ data: url.endsWith("intake-form") ? form : { proxy_untrusted: false } }));
  mocks.put.mockImplementation(async (_url: string, body: typeof form) => ({ data: (form = { ...body, url: "" }) }));
  const client = new QueryClient();
  renderWithClient(<ProjectIntakeFormCard projectId="p-1" />, client);
  const title = await screen.findByLabelText("Title");
  await waitFor(() => expect(title).toBeEnabled());
  await userEvent.clear(title);
  await userEvent.type(title, "Ask Acme");
  await userEvent.click(screen.getByRole("switch"));
  await waitFor(() => expect(screen.getByText("Public", { selector: "span" })).toBeInTheDocument());

  form = { ...form, title: "Ask us anything" };
  await act(() => followFrame(intakeFormFollower, "ticket.intake_form_changed", { project_id: "p-1" }, client));

  await waitFor(() => expect(screen.getByLabelText("Title")).toHaveValue("Ask us anything"));
});
