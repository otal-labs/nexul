import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { StatusPageSection } from "@/components/status/StatusPageSection";
import { statusPageFollower } from "@/hooks/StatusPageHooks";
import { followFrame } from "@/test/followFrame";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (error: Error) => error.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const services = [
  { id: "s-admin", name: "internal-admin" },
  { id: "s-web", name: "web" },
];
let listed: { stack_id: string; name: string }[];
let client: QueryClient;

const open = async () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <StatusPageSection projectId="p-1" />
    </QueryClientProvider>,
  );
  await screen.findByLabelText("Display name for web");
};

const box = (name: string) => screen.getByLabelText(`Display name for ${name}`).closest("li")!.querySelector("[role=checkbox]")!;
const shown = () => Object.fromEntries(services.map(({ name }) => [name, [box(name).getAttribute("aria-checked"), screen.getByLabelText<HTMLInputElement>(`Display name for ${name}`).value]]));

const savedElsewhere = async (stacks: typeof listed) => {
  listed = stacks;
  await act(() => followFrame(statusPageFollower, "stack.status_page_changed", { project_id: "p-1" }, client));
  // The newest listed one moves to the top.
  await waitFor(() => expect(screen.getAllByLabelText(/^Display name for/)[0]).toHaveAccessibleName("Display name for web"));
};

// Answers the save when told to, so a live update can land first.
const heldSave = () => {
  let answer!: () => void;
  mocks.put.mockReturnValue(new Promise((resolve) => (answer = () => resolve({ data: {} }))));
  return async () => act(async () => answer());
};

beforeEach(() => {
  listed = [];
  mocks.put.mockReset();
  mocks.get.mockImplementation(async (url: string) => ({
    data: url === "/api/stacks" ? services : { page: { project_id: "p-1", public: false, title: "Acme", stacks: listed, updated_at: "" }, incidents: [] },
  }));
});

it("lists only the service that was named, though the page's own update lands before the save's answer and reorders the rows", async () => {
  await open();
  const user = userEvent.setup();
  await user.click(box("web"));
  await user.type(screen.getByLabelText("Display name for web"), "Website");
  const answer = heldSave();
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(mocks.put).toHaveBeenCalled());

  await savedElsewhere([{ stack_id: "s-web", name: "Website" }]);
  await answer();

  await waitFor(() => expect(screen.queryByRole("button", { name: "Discard" })).not.toBeInTheDocument());
  expect(shown()).toEqual({ "internal-admin": ["false", ""], web: ["true", "Website"] });
});

it("keeps a typed name with its service when someone else lists another", async () => {
  listed = [{ stack_id: "s-admin", name: "Admin" }];
  await open();
  await userEvent.type(screen.getByLabelText("Display name for internal-admin"), "X");

  await savedElsewhere([{ stack_id: "s-web", name: "Website" }, { stack_id: "s-admin", name: "Admin" }]);

  await waitFor(() => expect(shown()).toEqual({ "internal-admin": ["true", "AdminX"], web: ["true", "Website"] }));
});
