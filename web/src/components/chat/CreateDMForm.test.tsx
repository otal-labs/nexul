import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { useNewConversationDialogs } from "@/hooks/useNewConversationDialogs";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn() }, errorMessage: () => "error" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const person = (id: string, name: string) => ({ user_id: id, login: id, display_name: name, avatar_url: "" });
const dm = { id: "dm-1", workspace_id: "ws-1", kind: "dm", name: "", participant_ids: ["u-alice", "u-bob"] };

const Opener = ({ onCreated }: { onCreated: (c: unknown) => void }) => {
  const { openNewDM } = useNewConversationDialogs("ws-1", onCreated);
  return <button type="button" onClick={() => void openNewDM()}>New direct message</button>;
};

const start = async (...names: string[]) => {
  const user = userEvent.setup();
  const onCreated = vi.fn();
  renderWithClient(
    <>
      <ContextAwareConfirmation.ConfirmationRoot />
      <Opener onCreated={onCreated} />
    </>,
  );
  await user.click(screen.getByRole("button", { name: "New direct message" }));
  for (const name of names) await user.click(await screen.findByRole("checkbox", { name: new RegExp(name) }));
  await user.click(screen.getByRole("button", { name: "Start conversation" }));
  await waitFor(() => expect(onCreated).toHaveBeenCalled());
  return onCreated;
};

beforeEach(() => {
  vi.mocked(api.post).mockReset();
  vi.mocked(api.post).mockResolvedValue({ data: { ...dm, id: "dm-2" } });
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: "u-alice", login: "alice" } } };
    if (url.endsWith("/people")) return { data: { people: [person("u-alice", "Alice"), person("u-bob", "Bob"), person("u-cy", "Cy")] } };
    if (url === "/api/chat/conversations") return { data: [dm] };
    return { data: [] };
  });
});

describe("a new direct message", () => {
  it("opens the conversation these people already have", async () => {
    const onCreated = await start("Bob");
    expect(onCreated).toHaveBeenCalledWith(dm);
    expect(api.post).not.toHaveBeenCalled();
  });

  it("starts one with people who have none together", async () => {
    await start("Bob", "Cy");
    expect(api.post).toHaveBeenCalledWith("/api/chat/dms", { workspace_id: "ws-1", participant_ids: ["u-bob", "u-cy"] });
  });
});
