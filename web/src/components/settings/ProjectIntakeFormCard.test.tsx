import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { ProjectIntakeFormCard } from "@/components/settings/ProjectIntakeFormCard";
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
